/*
Copyright 2026 The Railgrid Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// The k8s-access add-on: just-in-time, time-bounded Kubernetes RBAC access
// broker for Railgrid workspaces backed by the edges add-on.
//
//	apis/v1alpha1/   AccessPolicy and AccessGrant kinds
//	crds/            CustomResourceDefinitions generated from the Go types
//	controllers/     reconcilers managing edge RoleBindings/ClusterRoleBindings
//	main.go          add-on definition, verbs (approve, deny, revoke), UI routes
//	tools.go         MCP tools (all enforce call.Allowed)
//	portal/          Console UI pages (Access Grants and Access Policies)
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/edges"
	accessv1alpha1 "github.com/railgrid/addon-samples/addons/k8s-access/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/k8s-access/controllers"
)

//go:embed crds/*.yaml
var crdFiles embed.FS

func crds() fs.FS {
	files, err := fs.Sub(crdFiles, "crds")
	if err != nil {
		panic(err)
	}
	return files
}

//go:embed all:portal/dist
var portalDist embed.FS

func portalFiles() fs.FS {
	files, err := fs.Sub(portalDist, "portal/dist")
	if err != nil {
		panic(err)
	}
	return files
}

var (
	accessPolicies = accessv1alpha1.SchemeGroupVersion.WithResource("accesspolicies")
	accessGrants   = accessv1alpha1.SchemeGroupVersion.WithResource("accessgrants")
)

type verbError struct {
	status  int
	code    string
	message string
}

func (e *verbError) Error() string { return e.message }

type decisionInput struct {
	Note string `json:"note,omitempty"`
}

func readGrant(ctx context.Context, ws dynamic.Interface, name string) (*accessv1alpha1.AccessGrant, error) {
	obj, err := ws.Resource(accessGrants).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, &verbError{status: http.StatusNotFound, code: "NotFound", message: fmt.Sprintf("no AccessGrant %q", name)}
	}
	if err != nil {
		return nil, &verbError{status: http.StatusBadGateway, code: "Unavailable", message: fmt.Sprintf("reading AccessGrant %q failed: %v", name, err)}
	}
	var grant accessv1alpha1.AccessGrant
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &grant); err != nil {
		return nil, &verbError{status: http.StatusInternalServerError, code: "Internal", message: "AccessGrant cannot be decoded"}
	}
	return &grant, nil
}

func readPolicy(ctx context.Context, ws dynamic.Interface, name string) (*accessv1alpha1.AccessPolicy, error) {
	obj, err := ws.Resource(accessPolicies).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, &verbError{status: http.StatusNotFound, code: "PolicyNotFound", message: fmt.Sprintf("referenced AccessPolicy %q not found", name)}
	}
	if err != nil {
		return nil, &verbError{status: http.StatusBadGateway, code: "Unavailable", message: fmt.Sprintf("reading AccessPolicy %q failed: %v", name, err)}
	}
	var policy accessv1alpha1.AccessPolicy
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &policy); err != nil {
		return nil, &verbError{status: http.StatusInternalServerError, code: "Internal", message: "AccessPolicy cannot be decoded"}
	}
	return &policy, nil
}

func writeGrantStatus(ctx context.Context, ws dynamic.Interface, grant *accessv1alpha1.AccessGrant) (*accessv1alpha1.AccessGrant, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(grant)
	if err != nil {
		return nil, &verbError{status: http.StatusInternalServerError, code: "Internal", message: "encoding AccessGrant failed"}
	}
	updatedObj, err := ws.Resource(accessGrants).UpdateStatus(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{})
	if err != nil {
		return nil, &verbError{status: http.StatusBadGateway, code: "UpdateFailed", message: fmt.Sprintf("updating AccessGrant status failed: %v", err)}
	}
	var updated accessv1alpha1.AccessGrant
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updatedObj.Object, &updated); err != nil {
		return nil, &verbError{status: http.StatusInternalServerError, code: "Internal", message: "decoding updated AccessGrant failed"}
	}
	return &updated, nil
}

func approveGrant(ctx context.Context, ws dynamic.Interface, name, caller, note string, now time.Time) (*accessv1alpha1.AccessGrant, error) {
	grant, err := readGrant(ctx, ws, name)
	if err != nil {
		return nil, err
	}
	phase := grant.Status.Phase
	if phase != "" && phase != accessv1alpha1.GrantPhasePending {
		return nil, &verbError{
			status:  http.StatusConflict,
			code:    "AlreadyDecided",
			message: fmt.Sprintf("AccessGrant %q is already in phase %s", name, phase),
		}
	}
	policy, err := readPolicy(ctx, ws, grant.Spec.PolicyRef)
	if err != nil {
		return nil, err
	}
	maxDur := policy.EffectiveMaxDurationMinutes()
	if grant.Spec.DurationMinutes <= 0 || grant.Spec.DurationMinutes > maxDur {
		return nil, &verbError{
			status:  http.StatusBadRequest,
			code:    "InvalidDuration",
			message: fmt.Sprintf("durationMinutes %d must be between 1 and %d (policy %q max)", grant.Spec.DurationMinutes, maxDur, policy.Name),
		}
	}
	ts := now.UTC()
	exp := ts.Add(time.Duration(grant.Spec.DurationMinutes) * time.Minute)
	grant.Status.Phase = accessv1alpha1.GrantPhaseActive
	grant.Status.ApprovedBy = caller
	grant.Status.ApprovedAt = &metav1.Time{Time: ts}
	grant.Status.ExpiresAt = &metav1.Time{Time: exp}
	grant.Status.DecisionNote = strings.TrimSpace(note)
	grant.Status.LastError = ""
	return writeGrantStatus(ctx, ws, grant)
}

func denyGrant(ctx context.Context, ws dynamic.Interface, name, caller, note string, now time.Time) (*accessv1alpha1.AccessGrant, error) {
	trimmed := strings.TrimSpace(note)
	if trimmed == "" {
		return nil, &verbError{status: http.StatusBadRequest, code: "NoteRequired", message: "a note is required when denying an AccessGrant"}
	}
	grant, err := readGrant(ctx, ws, name)
	if err != nil {
		return nil, err
	}
	phase := grant.Status.Phase
	if phase != "" && phase != accessv1alpha1.GrantPhasePending {
		return nil, &verbError{
			status:  http.StatusConflict,
			code:    "AlreadyDecided",
			message: fmt.Sprintf("AccessGrant %q is already in phase %s", name, phase),
		}
	}
	ts := now.UTC()
	grant.Status.Phase = accessv1alpha1.GrantPhaseDenied
	grant.Status.RevokedBy = caller
	grant.Status.RevokedAt = &metav1.Time{Time: ts}
	grant.Status.DecisionNote = trimmed
	grant.Status.LastError = ""
	return writeGrantStatus(ctx, ws, grant)
}

func revokeGrant(ctx context.Context, ws dynamic.Interface, name, caller, note string, now time.Time) (*accessv1alpha1.AccessGrant, error) {
	grant, err := readGrant(ctx, ws, name)
	if err != nil {
		return nil, err
	}
	if grant.Status.Phase != accessv1alpha1.GrantPhaseActive {
		phase := grant.Status.Phase
		if phase == "" {
			phase = accessv1alpha1.GrantPhasePending
		}
		return nil, &verbError{
			status:  http.StatusConflict,
			code:    "NotActive",
			message: fmt.Sprintf("only Active grants can be revoked (AccessGrant %q is %s)", name, phase),
		}
	}
	ts := now.UTC()
	grant.Status.Phase = accessv1alpha1.GrantPhaseRevoked
	grant.Status.RevokedBy = caller
	grant.Status.RevokedAt = &metav1.Time{Time: ts}
	if trimmed := strings.TrimSpace(note); trimmed != "" {
		grant.Status.DecisionNote = trimmed
	}
	grant.Status.LastError = ""
	return writeGrantStatus(ctx, ws, grant)
}

func failVerb(w http.ResponseWriter, err error) {
	var ve *verbError
	if errors.As(err, &ve) {
		addon.Fail(w, ve.status, ve.code, ve.message)
		return
	}
	addon.Fail(w, http.StatusInternalServerError, "Internal", err.Error())
}

func approveVerb(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in decisionInput
	if r.ContentLength > 0 {
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadRequest", fmt.Sprintf("invalid input: %v", err))
			return
		}
	}
	grant, err := approveGrant(r.Context(), call.Workspace, call.Name, call.Caller.GetName(), in.Note, time.Now())
	if err != nil {
		failVerb(w, err)
		return
	}
	addon.Result(w, summarizeGrant(grant, time.Now()))
}

func denyVerb(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in decisionInput
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "BadRequest", fmt.Sprintf("invalid input: %v", err))
		return
	}
	grant, err := denyGrant(r.Context(), call.Workspace, call.Name, call.Caller.GetName(), in.Note, time.Now())
	if err != nil {
		failVerb(w, err)
		return
	}
	addon.Result(w, summarizeGrant(grant, time.Now()))
}

func revokeVerb(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in decisionInput
	if r.ContentLength > 0 {
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadRequest", fmt.Sprintf("invalid input: %v", err))
			return
		}
	}
	grant, err := revokeGrant(r.Context(), call.Workspace, call.Name, call.Caller.GetName(), in.Note, time.Now())
	if err != nil {
		failVerb(w, err)
		return
	}
	addon.Result(w, summarizeGrant(grant, time.Now()))
}

// edgeUses builds on edges.UseKubernetesClusters() and adds write verbs so the
// reconciler can manage RoleBindings and ClusterRoleBindings on edge clusters.
func edgeUses() []addon.Use {
	use := edges.UseKubernetesClusters()
	for i := range use.Resources {
		if use.Resources[i].Resource == edges.KubernetesClusters.Resource+"/"+edges.K8sVerb {
			use.Resources[i].Verbs = []string{"get", "create", "update", "patch", "delete"}
		}
	}
	return []addon.Use{use}
}

func main() {
	addon.Main(definition())
}

// definition is the add-on definition checked by TestTheAddonInstalls.
func definition() addon.Addon {
	return addon.Addon{
		Name:        "k8s-access",
		Group:       accessv1alpha1.GroupName,
		Version:     accessv1alpha1.Version,
		AddToScheme: accessv1alpha1.AddToScheme,
		CRDs:        crds(),
		Uses:        edgeUses(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Just-in-time Kubernetes RBAC access broker: policies, approval workflows, and time-bounded RoleBindings/ClusterRoleBindings on edge clusters.",
		},
		Verbs: []addon.Verb{
			{Resource: "accessgrants", Name: "approve", Handle: approveVerb},
			{Resource: "accessgrants", Name: "deny", Handle: denyVerb},
			{Resource: "accessgrants", Name: "revoke", Handle: revokeVerb},
		},
		Tools: tools,
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupPolicies,
			controllers.SetupGrants,
		},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Access Grants", Path: "accessgrants"},
				{DisplayName: "Access Policies", Path: "accesspolicies"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "accessgrants", PathTemplate: "accessgrants/{name}"},
				{Resource: "accesspolicies", PathTemplate: "accesspolicies/{name}"},
			},
		},
	}
}
