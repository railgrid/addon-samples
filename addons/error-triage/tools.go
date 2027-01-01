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
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/error-triage/providers"
	"github.com/railgrid/addon-samples/addons/error-triage/triage"
)

func tools(db *database.DB, registry *providers.Registry) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_open_errors",
			Description: "List open (Unresolved or Triaged) ErrorIssues in this workspace, optionally filtered by severity level or source.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"level":           map[string]any{"type": "string", "enum": []any{"fatal", "error", "warning"}, "description": "Optional severity filter."},
					"sourceRef":       map[string]any{"type": "string", "description": "Optional ErrorSource name filter."},
					"includeResolved": map[string]any{"type": "boolean", "description": "Include Resolved and Ignored issues when true."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				return toolListOpenErrors(ctx, call, arguments)
			},
		},
		{
			Name:        "get_error_detail",
			Description: "Get full details, stack trace summary, status, and recent Postgres triage log for one ErrorIssue.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":  map[string]any{"type": "string", "description": "The ErrorIssue object name."},
					"limit": map[string]any{"type": "integer", "description": "Maximum triage log entries to return (default 25)."},
				},
				"required":             []any{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				return toolGetErrorDetail(ctx, db, call, arguments)
			},
		},
		{
			Name:        "triage_error",
			Description: "Assign, ignore, or reopen an ErrorIssue and record an audit row in the triage log.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "description": "The ErrorIssue object name."},
					"action":   map[string]any{"type": "string", "enum": []any{"assign", "ignore", "reopen"}, "description": "Triage action to take."},
					"assignee": map[string]any{"type": "string", "description": "Owner email/handle (required when action is assign)."},
					"note":     map[string]any{"type": "string", "description": "Triage note (required when action is ignore)."},
				},
				"required":             []any{"name", "action"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				return toolTriageError(ctx, db, registry, call, arguments)
			},
		},
		{
			Name:        "resolve_error",
			Description: "Mark an ErrorIssue as Resolved with an optional note and pull request link.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "description": "The ErrorIssue object name."},
					"note":     map[string]any{"type": "string", "description": "Optional resolution note."},
					"linkedPR": map[string]any{"type": "string", "description": "Optional pull request URL or reference."},
				},
				"required":             []any{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				return toolResolveError(ctx, db, registry, call, arguments)
			},
		},
	}
}

func mayIssue(ctx context.Context, call addon.Call, verb, subresource, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:       errorIssues.Group,
		Version:     errorIssues.Version,
		Resource:    errorIssues.Resource,
		Subresource: subresource,
		Name:        name,
		Verb:        verb,
	})
	what := "errorissues"
	if subresource != "" {
		what += "/" + subresource
	}
	if err != nil {
		return fmt.Errorf("checking authorization for %s %s failed: %w", verb, what, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, what)
	}
	return nil
}

type issueSummary struct {
	Name       string `json:"name"`
	Title      string `json:"title"`
	Service    string `json:"service"`
	SourceRef  string `json:"sourceRef"`
	Level      string `json:"level"`
	Phase      string `json:"phase"`
	EventCount int64  `json:"eventCount"`
	UserCount  int64  `json:"userCount"`
	Assignee   string `json:"assignee,omitempty"`
	LastSeen   string `json:"lastSeen,omitempty"`
}

func toolListOpenErrors(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Level           string `json:"level"`
		SourceRef       string `json:"sourceRef"`
		IncludeResolved bool   `json:"includeResolved"`
	}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &in); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if err := mayIssue(ctx, call, "list", "", ""); err != nil {
		return nil, err
	}
	list, err := call.Workspace.Resource(errorIssues).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing ErrorIssues failed: %w", err)
	}
	levelFilter := strings.ToLower(strings.TrimSpace(in.Level))
	sourceFilter := strings.TrimSpace(in.SourceRef)
	out := []issueSummary{}
	for i := range list.Items {
		var iss errorsv1alpha1.ErrorIssue
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &iss); err != nil {
			return nil, err
		}
		phase := triage.EffectivePhase(iss.Status)
		if !in.IncludeResolved && (phase == errorsv1alpha1.PhaseResolved || phase == errorsv1alpha1.PhaseIgnored) {
			continue
		}
		level := providers.NormalizeLevel(iss.Spec.Level)
		if levelFilter != "" && level != levelFilter {
			continue
		}
		if sourceFilter != "" && iss.Spec.SourceRef != sourceFilter {
			continue
		}
		out = append(out, issueSummary{
			Name:       iss.Name,
			Title:      iss.Spec.Title,
			Service:    iss.Spec.Service,
			SourceRef:  iss.Spec.SourceRef,
			Level:      level,
			Phase:      phase,
			EventCount: iss.Spec.EventCount,
			UserCount:  iss.Spec.UserCount,
			Assignee:   iss.Status.Assignee,
			LastSeen:   iss.Spec.LastSeen,
		})
	}
	return map[string]any{"issues": out, "count": len(out)}, nil
}

