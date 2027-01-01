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
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	releasesv1alpha1 "github.com/railgrid/addon-samples/addons/release-gates/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/release-gates/gates"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
)

var tools = []addon.Tool{
	{
		Name:        "check_deploy_allowed",
		Description: "Evaluate whether a deployment to an environment (and optional service) is currently allowed or blocked by an active FreezeWindow.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"environment": map[string]any{"type": "string", "description": "Target environment, e.g. prod."},
				"service":     map[string]any{"type": "string", "description": "Optional service name to evaluate."},
			},
			"required":             []any{"environment"},
			"additionalProperties": false,
		},
		Handle: toolCheckDeployAllowed,
	},
	{
		Name: "request_deploy_override",
		Description: "Create a Pending DeployOverride request against a FreezeWindow. " +
			"Overrides are never self-approved and require explicit reviewer approval.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":            map[string]any{"type": "string", "description": "Object name for the DeployOverride (lowercase letters, digits, '-')."},
				"freezeRef":       map[string]any{"type": "string", "description": "Name of the FreezeWindow to override."},
				"environment":     map[string]any{"type": "string", "description": "Target environment."},
				"service":         map[string]any{"type": "string", "description": "Optional service name; omit to cover all services."},
				"justification":   map[string]any{"type": "string", "description": "Why the deploy cannot wait until the freeze ends."},
				"durationMinutes": map[string]any{"type": "integer", "description": "Requested override TTL in minutes (default 60, max 240)."},
			},
			"required":             []any{"name", "freezeRef", "environment", "justification"},
			"additionalProperties": false,
		},
		Handle: toolRequestDeployOverride,
	},
	{
		Name:        "list_active_freezes",
		Description: "List FreezeWindows that are currently active in this workspace, optionally filtered by environment and service.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"environment": map[string]any{"type": "string", "description": "Optional environment filter."},
				"service":     map[string]any{"type": "string", "description": "Optional service filter."},
			},
			"additionalProperties": false,
		},
		Handle: toolListActiveFreezes,
	},
}

func may(ctx context.Context, call addon.Call, resource schema.GroupVersionResource, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    resource.Group,
		Version:  resource.Version,
		Resource: resource.Resource,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("asking whether you may %s %s failed: %w", verb, resource.Resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, resource.Resource)
	}
	return nil
}

