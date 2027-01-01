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

// The release-gates add-on manages time-bounded deployment freeze windows and
// time-limited, auditable deploy overrides in Railgrid workspaces.
//
//	apis/v1alpha1/   FreezeWindow and DeployOverride kinds
//	crds/            generated CustomResourceDefinitions
//	gates/           pure deployment gate evaluation logic
//	controllers/     watch-driven reconcilers with exact RequeueAfter transitions
//	main.go          verbs, reconcilers, UI routes, and addon.Addon definition
//	tools.go         authorized MCP tools
//	portal/          Console micro-frontend (Release Gates and Overrides pages)
package main

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	releasesv1alpha1 "github.com/railgrid/addon-samples/addons/release-gates/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/release-gates/controllers"
	"github.com/railgrid/addon-samples/addons/release-gates/gates"
	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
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
	freezeWindows   = releasesv1alpha1.SchemeGroupVersion.WithResource("freezewindows")
	deployOverrides = releasesv1alpha1.SchemeGroupVersion.WithResource("deployoverrides")
)

func checkAllowed(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in struct {
		Environment string `json:"environment"`
		Service     string `json:"service"`
	}
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "invalid JSON input")
		return
	}
	in.Environment = strings.TrimSpace(in.Environment)
	in.Service = strings.TrimSpace(in.Service)
	if in.Environment == "" {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "environment is required")
		return
	}

	if _, err := call.Workspace.Resource(freezeWindows).Get(r.Context(), call.Name, metav1.GetOptions{}); apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no FreezeWindow "+call.Name)
		return
	} else if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the FreezeWindow failed")
		return
	}

	freezes, err := listFreezeWindows(r, call)
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "listing FreezeWindows failed")
		return
	}
	overrides, err := listDeployOverrides(r, call)
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "listing DeployOverrides failed")
		return
	}

	decision := gates.Evaluate(time.Now().UTC(), in.Environment, in.Service, freezes, overrides)
	addon.Result(w, decision)
}

func approveOverride(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in struct {
		Note string `json:"note"`
	}
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "invalid JSON input")
		return
	}

	ovr, err := getOverride(r, call, call.Name)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no DeployOverride "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the DeployOverride failed")
		return
	}

	currentPhase := ovr.Status.Phase
	if currentPhase != "" && currentPhase != releasesv1alpha1.OverridePhasePending {
		addon.Fail(w, http.StatusConflict, "InvalidState", fmt.Sprintf("cannot approve override in phase %q", currentPhase))
		return
	}

	duration := gates.EffectiveDurationMinutes(ovr.Spec.DurationMinutes)
	if duration < 1 || duration > releasesv1alpha1.MaxOverrideDurationMinutes {
		addon.Fail(w, http.StatusBadRequest, "InvalidDuration", fmt.Sprintf("durationMinutes must be between 1 and %d", releasesv1alpha1.MaxOverrideDurationMinutes))
		return
	}

	if _, err := call.Workspace.Resource(freezeWindows).Get(r.Context(), ovr.Spec.FreezeRef, metav1.GetOptions{}); apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusConflict, "FreezeNotFound", fmt.Sprintf("referenced FreezeWindow %q does not exist", ovr.Spec.FreezeRef))
		return
	} else if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "checking referenced FreezeWindow failed")
		return
	}

	now := metav1.NewTime(time.Now().UTC())
	expires := metav1.NewTime(now.Add(time.Duration(duration) * time.Minute))
	note := strings.TrimSpace(in.Note)

	ovr.Status.Phase = releasesv1alpha1.OverridePhaseApproved
	ovr.Status.ApprovedBy = call.Caller.GetName()
	ovr.Status.ApprovedAt = &now
	ovr.Status.ExpiresAt = &expires
	ovr.Status.DecisionNote = note
	ovr.Status.ObservedGeneration = ovr.Generation
	meta.SetStatusCondition(&ovr.Status.Conditions, metav1.Condition{
		Type:               releasesv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "OverrideApproved",
		Message:            fmt.Sprintf("Approved by %s until %s", ovr.Status.ApprovedBy, expires.UTC().Format(time.RFC3339)),
		ObservedGeneration: ovr.Generation,
	})

	if err := updateOverrideStatus(r, call, ovr); err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "updating DeployOverride status failed")
		return
	}
	addon.Result(w, overrideSummary(ovr))
}

func denyOverride(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in struct {
		Note string `json:"note"`
	}
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "invalid JSON input")
		return
	}
	note := strings.TrimSpace(in.Note)
	if note == "" {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "note is required when denying an override")
		return
	}

	ovr, err := getOverride(r, call, call.Name)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no DeployOverride "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the DeployOverride failed")
		return
	}

	currentPhase := ovr.Status.Phase
	if currentPhase != "" && currentPhase != releasesv1alpha1.OverridePhasePending {
		addon.Fail(w, http.StatusConflict, "InvalidState", fmt.Sprintf("cannot deny override in phase %q", currentPhase))
		return
	}

	ovr.Status.Phase = releasesv1alpha1.OverridePhaseDenied
	ovr.Status.ApprovedBy = call.Caller.GetName()
	ovr.Status.DecisionNote = note
	ovr.Status.ObservedGeneration = ovr.Generation
	meta.SetStatusCondition(&ovr.Status.Conditions, metav1.Condition{
		Type:               releasesv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "OverrideDenied",
		Message:            "Denied: " + note,
		ObservedGeneration: ovr.Generation,
	})

	if err := updateOverrideStatus(r, call, ovr); err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "updating DeployOverride status failed")
		return
	}
	addon.Result(w, overrideSummary(ovr))
}

