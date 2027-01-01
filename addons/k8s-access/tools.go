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

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/edges"
	accessv1alpha1 "github.com/railgrid/addon-samples/addons/k8s-access/apis/v1alpha1"
)

var tools = []addon.Tool{
	{
		Name:        "request_access",
		Description: "Create a Pending AccessGrant request governed by an AccessPolicy. Never self-approves; a reviewer must approve the grant.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"policyRef":       map[string]any{"type": "string", "description": "Name of the AccessPolicy governing this request."},
				"subject":         map[string]any{"type": "string", "description": "RBAC User subject (username or email) to grant access to."},
				"durationMinutes": map[string]any{"type": "integer", "description": "Requested access duration in minutes (must not exceed the policy maximum)."},
				"justification":   map[string]any{"type": "string", "description": "Why this access is needed."},
				"name":            map[string]any{"type": "string", "description": "Optional DNS-1123 name for the AccessGrant object."},
			},
			"required":             []any{"policyRef", "subject", "durationMinutes"},
			"additionalProperties": false,
		},
		Handle: requestAccessTool,
	},
	{
		Name:        "list_active_grants",
		Description: "List currently Active AccessGrant objects in this workspace along with their remaining minutes until expiration.",
		Handle:      listActiveGrantsTool,
	},
	{
		Name:        "revoke_access",
		Description: "Revoke an Active AccessGrant so its edge Kubernetes RBAC binding is removed.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string", "description": "Name of the Active AccessGrant to revoke."},
				"note": map[string]any{"type": "string", "description": "Optional reason for revoking access."},
			},
			"required":             []any{"name"},
			"additionalProperties": false,
		},
		Handle: revokeAccessTool,
	},
	{
		Name:        "list_edge_clusters",
		Description: "List available KubernetesCluster edge objects connected to this workspace.",
		Handle:      listEdgeClustersTool,
	},
}

type grantSummary struct {
	Name             string  `json:"name"`
	PolicyRef        string  `json:"policyRef"`
	Subject          string  `json:"subject"`
	DurationMinutes  int     `json:"durationMinutes"`
	Justification    string  `json:"justification,omitempty"`
	Phase            string  `json:"phase"`
	BindingName      string  `json:"bindingName,omitempty"`
	ApprovedBy       string  `json:"approvedBy,omitempty"`
	ApprovedAt       string  `json:"approvedAt,omitempty"`
	ExpiresAt        string  `json:"expiresAt,omitempty"`
	RemainingMinutes float64 `json:"remainingMinutes,omitempty"`
	RevokedBy        string  `json:"revokedBy,omitempty"`
	RevokedAt        string  `json:"revokedAt,omitempty"`
	DecisionNote     string  `json:"decisionNote,omitempty"`
	LastError        string  `json:"lastError,omitempty"`
}

func summarizeGrant(g *accessv1alpha1.AccessGrant, now time.Time) grantSummary {
	phase := g.Status.Phase
	if phase == "" {
		phase = accessv1alpha1.GrantPhasePending
	}
	out := grantSummary{
		Name:            g.Name,
		PolicyRef:       g.Spec.PolicyRef,
		Subject:         g.Spec.Subject,
		DurationMinutes: g.Spec.DurationMinutes,
		Justification:   g.Spec.Justification,
		Phase:           phase,
		BindingName:     g.Status.BindingName,
		ApprovedBy:      g.Status.ApprovedBy,
		RevokedBy:       g.Status.RevokedBy,
		DecisionNote:    g.Status.DecisionNote,
		LastError:       g.Status.LastError,
	}
	if g.Status.ApprovedAt != nil {
		out.ApprovedAt = g.Status.ApprovedAt.UTC().Format(time.RFC3339)
	}
	if g.Status.ExpiresAt != nil {
		out.ExpiresAt = g.Status.ExpiresAt.UTC().Format(time.RFC3339)
		if phase == accessv1alpha1.GrantPhaseActive {
			rem := g.Status.ExpiresAt.Time.Sub(now).Minutes()
			if rem < 0 {
				rem = 0
			}
			out.RemainingMinutes = math.Round(rem*10) / 10
		}
	}
	if g.Status.RevokedAt != nil {
		out.RevokedAt = g.Status.RevokedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func may(ctx context.Context, call addon.Call, group, version, resource, verb, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    group,
		Version:  version,
		Resource: resource,
		Verb:     verb,
		Name:     name,
	})
	if err != nil {
		return fmt.Errorf("checking authorization for %s %s failed: %w", verb, resource, err)
	}
	if !allowed {
		return fmt.Errorf("you are not authorized to %s %s in this workspace", verb, resource)
	}
	return nil
}