func getIssueForTool(ctx context.Context, call addon.Call, name string) (*errorsv1alpha1.ErrorIssue, error) {
	obj, err := call.Workspace.Resource(errorIssues).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("there is no ErrorIssue %s", name)
	}
	if err != nil {
		return nil, fmt.Errorf("reading ErrorIssue %s failed: %w", name, err)
	}
	var iss errorsv1alpha1.ErrorIssue
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &iss); err != nil {
		return nil, err
	}
	return &iss, nil
}

func toolGetErrorDetail(ctx context.Context, db *database.DB, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name  string `json:"name"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if err := mayIssue(ctx, call, "get", "", in.Name); err != nil {
		return nil, err
	}
	if err := mayIssue(ctx, call, "get", "triage-log", in.Name); err != nil {
		return nil, err
	}
	iss, err := getIssueForTool(ctx, call, in.Name)
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	entries, err := triage.List(ctx, db.Workspace(call.Cluster), string(iss.UID), limit)
	if err != nil {
		return nil, fmt.Errorf("reading triage log failed")
	}
	return map[string]any{
		"name":      iss.Name,
		"spec":      iss.Spec,
		"status":    iss.Status,
		"triageLog": entries,
	}, nil
}

func toolTriageError(ctx context.Context, db *database.DB, registry *providers.Registry, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name     string `json:"name"`
		Action   string `json:"action"`
		Assignee string `json:"assignee"`
		Note     string `json:"note"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if in.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if action != triage.ActionAssign && action != triage.ActionIgnore && action != triage.ActionReopen {
		return nil, fmt.Errorf("action must be assign, ignore, or reopen")
	}
	if err := mayIssue(ctx, call, "create", action, in.Name); err != nil {
		return nil, err
	}
	if err := mayIssue(ctx, call, "get", "", in.Name); err != nil {
		return nil, err
	}
	iss, err := getIssueForTool(ctx, call, in.Name)
	if err != nil {
		return nil, err
	}
	var (
		nextStatus errorsv1alpha1.ErrorIssueStatus
		detail     string
	)
	switch action {
	case triage.ActionAssign:
		nextStatus, detail, err = triage.ApplyAssign(iss.Status, triage.AssignInput{Assignee: in.Assignee, Note: in.Note})
	case triage.ActionIgnore:
		nextStatus, detail, err = triage.ApplyIgnore(iss.Status, triage.IgnoreInput{Note: in.Note})
		if err == nil {
			detail += syncUpstreamStatus(ctx, registry, call, iss, errorsv1alpha1.PhaseIgnored)
		}
	case triage.ActionReopen:
		nextStatus, detail, err = triage.ApplyReopen(iss.Status, triage.ReopenInput{Note: in.Note})
		if err == nil {
			detail += syncUpstreamStatus(ctx, registry, call, iss, errorsv1alpha1.PhaseUnresolved)
		}
	}
	if err != nil {
		return nil, err
	}
	entry, err := triage.Record(ctx, db.Workspace(call.Cluster), string(iss.UID), action, call.Caller.GetName(), detail, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("recording triage log failed")
	}
	iss.Status = nextStatus
	if err := updateIssueStatus(ctx, call, iss); err != nil {
		return nil, fmt.Errorf("updating ErrorIssue status failed: %w", err)
	}
	return map[string]any{"name": iss.Name, "status": iss.Status, "entry": entry}, nil
}

func toolResolveError(ctx context.Context, db *database.DB, registry *providers.Registry, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name     string `json:"name"`
		Note     string `json:"note"`
		LinkedPR string `json:"linkedPR"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if err := mayIssue(ctx, call, "create", triage.ActionResolve, in.Name); err != nil {
		return nil, err
	}
	if err := mayIssue(ctx, call, "get", "", in.Name); err != nil {
		return nil, err
	}
	iss, err := getIssueForTool(ctx, call, in.Name)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	nextStatus, detail, err := triage.ApplyResolve(iss.Status, call.Caller.GetName(), now, triage.ResolveInput{
		Note:     in.Note,
		LinkedPR: in.LinkedPR,
	})
	if err != nil {
		return nil, err
	}
	detail += syncUpstreamStatus(ctx, registry, call, iss, errorsv1alpha1.PhaseResolved)
	entry, err := triage.Record(ctx, db.Workspace(call.Cluster), string(iss.UID), triage.ActionResolve, call.Caller.GetName(), detail, now)
	if err != nil {
		return nil, fmt.Errorf("recording triage log failed")
	}
	iss.Status = nextStatus
	if err := updateIssueStatus(ctx, call, iss); err != nil {
		return nil, fmt.Errorf("updating ErrorIssue status failed: %w", err)
	}
	return map[string]any{"name": iss.Name, "status": iss.Status, "entry": entry}, nil
}
