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

	"github.com/modelcontextprotocol/go-sdk/mcp"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	flagsv1alpha1 "github.com/railgrid/addon-samples/addons/flags/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/flags/evaluate"
)

func boolPtr(v bool) *bool { return &v }

// tools act as the add-on in the caller's workspace, so every handler checks
// call.Allowed before reading or mutating any Flag.
var tools = []addon.Tool{
	{
		Name:        "evaluate_flag",
		Title:       "Evaluate Feature Flag",
		Description: "Evaluate a feature flag for a given environment and optional subject using deterministic FNV-1a bucketing and full rule precedence.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:   true,
			IdempotentHint: true,
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":        map[string]any{"type": "string", "description": "The Flag object name."},
				"environment": map[string]any{"type": "string", "description": "Environment to evaluate (e.g. production, staging, development)."},
				"subject":     map[string]any{"type": "string", "description": "Optional subject identifier for allow/deny lists and rollout bucketing."},
			},
			"required":             []any{"name", "environment"},
			"additionalProperties": false,
		},
		Handle: evaluateFlagTool,
	},
	{
		Name:        "list_flags_summary",
		Title:       "List Flags Summary",
		Description: "Summarize all feature flags in the workspace, including kill-switch state, active environment counts, and per-environment rollout status.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:   true,
			IdempotentHint: true,
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"environment": map[string]any{"type": "string", "description": "Optional environment name to include focused rollout state for."},
			},
			"additionalProperties": false,
		},
		Handle: listFlagsSummaryTool,
	},
	{
		Name:        "toggle_flag",
		Title:       "Toggle Feature Flag",
		Description: "Enable or disable a feature flag in an environment (optionally setting rolloutPercent 0..100) and record audit metadata.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":           map[string]any{"type": "string", "description": "The Flag object name."},
				"environment":    map[string]any{"type": "string", "description": "Environment rule name to update or upsert."},
				"enabled":        map[string]any{"type": "boolean", "description": "Whether the environment rule should be enabled."},
				"rolloutPercent": map[string]any{"type": "integer", "minimum": 0, "maximum": 100, "description": "Optional rollout percentage from 0 to 100."},
				"note":           map[string]any{"type": "string", "description": "Optional reason or note for the change."},
			},
			"required":             []any{"name", "environment", "enabled"},
			"additionalProperties": false,
		},
		Handle: toggleFlagTool,
	},
}

type flagSummary struct {
	Name               string                        `json:"name"`
	Key                string                        `json:"key"`
	DisplayName        string                        `json:"displayName,omitempty"`
	DefaultValue       bool                          `json:"defaultValue"`
	KillSwitch         bool                          `json:"killSwitch"`
	ActiveEnvironments int                           `json:"activeEnvironments"`
	Tags               []string                      `json:"tags,omitempty"`
	Environments       []flagsv1alpha1.EnvironmentRule `json:"environments,omitempty"`
	SelectedEnv        *flagsv1alpha1.EnvironmentRule  `json:"selectedEnv,omitempty"`
	LastToggledBy      string                        `json:"lastToggledBy,omitempty"`
	LastToggledAt      string                        `json:"lastToggledAt,omitempty"`
}

func may(ctx context.Context, call addon.Call, verb, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    flagsResource.Group,
		Version:  flagsResource.Version,
		Resource: flagsResource.Resource,
		Verb:     verb,
		Name:     name,
	})
	if err != nil {
		return fmt.Errorf("checking whether you may %s flags failed: %w", verb, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s flags in this workspace", verb)
	}
	return nil
}