func requestAccessTool(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name            string `json:"name"`
		PolicyRef       string `json:"policyRef"`
		Subject         string `json:"subject"`
		DurationMinutes int    `json:"durationMinutes"`
		Justification   string `json:"justification"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	in.PolicyRef = strings.TrimSpace(in.PolicyRef)
	in.Subject = strings.TrimSpace(in.Subject)
	in.Justification = strings.TrimSpace(in.Justification)

	if in.PolicyRef == "" || in.Subject == "" {
		return nil, fmt.Errorf("policyRef and subject are required")
	}
	if in.DurationMinutes <= 0 {
		return nil, fmt.Errorf("durationMinutes must be positive")
	}

	if err := may(ctx, call, accessGrants.Group, accessGrants.Version, accessGrants.Resource, "create", ""); err != nil {
		return nil, err
	}
	if err := may(ctx, call, accessPolicies.Group, accessPolicies.Version, accessPolicies.Resource, "get", in.PolicyRef); err != nil {
		return nil, err
	}

	policy, err := readPolicy(ctx, call.Workspace, in.PolicyRef)
	if err != nil {
		return nil, err
	}
	maxDur := policy.EffectiveMaxDurationMinutes()
	if in.DurationMinutes > maxDur {
		return nil, fmt.Errorf("durationMinutes %d exceeds policy %q maximum of %d", in.DurationMinutes, policy.Name, maxDur)
	}

	name := in.Name
	if name == "" {
		name = generateGrantName(in.PolicyRef, time.Now())
	}

	grant := &accessv1alpha1.AccessGrant{
		TypeMeta: metav1.TypeMeta{
			APIVersion: accessv1alpha1.SchemeGroupVersion.String(),
			Kind:       "AccessGrant",
		},
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: accessv1alpha1.AccessGrantSpec{
			PolicyRef:       in.PolicyRef,
			Subject:         in.Subject,
			DurationMinutes: in.DurationMinutes,
			Justification:   in.Justification,
		},
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(grant)
	if err != nil {
		return nil, err
	}
	createdObj, err := call.Workspace.Resource(accessGrants).Create(ctx, &unstructured.Unstructured{Object: raw}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil, fmt.Errorf("AccessGrant %q already exists", name)
	}
	if err != nil {
		return nil, fmt.Errorf("creating AccessGrant failed: %w", err)
	}
	var created accessv1alpha1.AccessGrant
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(createdObj.Object, &created); err != nil {
		return nil, err
	}
	// Never self-approve: newly created grants always start Pending.
	return summarizeGrant(&created, time.Now()), nil
}

func generateGrantName(policyRef string, now time.Time) string {
	prefix := strings.ToLower(policyRef)
	var b strings.Builder
	for _, r := range prefix {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
			b.WriteByte('-')
		}
	}
	clean := strings.Trim(b.String(), "-")
	if clean == "" {
		clean = "grant"
	}
	suffix := fmt.Sprintf("-%d", now.UTC().UnixNano()%100000000)
	maxLen := 63 - len(suffix)
	if len(clean) > maxLen {
		clean = strings.TrimRight(clean[:maxLen], "-")
	}
	return clean + suffix
}

func listActiveGrantsTool(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
	if err := may(ctx, call, accessGrants.Group, accessGrants.Version, accessGrants.Resource, "list", ""); err != nil {
		return nil, err
	}
	list, err := call.Workspace.Resource(accessGrants).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing AccessGrants failed: %w", err)
	}
	now := time.Now()
	out := []grantSummary{}
	for i := range list.Items {
		var g accessv1alpha1.AccessGrant
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &g); err != nil {
			return nil, err
		}
		if g.Status.Phase == accessv1alpha1.GrantPhaseActive {
			out = append(out, summarizeGrant(&g, now))
		}
	}
	return map[string]any{"grants": out}, nil
}

func revokeAccessTool(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name string `json:"name"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if err := may(ctx, call, accessGrants.Group, accessGrants.Version, accessGrants.Resource, "get", in.Name); err != nil {
		return nil, err
	}
	if err := may(ctx, call, accessGrants.Group, accessGrants.Version, accessGrants.Resource+"/revoke", "create", in.Name); err != nil {
		return nil, err
	}
	grant, err := revokeGrant(ctx, call.Workspace, in.Name, call.Caller.GetName(), in.Note, time.Now())
	if err != nil {
		return nil, err
	}
	return summarizeGrant(grant, time.Now()), nil
}

type edgeClusterSummary struct {
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

func listEdgeClustersTool(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
	if err := may(ctx, call, edges.Group, edges.Version, edges.KubernetesClusters.Resource, "list", ""); err != nil {
		return nil, err
	}
	list, err := call.Workspace.Resource(edges.KubernetesClusters).List(ctx, metav1.ListOptions{})
	if apierrors.IsNotFound(err) {
		return map[string]any{"clusters": []edgeClusterSummary{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing edge KubernetesClusters failed: %w", err)
	}
	out := make([]edgeClusterSummary, 0, len(list.Items))
	for i := range list.Items {
		item := &list.Items[i]
		connected, _, _ := unstructured.NestedBool(item.Object, "status", "connected")
		out = append(out, edgeClusterSummary{
			Name:      item.GetName(),
			Connected: connected,
		})
	}
	return map[string]any{"clusters": out}, nil
}
