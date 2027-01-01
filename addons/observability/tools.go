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
	"regexp"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/monitors"
	"github.com/railgrid/addon-samples/addons/observability/providers"
	"github.com/railgrid/addon-samples/addons/observability/silence"
)

var nonDNSChars = regexp.MustCompile(`[^a-z0-9-]+`)

// tools exposes read & draft MCP tools to assistants. It intentionally does NOT
// expose approve/reject/revoke so humans remain in the approval loop.
func tools(db *database.DB) []addon.Tool {
	return toolsWithDeps(db, monitors.NewPostgresStore(), defaultAccessCheck)
}

func toolsWithDeps(db *database.DB, store monitors.Store, check accessCheck) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "query_telemetry",
			Description: "Run a read-only metrics or logs query against a TelemetrySource in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"source":       map[string]any{"type": "string", "description": "TelemetrySource object name."},
					"kind":         map[string]any{"type": "string", "enum": []string{"metrics", "logs"}, "description": "Query type."},
					"query":        map[string]any{"type": "string", "description": "PromQL, Datadog metric query, or log search filter."},
					"rangeMinutes": map[string]any{"type": "integer", "description": "Lookback window in minutes (default 60, max 1440)."},
				},
				"required":             []string{"source", "kind", "query"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Source       string `json:"source"`
					Kind         string `json:"kind"`
					Query        string `json:"query"`
					RangeMinutes int    `json:"rangeMinutes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				source := strings.TrimSpace(in.Source)
				if source == "" {
					return nil, fmt.Errorf("source is required")
				}
				if err := mayAccess(ctx, call, check, telemetrySources.Resource, source, "get"); err != nil {
					return nil, err
				}
				req, err := providers.NormalizeQueryRequest(providers.QueryRequest{
					Kind:         in.Kind,
					Query:        in.Query,
					RangeMinutes: in.RangeMinutes,
				})
				if err != nil {
					return nil, err
				}
				return executeSourceQuery(ctx, call.Workspace, source, req)
			},
		},
		{
			Name:        "list_firing_monitors",
			Description: "List monitors currently firing (Alert state) in this workspace, optionally filtered by service.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"service": map[string]any{"type": "string", "description": "Optional service name filter."},
					"limit":   map[string]any{"type": "integer", "description": "Maximum monitors to return (default 50)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Service string `json:"service"`
					Limit   int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, check, telemetrySources.Resource, "", "list"); err != nil {
					return nil, err
				}
				limit := in.Limit
				if limit <= 0 || limit > 200 {
					limit = 50
				}
				var ws database.Workspace
				if db != nil {
					ws = db.Workspace(call.Cluster)
				}
				items, err := store.List(ctx, ws, monitors.Filter{
					State:   providers.StateAlert,
					Service: in.Service,
					Limit:   limit,
				})
				if err != nil {
					return nil, fmt.Errorf("reading firing monitors failed: %w", err)
				}
				return map[string]any{"monitors": items}, nil
			},
		},
		{
			Name:        "draft_silence_request",
			Description: "Draft a PendingApproval SilenceRequest for a monitor. A human operator must approve it in the console before the silence activates.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sourceRef":       map[string]any{"type": "string", "description": "TelemetrySource object name."},
					"monitorID":       map[string]any{"type": "string", "description": "Monitor ID to silence."},
					"monitorName":     map[string]any{"type": "string", "description": "Optional human-readable monitor name."},
					"durationMinutes": map[string]any{"type": "integer", "description": "Requested silence duration in minutes (default 30, max 480)."},
					"reason":          map[string]any{"type": "string", "description": "Why this monitor should be silenced."},
				},
				"required":             []string{"sourceRef", "monitorID", "reason"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					SourceRef       string `json:"sourceRef"`
					MonitorID       string `json:"monitorID"`
					MonitorName     string `json:"monitorName"`
					DurationMinutes int32  `json:"durationMinutes"`
					Reason          string `json:"reason"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, check, silenceRequests.Resource, "", "create"); err != nil {
					return nil, err
				}
				in.SourceRef = strings.TrimSpace(in.SourceRef)
				in.MonitorID = strings.TrimSpace(in.MonitorID)
				in.Reason = strings.TrimSpace(in.Reason)
				if in.SourceRef == "" || in.MonitorID == "" || in.Reason == "" {
					return nil, fmt.Errorf("sourceRef, monitorID, and reason are required")
				}
				duration := int32(silence.EffectiveDuration(in.DurationMinutes).Minutes())
				requester := "assistant"
				if call.Caller != nil && call.Caller.GetName() != "" {
					requester = call.Caller.GetName()
				}
				name := draftSilenceName(in.MonitorID, time.Now().UTC())
				sr := obsv1alpha1.SilenceRequest{
					TypeMeta: metav1.TypeMeta{
						APIVersion: obsv1alpha1.SchemeGroupVersion.String(),
						Kind:       "SilenceRequest",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name: name,
					},
					Spec: obsv1alpha1.SilenceRequestSpec{
						SourceRef:       in.SourceRef,
						MonitorID:       in.MonitorID,
						MonitorName:     strings.TrimSpace(in.MonitorName),
						DurationMinutes: duration,
						Reason:          in.Reason,
						Requester:       requester,
					},
				}
				raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&sr)
				if err != nil {
					return nil, err
				}
				created, err := call.Workspace.Resource(silenceRequests).Create(ctx, &unstructured.Unstructured{Object: raw}, metav1.CreateOptions{})
				if err != nil {
					return nil, fmt.Errorf("creating silence request failed: %w", err)
				}
				return map[string]any{
					"name":      created.GetName(),
					"phase":     obsv1alpha1.SilencePhasePendingApproval,
					"sourceRef": in.SourceRef,
					"monitorID": in.MonitorID,
					"message":   "SilenceRequest created in PendingApproval; a human operator must approve it in Silences & Sources.",
				}, nil
			},
		},
	}
}

func draftSilenceName(monitorID string, now time.Time) string {
	slug := strings.ToLower(strings.TrimSpace(monitorID))
	slug = nonDNSChars.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "monitor"
	}
	if len(slug) > 36 {
		slug = strings.TrimRight(slug[:36], "-")
	}
	return fmt.Sprintf("silence-%s-%d", slug, now.Unix())
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("the arguments are not what the tool's input schema says: %w", err)
	}
	return nil
}