func evaluateFlagTool(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name        string `json:"name"`
		Environment string `json:"environment"`
		Subject     string `json:"subject"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Environment = strings.TrimSpace(in.Environment)
	if in.Name == "" || in.Environment == "" {
		return nil, fmt.Errorf("both name and environment are required")
	}
	if err := may(ctx, call, "get", in.Name); err != nil {
		return nil, err
	}
	flag, err := getFlag(ctx, call.Workspace, in.Name)
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("flag %q not found", in.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("reading flag %q failed: %w", in.Name, err)
	}
	return evaluate.Evaluate(flag, in.Environment, in.Subject), nil
}

func listFlagsSummaryTool(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Environment string `json:"environment"`
	}
	if len(arguments) > 0 && string(arguments) != "null" {
		if err := json.Unmarshal(arguments, &in); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if err := may(ctx, call, "list", ""); err != nil {
		return nil, err
	}
	list, err := call.Workspace.Resource(flagsResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing flags failed: %w", err)
	}
	envFilter := strings.TrimSpace(in.Environment)
	out := make([]flagSummary, 0, len(list.Items))
	killSwitched := 0
	for i := range list.Items {
		var flag flagsv1alpha1.Flag
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &flag); err != nil {
			return nil, err
		}
		if flag.Spec.KillSwitch {
			killSwitched++
		}
		s := flagSummary{
			Name:               flag.Name,
			Key:                flag.Spec.Key,
			DisplayName:        flag.Spec.DisplayName,
			DefaultValue:       flag.Spec.DefaultValue,
			KillSwitch:         flag.Spec.KillSwitch,
			ActiveEnvironments: evaluate.ActiveEnvironments(&flag),
			Tags:               flag.Spec.Tags,
			Environments:       flag.Spec.Environments,
			LastToggledBy:      flag.Status.LastToggledBy,
		}
		if flag.Status.LastToggledAt != nil {
			s.LastToggledAt = flag.Status.LastToggledAt.UTC().Format(time.RFC3339)
		}
		if envFilter != "" {
			if rule := evaluate.FindEnvironmentRule(flag.Spec.Environments, envFilter); rule != nil {
				cp := *rule
				s.SelectedEnv = &cp
			}
		}
		out = append(out, s)
	}
	return map[string]any{
		"flags":        out,
		"total":        len(out),
		"killSwitched": killSwitched,
	}, nil
}

func toggleFlagTool(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name           string `json:"name"`
		Environment    string `json:"environment"`
		Enabled        *bool  `json:"enabled"`
		RolloutPercent *int   `json:"rolloutPercent"`
		Note           string `json:"note"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Environment = strings.TrimSpace(in.Environment)
	if in.Name == "" || in.Environment == "" || in.Enabled == nil {
		return nil, fmt.Errorf("name, environment, and enabled are required")
	}
	if err := may(ctx, call, "get", in.Name); err != nil {
		return nil, err
	}
	if err := may(ctx, call, "update", in.Name); err != nil {
		return nil, err
	}
	flag, err := getFlag(ctx, call.Workspace, in.Name)
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("flag %q not found", in.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("reading flag %q failed: %w", in.Name, err)
	}
	now := time.Now().UTC()
	actor := ""
	if call.Caller != nil {
		actor = call.Caller.GetName()
	}
	rule, err := applyToggle(flag, in.Environment, *in.Enabled, in.RolloutPercent, actor, now)
	if err != nil {
		return nil, err
	}
	saved, err := persistFlagAndStatus(ctx, call.Workspace, flag)
	if err != nil {
		return nil, fmt.Errorf("updating flag %q failed: %w", in.Name, err)
	}
	toggledAt := now.Format(time.RFC3339)
	if saved.Status.LastToggledAt != nil {
		toggledAt = saved.Status.LastToggledAt.UTC().Format(time.RFC3339)
	}
	return toggleOutput{
		Flag:               saved.Name,
		Key:                saved.Spec.Key,
		Environment:        rule.Name,
		Enabled:            rule.Enabled,
		RolloutPercent:     rule.RolloutPercent,
		ActiveEnvironments: saved.Status.ActiveEnvironments,
		LastToggledBy:      saved.Status.LastToggledBy,
		LastToggledAt:      toggledAt,
		Note:               strings.TrimSpace(in.Note),
	}, nil
}
