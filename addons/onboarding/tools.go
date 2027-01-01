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

	"github.com/railgrid/addon-samples/addons/onboarding/onboarding"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_onboarding_plans",
			Description: "List reusable onboarding playbook templates in this workspace with kind, duration, active flag, and task counts.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind":       map[string]any{"type": "string", "description": "Optional filter: employee, customer, contractor, or partner."},
					"activeOnly": map[string]any{"type": "boolean", "description": "Only return active playbooks when true."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Kind       string `json:"kind"`
					ActiveOnly bool   `json:"activeOnly"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, plansGVR, "", "list"); err != nil {
					return nil, err
				}
				plans, err := listPlans(ctx, call)
				if err != nil {
					return nil, err
				}
				filtered := make([]any, 0, len(plans))
				for _, p := range plans {
					if in.Kind != "" && p.Spec.Kind != in.Kind {
						continue
					}
					if in.ActiveOnly && !p.Spec.Active {
						continue
					}
					filtered = append(filtered, p)
				}
				return map[string]any{"plans": filtered}, nil
			},
		},
		{
			Name:        "list_onboarding_journeys",
			Description: "List onboarding journeys in this workspace with live progress basis points, pending tasks, and overdue task counts.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":   map[string]any{"type": "string", "description": "Optional filter: planned, active, completed, paused, or cancelled."},
					"kind":    map[string]any{"type": "string", "description": "Optional filter: employee, customer, contractor, or partner."},
					"planRef": map[string]any{"type": "string", "description": "Optional OnboardingPlan name filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					State   string `json:"state"`
					Kind    string `json:"kind"`
					PlanRef string `json:"planRef"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, journeysGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, plansGVR, "", "list"); err != nil {
					return nil, err
				}
				overview, err := buildOverview(ctx, db, call, time.Now().UTC())
				if err != nil {
					return nil, err
				}
				rawList, _ := overview["activeJourneys"].([]journeySummary)
				out := make([]journeySummary, 0, len(rawList))
				for _, j := range rawList {
					if in.State != "" && j.State != in.State {
						continue
					}
					if in.Kind != "" && j.Kind != in.Kind {
						continue
					}
					if in.PlanRef != "" && j.PlanRef != in.PlanRef {
						continue
					}
					out = append(out, j)
				}
				return map[string]any{"journeys": out, "kpis": overview["kpis"]}, nil
			},
		},
		{
			Name:        "get_journey_detail",
			Description: "Return one OnboardingJourney, its parent OnboardingPlan, phased checklist tasks, and exact progress/overdue metrics.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "OnboardingJourney object name."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := checkAllowed(ctx, call, journeysGVR, name, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, plansGVR, "", "get"); err != nil {
					return nil, err
				}
				out, _, _, err := buildJourneyDetail(ctx, db, call, name, time.Now().UTC())
				if err != nil {
					return nil, err
				}
				return out, nil
			},
		},
		{
			Name:        "start_onboarding_journey",
			Description: "Create a new OnboardingJourney from an OnboardingPlan and atomically materialize all phased checklist tasks with due dates.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"planName":     map[string]any{"type": "string", "description": "OnboardingPlan name to start from."},
					"name":         map[string]any{"type": "string", "description": "Optional lowercase DNS label for the journey."},
					"subjectName":  map[string]any{"type": "string", "description": "Hire or customer organization name."},
					"subjectEmail": map[string]any{"type": "string", "description": "Primary email for the hire or customer contact."},
					"kind":         map[string]any{"type": "string", "description": "employee, customer, contractor, or partner."},
					"department":   map[string]any{"type": "string", "description": "Department or customer segment."},
					"managerEmail": map[string]any{"type": "string", "description": "Manager or account owner email."},
					"buddyEmail":   map[string]any{"type": "string", "description": "Buddy or implementation engineer email."},
					"startDate":    map[string]any{"type": "string", "description": "UTC start date (YYYY-MM-DD); defaults to today."},
					"targetDate":   map[string]any{"type": "string", "description": "Optional target completion date (YYYY-MM-DD)."},
					"state":         map[string]any{"type": "string", "description": "planned or active (defaults to active)."},
					"notes":         map[string]any{"type": "string", "description": "Optional notes."},
					"repositoryRef": map[string]any{"type": "string", "description": "Optional Code repository name to track first PR."},
					"crmAccountRef": map[string]any{"type": "string", "description": "Optional CRM Account name for customer journeys."},
				},
				"required":             []string{"planName", "subjectName"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					PlanName string `json:"planName"`
					startJourneyInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				planName := strings.TrimSpace(in.PlanName)
				if planName == "" {
					return nil, errors.New("planName is required")
				}
				if err := checkAllowed(ctx, call, plansGVR, planName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, journeysGVR, "", "create"); err != nil {
					return nil, err
				}
				out, _, _, err := executeStartJourney(ctx, db, call, planName, in.startJourneyInput)
				if err != nil {
					return nil, err
				}
				return out, nil
			},
		},
		{
			Name:        "update_onboarding_task",
			Description: "Transition a task within an OnboardingJourney to pending, in_progress, completed, or skipped (required skips require overrideReason).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"journeyName":    map[string]any{"type": "string", "description": "OnboardingJourney object name."},
					"taskKey":        map[string]any{"type": "string", "description": "Task key within the journey."},
					"status":         map[string]any{"type": "string", "description": "pending, in_progress, completed, or skipped."},
					"note":           map[string]any{"type": "string", "description": "Optional completion or context note."},
					"overrideReason": map[string]any{"type": "string", "description": "Required when skipping a required task."},
				},
				"required":             []string{"journeyName", "taskKey", "status"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					JourneyName string `json:"journeyName"`
					updateTaskInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				journeyName := strings.TrimSpace(in.JourneyName)
				if journeyName == "" {
					return nil, errors.New("journeyName is required")
				}
				if err := checkAllowed(ctx, call, journeysGVR, journeyName, "update"); err != nil {
					return nil, err
				}
				out, _, _, err := executeUpdateTask(ctx, db, call, journeyName, in.updateTaskInput)
				if err != nil {
					return nil, err
				}
				return out, nil
			},
		},
		{
			Name:        "reassign_onboarding_task",
			Description: "Reassign an onboarding task to a different assigneeEmail and/or shift its dueDate (YYYY-MM-DD).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"journeyName":   map[string]any{"type": "string", "description": "OnboardingJourney object name."},
					"taskKey":       map[string]any{"type": "string", "description": "Task key within the journey."},
					"assigneeEmail": map[string]any{"type": "string", "description": "New assignee email address."},
					"dueDate":       map[string]any{"type": "string", "description": "Optional new due date (YYYY-MM-DD)."},
				},
				"required":             []string{"journeyName", "taskKey"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					JourneyName string `json:"journeyName"`
					reassignTaskInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				journeyName := strings.TrimSpace(in.JourneyName)
				if journeyName == "" {
					return nil, errors.New("journeyName is required")
				}
				if err := checkAllowed(ctx, call, journeysGVR, journeyName, "update"); err != nil {
					return nil, err
				}
				out, _, _, err := executeReassignTask(ctx, db, call, journeyName, in.reassignTaskInput)
				if err != nil {
					return nil, err
				}
				return out, nil
			},
		},
		{
			Name:        "get_overdue_tasks",
			Description: "List overdue onboarding tasks across all journeys in this workspace, optionally filtered by assignee email.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"assignee": map[string]any{"type": "string", "description": "Optional assignee email filter."},
					"limit":    map[string]any{"type": "integer", "description": "Max rows to return (default 100, max 500)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Assignee string `json:"assignee"`
					Limit    int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, journeysGVR, "", "list"); err != nil {
					return nil, err
				}
				today := onboarding.TodayUTC(time.Now().UTC())
				limit := in.Limit
				if limit <= 0 {
					limit = 100
				}
				tasks, err := onboarding.ListOverdue(ctx, db.Workspace(call.Cluster), today, in.Assignee, limit)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"today": onboarding.FormatDate(today),
					"count": len(tasks),
					"tasks": tasks,
				}, nil
			},
		},
		{
			Name:        "generate_welcome_doc",
			Description: "Generate a personalized Welcome Packet / 30-60-90 Day Plan Markdown Document in Worksuite for an OnboardingJourney. Returns previewMarkdown cleanly when Worksuite is not bound.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"journeyName": map[string]any{"type": "string", "description": "OnboardingJourney object name."},
					"libraryName": map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (defaults to discovered library or virtual 'default')."},
					"title":       map[string]any{"type": "string", "description": "Optional document title."},
					"customNotes": map[string]any{"type": "string", "description": "Optional personalized welcome note included at the top of the packet."},
				},
				"required":             []string{"journeyName"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					JourneyName string `json:"journeyName"`
					generateWelcomeDocInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				journeyName := strings.TrimSpace(in.JourneyName)
				if journeyName == "" {
					return nil, errors.New("journeyName is required")
				}
				if err := checkAllowed(ctx, call, journeysGVR, journeyName, "update"); err != nil {
					return nil, err
				}
				out, _, _, err := executeGenerateWelcomeDoc(ctx, db, call, journeyName, in.generateWelcomeDocInput)
				if err != nil {
					return nil, err
				}
				return out, nil
			},
		},
		{
			Name:        "provision_sandbox",
			Description: "Explicitly provision an Infrastructure Instance sandbox from a chosen Template for an OnboardingJourney. Call ONLY when explicitly requested by the user.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"journeyName": map[string]any{"type": "string", "description": "OnboardingJourney object name."},
					"template":    map[string]any{"type": "string", "description": "Infrastructure Template name to provision."},
					"namePrefix":  map[string]any{"type": "string", "description": "Optional DNS-label prefix for the generated Instance name."},
					"values":      map[string]any{"type": "object", "description": "Optional template-shaped spec.values object."},
				},
				"required":             []string{"journeyName", "template"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					JourneyName string `json:"journeyName"`
					provisionSandboxInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				journeyName := strings.TrimSpace(in.JourneyName)
				if journeyName == "" {
					return nil, errors.New("journeyName is required")
				}
				if err := checkAllowed(ctx, call, journeysGVR, journeyName, "update"); err != nil {
					return nil, err
				}
				out, _, _, err := executeProvisionSandbox(ctx, db, call, journeyName, in.provisionSandboxInput)
				if err != nil {
					return nil, err
				}
				return out, nil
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