func revokeOverride(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in struct {
		Note string `json:"note"`
	}
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "invalid JSON input")
		return
	}

	ovr, err := getOverride(r, call, call.Name)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no DeployOverride "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the DeployOverride failed")
		return
	}

	if ovr.Status.Phase != releasesv1alpha1.OverridePhaseApproved {
		addon.Fail(w, http.StatusConflict, "InvalidState", fmt.Sprintf("cannot revoke override in phase %q", ovr.Status.Phase))
		return
	}

	note := strings.TrimSpace(in.Note)
	if note == "" {
		note = "Revoked by " + call.Caller.GetName()
	}

	ovr.Status.Phase = releasesv1alpha1.OverridePhaseRevoked
	ovr.Status.DecisionNote = note
	ovr.Status.ObservedGeneration = ovr.Generation
	meta.SetStatusCondition(&ovr.Status.Conditions, metav1.Condition{
		Type:               releasesv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "OverrideRevoked",
		Message:            "Revoked: " + note,
		ObservedGeneration: ovr.Generation,
	})

	if err := updateOverrideStatus(r, call, ovr); err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "updating DeployOverride status failed")
		return
	}
	addon.Result(w, overrideSummary(ovr))
}

func getOverride(r *http.Request, call addon.Call, name string) (*releasesv1alpha1.DeployOverride, error) {
	object, err := call.Workspace.Resource(deployOverrides).Get(r.Context(), name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var ovr releasesv1alpha1.DeployOverride
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, &ovr); err != nil {
		return nil, err
	}
	return &ovr, nil
}

func updateOverrideStatus(r *http.Request, call addon.Call, ovr *releasesv1alpha1.DeployOverride) error {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ovr)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(deployOverrides).UpdateStatus(r.Context(), &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{})
	return err
}

func listFreezeWindows(r *http.Request, call addon.Call) ([]releasesv1alpha1.FreezeWindow, error) {
	list, err := call.Workspace.Resource(freezeWindows).List(r.Context(), metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]releasesv1alpha1.FreezeWindow, 0, len(list.Items))
	for i := range list.Items {
		var fw releasesv1alpha1.FreezeWindow
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &fw); err != nil {
			return nil, err
		}
		out = append(out, fw)
	}
	return out, nil
}

func listDeployOverrides(r *http.Request, call addon.Call) ([]releasesv1alpha1.DeployOverride, error) {
	list, err := call.Workspace.Resource(deployOverrides).List(r.Context(), metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]releasesv1alpha1.DeployOverride, 0, len(list.Items))
	for i := range list.Items {
		var ovr releasesv1alpha1.DeployOverride
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &ovr); err != nil {
			return nil, err
		}
		out = append(out, ovr)
	}
	return out, nil
}

func overrideSummary(ovr *releasesv1alpha1.DeployOverride) map[string]any {
	out := map[string]any{
		"name":         ovr.Name,
		"freezeRef":    ovr.Spec.FreezeRef,
		"environment":  ovr.Spec.Environment,
		"service":      ovr.Spec.Service,
		"phase":        ovr.Status.Phase,
		"approvedBy":   ovr.Status.ApprovedBy,
		"decisionNote": ovr.Status.DecisionNote,
	}
	if ovr.Status.ApprovedAt != nil {
		out["approvedAt"] = ovr.Status.ApprovedAt.UTC().Format(time.RFC3339)
	}
	if ovr.Status.ExpiresAt != nil {
		out["expiresAt"] = ovr.Status.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return out
}

func main() {
	addon.Main(definition())
}

// definition is the add-on definition exercised by both main and TestTheAddonInstalls.
func definition() addon.Addon {
	return addon.Addon{
		Name:        "release-gates",
		Group:       releasesv1alpha1.GroupName,
		Version:     releasesv1alpha1.Version,
		AddToScheme: releasesv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Deployment freeze windows and time-limited, auditable deploy overrides.",
		},
		Verbs: []addon.Verb{
			{Resource: "freezewindows", Name: "check-allowed", ReadOnly: true, Handle: checkAllowed},
			{Resource: "deployoverrides", Name: "approve", Handle: approveOverride},
			{Resource: "deployoverrides", Name: "deny", Handle: denyOverride},
			{Resource: "deployoverrides", Name: "revoke", Handle: revokeOverride},
		},
		Tools: tools,
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupFreezeWindows,
			controllers.SetupDeployOverrides,
		},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Release Gates", Path: "gates"},
				{DisplayName: "Overrides", Path: "overrides"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "freezewindows", PathTemplate: "freezewindows/{name}"},
				{Resource: "deployoverrides", PathTemplate: "overrides/{name}"},
			},
		},
	}
}
