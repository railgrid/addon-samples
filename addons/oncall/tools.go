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
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/incidents"
	"github.com/railgrid/addon-samples/addons/oncall/timeline"
)

// tools exposes the add-on's MCP tools. Every tool verifies caller permissions
// with call.Allowed before reading or mutating any resource or timeline row.
func tools(db *database.DB) []addon.Tool {
	store := timeline.DBStore{DB: db}
	return []addon.Tool{
		{
			Name:        "list_open_incidents",
			Description: "List open (Triggered or Acknowledged) on-call incidents in this workspace, optionally filtered by severity or service.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"severity": map[string]any{"type": "string", "description": "Optional severity filter: sev1, sev2, sev3, or sev4."},
					"service":  map[string]any{"type": "string", "description": "Optional service name filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := checkIncidentAccess(ctx, call.Allowed, "list", ""); err != nil {
					return nil, err
				}
				var in struct {
					Severity string `json:"severity"`
					Service  string `json:"service"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				items, err := listIncidents(ctx, call.Workspace)
				if err != nil {
					return nil, fmt.Errorf("listing incidents failed: %w", err)
				}
				open := make([]map[string]any, 0)
				for i := range items {
					inc := &items[i]
					phase := incidents.EffectivePhase(inc)
					if phase == oncallv1alpha1.PhaseResolved {
						continue
					}
					if in.Severity != "" && !strings.EqualFold(inc.Spec.Severity, in.Severity) {
						continue
					}
					if in.Service != "" && !strings.EqualFold(inc.Spec.Service, in.Service) {
						continue
					}
					open = append(open, map[string]any{
						"name":           inc.Name,
						"uid":            string(inc.UID),
						"title":          inc.Spec.Title,
						"service":        inc.Spec.Service,
						"severity":       inc.Spec.Severity,
						"phase":          phase,
						"connectionRef":  inc.Spec.ConnectionRef,
						"affectedEdge":   inc.Spec.AffectedEdge,
						"acknowledgedBy": inc.Status.AcknowledgedBy,
					})
				}
				return map[string]any{"count": len(open), "incidents": open}, nil
			},
		},
		{
			Name:        "get_incident_timeline",
			Description: "Fetch the audit timeline events for an incident by its object name or UID.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"incident": map[string]any{"type": "string", "description": "Incident object name or UID."},
					"limit":    map[string]any{"type": "integer", "description": "Maximum events to return (default 50, max 200)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Incident string `json:"incident"`
					Limit    int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Incident) == "" {
					if err := checkIncidentAccess(ctx, call.Allowed, "list", ""); err != nil {
						return nil, err
					}
					events, err := store.List(ctx, call.Cluster, "", in.Limit)
					if err != nil {
						return nil, fmt.Errorf("reading timeline failed: %w", err)
					}
					return map[string]any{"events": events}, nil
				}
				// Resolve object name to UID when the caller passed a name.
				incidentUID := strings.TrimSpace(in.Incident)
				if err := checkIncidentAccess(ctx, call.Allowed, "get", incidentUID); err == nil {
					if inc, getErr := getIncident(ctx, call.Workspace, incidentUID); getErr == nil {
						incidentUID = string(inc.UID)
					}
				} else {
					if listErr := checkIncidentAccess(ctx, call.Allowed, "list", ""); listErr != nil {
						return nil, listErr
					}
				}
				events, err := store.List(ctx, call.Cluster, incidentUID, in.Limit)
				if err != nil {
					return nil, fmt.Errorf("reading timeline failed: %w", err)
				}
				return map[string]any{"incidentUID": incidentUID, "events": events}, nil
			},
		},
		{
			Name:        "add_incident_note",
			Description: "Append a responder note to an incident's timeline.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":    map[string]any{"type": "string", "description": "Incident object name."},
					"message": map[string]any{"type": "string", "description": "Note text to record on the timeline."},
				},
				"required":             []string{"name", "message"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name    string `json:"name"`
					Message string `json:"message"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkIncidentAccess(ctx, call.Allowed, "get", in.Name); err != nil {
					return nil, err
				}
				if err := checkVerbAccess(ctx, call.Allowed, "incidents/add-note", "create", in.Name); err != nil {
					return nil, err
				}
				ev, _, _, err := performAddNote(ctx, call.Workspace, store, call.Cluster, in.Name, callerName(call), in.Message, time.Now().UTC())
				if err != nil {
					return nil, err
				}
				return map[string]any{"event": ev}, nil
			},
		},
		{
			Name:        "ack_incident",
			Description: "Acknowledge a Triggered incident (transitions Triggered -> Acknowledged) and record an optional note.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Incident object name."},
					"note": map[string]any{"type": "string", "description": "Optional acknowledgement note."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
					Note string `json:"note"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkIncidentAccess(ctx, call.Allowed, "get", in.Name); err != nil {
					return nil, err
				}
				if err := checkVerbAccess(ctx, call.Allowed, "incidents/ack", "create", in.Name); err != nil {
					return nil, err
				}
				inc, ev, _, _, err := performAck(ctx, call.Workspace, store, call.Cluster, in.Name, callerName(call), in.Note, time.Now().UTC())
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"name":           inc.Name,
					"phase":          inc.Status.Phase,
					"acknowledgedBy": inc.Status.AcknowledgedBy,
					"event":          ev,
				}, nil
			},
		},
		{
			Name:        "draft_postmortem",
			Description: "Generate (or store a provided) markdown postmortem draft on an incident's status and record a timeline entry.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":  map[string]any{"type": "string", "description": "Incident object name."},
					"draft": map[string]any{"type": "string", "description": "Optional markdown draft; auto-generated from incident metadata and timeline when omitted."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name  string `json:"name"`
					Draft string `json:"draft"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Name) == "" {
					return nil, errors.New("name is required")
				}
				if err := checkIncidentAccess(ctx, call.Allowed, "get", in.Name); err != nil {
					return nil, err
				}
				if err := checkIncidentAccess(ctx, call.Allowed, "update", in.Name); err != nil {
					return nil, err
				}
				inc, err := getIncident(ctx, call.Workspace, in.Name)
				if err != nil {
					return nil, fmt.Errorf("incident %q not found: %w", in.Name, err)
				}
				draft := strings.TrimSpace(in.Draft)
				if draft == "" {
					events, err := store.List(ctx, call.Cluster, string(inc.UID), 100)
					if err != nil {
						return nil, fmt.Errorf("reading incident timeline: %w", err)
					}
					lines := make([]incidents.TimelineSummaryLine, 0, len(events))
					for _, ev := range events {
						lines = append(lines, incidents.TimelineSummaryLine{
							CreatedAt: ev.CreatedAt,
							EventType: ev.EventType,
							Actor:     ev.Actor,
							Message:   ev.Message,
						})
					}
					draft = incidents.BuildPostmortemDraft(inc, lines)
				}
				if err := incidents.SetPostmortemDraft(inc, draft); err != nil {
					return nil, err
				}
				updated, err := updateIncidentStatus(ctx, call.Workspace, inc)
				if err != nil {
					return nil, fmt.Errorf("saving postmortem draft: %w", err)
				}
				ev, err := store.Append(ctx, call.Cluster, timeline.Event{
					IncidentUID: string(updated.UID),
					EventType:   timeline.EventPostmortem,
					Actor:       callerName(call),
					Message:     "Postmortem draft updated.",
					CreatedAt:   time.Now().UTC(),
				})
				if err != nil {
					return nil, fmt.Errorf("recording postmortem timeline event: %w", err)
				}
				return map[string]any{
					"name":            updated.Name,
					"postmortemDraft": updated.Status.PostmortemDraft,
					"event":           ev,
				}, nil
			},
		},
	}
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("arguments do not match input schema: %w", err)
	}
	return nil
}
