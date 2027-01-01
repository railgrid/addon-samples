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

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "get_status_summary",
			Description: "Get the overall workspace status banner, KPIs, grouped components with 90-day uptime strips, active incidents, and upcoming maintenance windows.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := requireAllowed(ctx, call, serviceComponentsGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireAllowed(ctx, call, statusIncidentsGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireAllowed(ctx, call, maintenanceWindowsGVR, "", "list"); err != nil {
					return nil, err
				}
				return loadSummary(ctx, db, call)
			},
		},
		{
			Name:        "create_incident",
			Description: "Create a new StatusIncident and optionally append its initial timeline update.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":               map[string]any{"type": "string", "description": "Optional DNS-label object name; generated from title if omitted."},
					"title":              map[string]any{"type": "string", "description": "Concise incident title."},
					"impact":             map[string]any{"type": "string", "enum": []string{"none", "minor", "major", "critical"}, "description": "Customer impact severity."},
					"status":             map[string]any{"type": "string", "enum": []string{"investigating", "identified", "monitoring", "resolved"}, "description": "Initial status (default investigating)."},
					"affectedComponents": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "ServiceComponent object names affected."},
					"message":            map[string]any{"type": "string", "description": "Optional initial timeline update message."},
					"author":             map[string]any{"type": "string", "description": "Optional update author."},
				},
				"required":             []string{"title"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := requireAllowed(ctx, call, statusIncidentsGVR, "", "create"); err != nil {
					return nil, err
				}
				var in struct {
					Name               string   `json:"name"`
					Title              string   `json:"title"`
					Impact             string   `json:"impact"`
					Status             string   `json:"status"`
					AffectedComponents []string `json:"affectedComponents"`
					Message            string   `json:"message"`
					Author             string   `json:"author"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				title := strings.TrimSpace(in.Title)
				if title == "" {
					return nil, fmt.Errorf("title is required")
				}
				impact := statuspage.EffectiveIncidentImpact(in.Impact)
				if err := statuspage.ValidateIncidentImpact(impact); err != nil {
					return nil, err
				}
				st := statuspage.EffectiveIncidentStatus(in.Status)
				if err := statuspage.ValidateIncidentStatus(st); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					name = slugName("inc", title)
				}
				now := time.Now().UTC()
				started := metav1.NewTime(now)
				inc := &statusv1alpha1.StatusIncident{
					TypeMeta:   metav1.TypeMeta{APIVersion: statusv1alpha1.SchemeGroupVersion.String(), Kind: "StatusIncident"},
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: statusv1alpha1.StatusIncidentSpec{
						Title:              title,
						Impact:             impact,
						Status:             st,
						AffectedComponents: in.AffectedComponents,
						StartedAt:          &started,
					},
				}
				if st == statusv1alpha1.IncidentResolved {
					inc.Spec.ResolvedAt = &started
				}
				created, err := createObject(ctx, call, statusIncidentsGVR, inc)
				if err != nil {
					return nil, err
				}
				var update *statuspage.IncidentUpdate
				if strings.TrimSpace(in.Message) != "" {
					u, err := statuspage.InsertUpdate(ctx, db.Workspace(call.Cluster), statuspage.IncidentUpdate{
						IncidentUID:  string(created.GetUID()),
						IncidentName: created.GetName(),
						Status:       st,
						Message:      in.Message,
						Author:       callerName(call, in.Author),
						CreatedAt:    now,
					})
					if err != nil {
						return nil, err
					}
					update = &u
				}
				return map[string]any{
					"name":   created.GetName(),
					"uid":    string(created.GetUID()),
					"title":  title,
					"impact": impact,
					"status": st,
					"update": update,
				}, nil
			},
		},
		{
			Name:        "post_incident_update",
			Description: "Append a chronological timeline update to an existing StatusIncident and optionally transition its status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"incident": map[string]any{"type": "string", "description": "StatusIncident object name."},
					"status":   map[string]any{"type": "string", "enum": []string{"investigating", "identified", "monitoring", "resolved"}, "description": "Optional new status."},
					"message":  map[string]any{"type": "string", "description": "Timeline update message."},
					"author":   map[string]any{"type": "string", "description": "Optional author name."},
				},
				"required":             []string{"incident", "message"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Incident string `json:"incident"`
					Status   string `json:"status"`
					Message  string `json:"message"`
					Author   string `json:"author"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Incident)
				if name == "" {
					return nil, fmt.Errorf("incident is required")
				}
				if err := requireAllowed(ctx, call, statusIncidentsGVR, name, "update"); err != nil {
					return nil, err
				}
				return doPostIncidentUpdate(ctx, db, call, name, in.Status, in.Message, in.Author)
			},
		},
		{
			Name:        "resolve_incident",
			Description: "Resolve an existing StatusIncident, optionally recording a postmortem summary and resolution message.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"incident":          map[string]any{"type": "string", "description": "StatusIncident object name."},
					"message":           map[string]any{"type": "string", "description": "Optional resolution timeline message."},
					"postmortemSummary": map[string]any{"type": "string", "description": "Optional root cause / mitigation summary."},
					"author":            map[string]any{"type": "string", "description": "Optional author name."},
					"resolvedAt":        map[string]any{"type": "string", "description": "Optional RFC 3339 resolution timestamp."},
				},
				"required":             []string{"incident"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Incident          string `json:"incident"`
					Message           string `json:"message"`
					PostmortemSummary string `json:"postmortemSummary"`
					Author            string `json:"author"`
					ResolvedAt        string `json:"resolvedAt"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Incident)
				if name == "" {
					return nil, fmt.Errorf("incident is required")
				}
				if err := requireAllowed(ctx, call, statusIncidentsGVR, name, "update"); err != nil {
					return nil, err
				}
				return doResolveIncident(ctx, db, call, name, in.Message, in.PostmortemSummary, in.Author, in.ResolvedAt)
			},
		},
		{
			Name:        "set_component_status",
			Description: "Update the operational status of a ServiceComponent.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"component": map[string]any{"type": "string", "description": "ServiceComponent object name."},
					"status":    map[string]any{"type": "string", "enum": []string{"operational", "degraded", "partial_outage", "major_outage", "maintenance"}, "description": "Target status."},
				},
				"required":             []string{"component", "status"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Component string `json:"component"`
					Status    string `json:"status"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Component)
				if name == "" {
					return nil, fmt.Errorf("component is required")
				}
				if err := requireAllowed(ctx, call, serviceComponentsGVR, name, "update"); err != nil {
					return nil, err
				}
				comp, err := doSetComponentStatus(ctx, call, name, in.Status)
				if err != nil {
					return nil, err
				}
				return map[string]any{"component": comp.Name, "status": comp.Spec.Status}, nil
			},
		},
		{
			Name:        "schedule_maintenance",
			Description: "Schedule a planned MaintenanceWindow affecting one or more ServiceComponents.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":               map[string]any{"type": "string", "description": "Optional DNS-label object name; generated from title if omitted."},
					"title":              map[string]any{"type": "string", "description": "Maintenance title."},
					"description":        map[string]any{"type": "string", "description": "Customer-facing maintenance details."},
					"affectedComponents": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "ServiceComponent object names affected."},
					"scheduledStart":     map[string]any{"type": "string", "description": "Start time in RFC 3339 format."},
					"scheduledEnd":       map[string]any{"type": "string", "description": "End time in RFC 3339 format."},
				},
				"required":             []string{"title", "scheduledStart", "scheduledEnd"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := requireAllowed(ctx, call, maintenanceWindowsGVR, "", "create"); err != nil {
					return nil, err
				}
				var in struct {
					Name               string   `json:"name"`
					Title              string   `json:"title"`
					Description        string   `json:"description"`
					AffectedComponents []string `json:"affectedComponents"`
					ScheduledStart     string   `json:"scheduledStart"`
					ScheduledEnd       string   `json:"scheduledEnd"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				title := strings.TrimSpace(in.Title)
				if title == "" {
					return nil, fmt.Errorf("title is required")
				}
				start, err := time.Parse(time.RFC3339, strings.TrimSpace(in.ScheduledStart))
				if err != nil {
					return nil, fmt.Errorf("scheduledStart must be RFC 3339: %w", err)
				}
				end, err := time.Parse(time.RFC3339, strings.TrimSpace(in.ScheduledEnd))
				if err != nil {
					return nil, fmt.Errorf("scheduledEnd must be RFC 3339: %w", err)
				}
				if !end.After(start) {
					return nil, fmt.Errorf("scheduledEnd must be after scheduledStart")
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					name = slugName("maint", title)
				}
				mw := &statusv1alpha1.MaintenanceWindow{
					TypeMeta:   metav1.TypeMeta{APIVersion: statusv1alpha1.SchemeGroupVersion.String(), Kind: "MaintenanceWindow"},
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: statusv1alpha1.MaintenanceWindowSpec{
						Title:              title,
						Description:        strings.TrimSpace(in.Description),
						AffectedComponents: in.AffectedComponents,
						ScheduledStart:     metav1.NewTime(start.UTC()),
						ScheduledEnd:       metav1.NewTime(end.UTC()),
						Status:             statusv1alpha1.MaintenanceScheduled,
					},
				}
				created, err := createObject(ctx, call, maintenanceWindowsGVR, mw)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"name":           created.GetName(),
					"uid":            string(created.GetUID()),
					"title":          title,
					"scheduledStart": start.UTC().Format(time.RFC3339),
					"scheduledEnd":   end.UTC().Format(time.RFC3339),
					"status":         statusv1alpha1.MaintenanceScheduled,
				}, nil
			},
		},
		{
			Name:        "list_incidents",
			Description: "List StatusIncidents in this workspace, optionally filtered by status (active, resolved, or a specific phase) or component.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status":    map[string]any{"type": "string", "description": "Optional filter: active, investigating, identified, monitoring, or resolved."},
					"component": map[string]any{"type": "string", "description": "Optional ServiceComponent object name filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := requireAllowed(ctx, call, statusIncidentsGVR, "", "list"); err != nil {
					return nil, err
				}
				var in struct {
					Status    string `json:"status"`
					Component string `json:"component"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				all, err := listIncidents(ctx, call)
				if err != nil {
					return nil, err
				}
				statusFilter := strings.TrimSpace(in.Status)
				compFilter := strings.TrimSpace(in.Component)
				now := time.Now().UTC()
				items := []statuspage.IncidentSummary{}
				for _, inc := range all {
					st := statuspage.EffectiveIncidentStatus(inc.Spec.Status)
					if statusFilter == "active" && st == statusv1alpha1.IncidentResolved {
						continue
					}
					if statusFilter != "" && statusFilter != "active" && st != statusFilter {
						continue
					}
					if compFilter != "" {
						found := false
						for _, c := range inc.Spec.AffectedComponents {
							if c == compFilter {
								found = true
								break
							}
						}
						if !found {
							continue
						}
					}
					items = append(items, statuspage.IncidentSummary{
						Name:               inc.Name,
						UID:                string(inc.UID),
						Title:              inc.Spec.Title,
						Impact:             statuspage.EffectiveIncidentImpact(inc.Spec.Impact),
						Status:             st,
						AffectedComponents: inc.Spec.AffectedComponents,
						UpdateCount:        inc.Status.UpdateCount,
						DurationMinutes:    inc.Status.DurationMinutes,
						PostmortemSummary:  inc.Spec.PostmortemSummary,
					})
				}
				return map[string]any{"asOf": now, "incidents": items}, nil
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect connected optional platform integrations in this workspace: live Edge clusters & Linux servers, Infrastructure instances, Worksuite documents, Factory pipelines & WorkItems, and Agents.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				compErr := requireAllowed(ctx, call, serviceComponentsGVR, "", "list")
				incErr := requireAllowed(ctx, call, statusIncidentsGVR, "", "list")
				if compErr != nil && incErr != nil {
					return nil, fmt.Errorf("you are not allowed to inspect workspace integrations in this workspace")
				}
				return gatherIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_postmortem_doc",
			Description: "Generate and publish a blameless postmortem Markdown Document to Worksuite from a StatusIncident and its Postgres timeline updates. Returns previewMarkdown if Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"incident":    map[string]any{"type": "string", "description": "StatusIncident object name."},
					"library":     map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (defaults to workspace library or 'default')."},
					"title":       map[string]any{"type": "string", "description": "Optional document title."},
					"rootCause":   map[string]any{"type": "string", "description": "Root cause summary."},
					"mitigation":  map[string]any{"type": "string", "description": "Mitigation and recovery details."},
					"actionItems": map[string]any{"type": "string", "description": "Newline-separated preventive action items."},
				},
				"required":             []string{"incident"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Incident    string `json:"incident"`
					Library     string `json:"library"`
					Title       string `json:"title"`
					RootCause   string `json:"rootCause"`
					Mitigation  string `json:"mitigation"`
					ActionItems string `json:"actionItems"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Incident)
				if name == "" {
					return nil, fmt.Errorf("incident is required")
				}
				if err := requireAllowed(ctx, call, statusIncidentsGVR, name, "update"); err != nil {
					return nil, err
				}
				return performPublishPostmortem(ctx, db, call, name, publishPostmortemRequest{
					Library:     in.Library,
					Title:       in.Title,
					RootCause:   in.RootCause,
					Mitigation:  in.Mitigation,
					ActionItems: in.ActionItems,
				})
			},
		},
		{
			Name:        "create_followup_workitem",
			Description: "Create a Draft-only Factory WorkItem for post-incident remediation. Strictly forces spec.state: \"Draft\" and returns copyable YAML/JSON if Factory is unavailable or rejects Draft.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"incident":           map[string]any{"type": "string", "description": "StatusIncident object name."},
					"pipelineRef":        map[string]any{"type": "string", "description": "Optional Factory Pipeline name."},
					"title":              map[string]any{"type": "string", "description": "Optional WorkItem title."},
					"description":        map[string]any{"type": "string", "description": "Remediation scope and details."},
					"acceptanceCriteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Acceptance criteria list."},
					"priority":           map[string]any{"type": "integer", "description": "Optional priority integer."},
				},
				"required":             []string{"incident"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Incident           string   `json:"incident"`
					PipelineRef        string   `json:"pipelineRef"`
					Title              string   `json:"title"`
					Description        string   `json:"description"`
					AcceptanceCriteria []string `json:"acceptanceCriteria"`
					Priority           int      `json:"priority"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Incident)
				if name == "" {
					return nil, fmt.Errorf("incident is required")
				}
				if err := requireAllowed(ctx, call, statusIncidentsGVR, name, "update"); err != nil {
					return nil, err
				}
				return performCreateFollowupWorkItem(ctx, db, call, name, createFollowupWorkItemRequest{
					PipelineRef:        in.PipelineRef,
					Title:              in.Title,
					Description:        in.Description,
					AcceptanceCriteria: in.AcceptanceCriteria,
					Priority:           in.Priority,
				})
			},
		},
	}
}

func slugName(prefix, title string) string {
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) > 36 {
		slug = strings.Trim(slug[:36], "-")
	}
	if slug == "" {
		slug = "event"
	}
	return fmt.Sprintf("%s-%s-%d", prefix, slug, time.Now().UTC().Unix()%100000)
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