func toolCheckDeployAllowed(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Environment string `json:"environment"`
		Service     string `json:"service"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Environment = strings.TrimSpace(in.Environment)
	in.Service = strings.TrimSpace(in.Service)
	if in.Environment == "" {
		return nil, fmt.Errorf("environment is required")
	}

	if err := may(ctx, call, freezeWindows, "list"); err != nil {
		return nil, err
	}
	if err := may(ctx, call, deployOverrides, "list"); err != nil {
		return nil, err
	}

	fwList, err := call.Workspace.Resource(freezeWindows).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing FreezeWindows failed: %w", err)
	}
	ovrList, err := call.Workspace.Resource(deployOverrides).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing DeployOverrides failed: %w", err)
	}

	freezes := make([]releasesv1alpha1.FreezeWindow, 0, len(fwList.Items))
	for i := range fwList.Items {
		var fw releasesv1alpha1.FreezeWindow
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(fwList.Items[i].Object, &fw); err != nil {
			return nil, err
		}
		freezes = append(freezes, fw)
	}
	overrides := make([]releasesv1alpha1.DeployOverride, 0, len(ovrList.Items))
	for i := range ovrList.Items {
		var ovr releasesv1alpha1.DeployOverride
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(ovrList.Items[i].Object, &ovr); err != nil {
			return nil, err
		}
		overrides = append(overrides, ovr)
	}

	return gates.Evaluate(time.Now().UTC(), in.Environment, in.Service, freezes, overrides), nil
}

func toolRequestDeployOverride(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name            string `json:"name"`
		FreezeRef       string `json:"freezeRef"`
		Environment     string `json:"environment"`
		Service         string `json:"service"`
		Justification   string `json:"justification"`
		DurationMinutes int    `json:"durationMinutes"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	in.FreezeRef = strings.TrimSpace(in.FreezeRef)
	in.Environment = strings.TrimSpace(in.Environment)
	in.Service = strings.TrimSpace(in.Service)
	in.Justification = strings.TrimSpace(in.Justification)

	if in.Name == "" || in.FreezeRef == "" || in.Environment == "" || in.Justification == "" {
		return nil, fmt.Errorf("name, freezeRef, environment, and justification are required")
	}

	duration := gates.EffectiveDurationMinutes(in.DurationMinutes)
	if duration < 1 || duration > releasesv1alpha1.MaxOverrideDurationMinutes {
		return nil, fmt.Errorf("durationMinutes must be between 1 and %d", releasesv1alpha1.MaxOverrideDurationMinutes)
	}

	if err := may(ctx, call, freezeWindows, "get"); err != nil {
		return nil, err
	}
	if err := may(ctx, call, deployOverrides, "create"); err != nil {
		return nil, err
	}

	if _, err := call.Workspace.Resource(freezeWindows).Get(ctx, in.FreezeRef, metav1.GetOptions{}); apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("FreezeWindow %q does not exist", in.FreezeRef)
	} else if err != nil {
		return nil, fmt.Errorf("checking FreezeWindow %q failed: %w", in.FreezeRef, err)
	}

	// Never self-approve: status is left unset so the reconciler initializes it to Pending.
	ovr := &releasesv1alpha1.DeployOverride{
		TypeMeta:   metav1.TypeMeta{APIVersion: releasesv1alpha1.SchemeGroupVersion.String(), Kind: "DeployOverride"},
		ObjectMeta: metav1.ObjectMeta{Name: in.Name},
		Spec: releasesv1alpha1.DeployOverrideSpec{
			FreezeRef:       in.FreezeRef,
			Environment:     in.Environment,
			Service:         in.Service,
			Requester:       call.Caller.GetName(),
			Justification:   in.Justification,
			DurationMinutes: duration,
		},
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ovr)
	if err != nil {
		return nil, err
	}
	created, err := call.Workspace.Resource(deployOverrides).Create(ctx, &unstructured.Unstructured{Object: raw}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil, fmt.Errorf("there is a DeployOverride named %s already", in.Name)
	}
	if apierrors.IsInvalid(err) {
		return nil, fmt.Errorf("the DeployOverride is not valid: %w", err)
	}
	if err != nil {
		return nil, fmt.Errorf("creating DeployOverride failed: %w", err)
	}

	var out releasesv1alpha1.DeployOverride
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &out); err != nil {
		return nil, err
	}
	return map[string]any{
		"name":            out.Name,
		"freezeRef":       out.Spec.FreezeRef,
		"environment":     out.Spec.Environment,
		"service":         out.Spec.Service,
		"requester":       out.Spec.Requester,
		"durationMinutes": out.Spec.DurationMinutes,
		"phase":           releasesv1alpha1.OverridePhasePending,
	}, nil
}

func toolListActiveFreezes(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Environment string `json:"environment"`
		Service     string `json:"service"`
	}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &in); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	in.Environment = strings.TrimSpace(in.Environment)
	in.Service = strings.TrimSpace(in.Service)

	if err := may(ctx, call, freezeWindows, "list"); err != nil {
		return nil, err
	}

	list, err := call.Workspace.Resource(freezeWindows).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing FreezeWindows failed: %w", err)
	}

	now := time.Now().UTC()
	active := []map[string]any{}
	for i := range list.Items {
		var fw releasesv1alpha1.FreezeWindow
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &fw); err != nil {
			return nil, err
		}
		phase, isActive, _, _ := gates.FreezePhaseAt(now, &fw)
		if !isActive {
			continue
		}
		if in.Environment != "" && !gates.FreezeMatches(&fw, in.Environment, in.Service) {
			continue
		}
		active = append(active, map[string]any{
			"name":         fw.Name,
			"displayName":  fw.Spec.DisplayName,
			"environments": fw.Spec.Environments,
			"services":     fw.Spec.Services,
			"startsAt":     fw.Spec.StartsAt.UTC().Format(time.RFC3339),
			"endsAt":       fw.Spec.EndsAt.UTC().Format(time.RFC3339),
			"reason":       fw.Spec.Reason,
			"owner":        fw.Spec.Owner,
			"phase":        phase,
		})
	}
	return map[string]any{"activeFreezes": active}, nil
}
