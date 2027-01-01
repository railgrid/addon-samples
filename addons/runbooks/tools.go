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

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/runbooks/runbooks"
)

// tools registers the add-on's 10 MCP tools. Every tool enforces checkAllowed
// before reading or mutating workspace resources.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_runbooks",
			Description: "List runbooks in this workspace with optional filters for service, category, severity, active status, and search query.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"service":    map[string]any{"type": "string", "description": "Filter by service name."},
					"category":   map[string]any{"type": "string", "description": "Filter by category (incident, deployment, database, security, maintenance)."},
					"severity":   map[string]any{"type": "string", "description": "Filter by severity (sev1, sev2, sev3, routine)."},
					"activeOnly": map[string]any{"type": "boolean", "description": "If true, return only active runbooks."},
					"q":          map[string]any{"type": "string", "description": "Case-insensitive search across name, title, service, owner, description, and tags."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Service    string `json:"service"`
					Category   string `json:"category"`
					Severity   string `json:"severity"`
					ActiveOnly bool   `json:"activeOnly"`
					Q          string `json:"q"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, runbooksGVR, "", "list"); err != nil {
					return nil, err
				}
				all, err := listRunbooks(ctx, call)
				if err != nil {
					return nil, fmt.Errorf("listing runbooks failed: %w", err)
				}
				svc := strings.ToLower(strings.TrimSpace(in.Service))
				cat := strings.ToLower(strings.TrimSpace(in.Category))
				sev := strings.ToLower(strings.TrimSpace(in.Severity))
				q := strings.ToLower(strings.TrimSpace(in.Q))
				out := make([]runbooks.RunbookSummary, 0, len(all))
				for i := range all {
					rb := &all[i]
					if in.ActiveOnly && !rb.Spec.Active {
						continue
					}
					if svc != "" && !strings.EqualFold(rb.Spec.Service, svc) {
						continue
					}
					if cat != "" && !strings.EqualFold(rb.Spec.Category, cat) {
						continue
					}
					if sev != "" && !strings.EqualFold(rb.Spec.Severity, sev) {
						continue
					}
					if q != "" {
						hay := strings.ToLower(strings.Join([]string{rb.Name, rb.Spec.Title, rb.Spec.Service, rb.Spec.Owner, rb.Spec.Description, strings.Join(rb.Spec.Tags, " ")}, " "))
						if !strings.Contains(hay, q) {
							continue
						}
					}
					last := ""
					if rb.Status.LastExecutedAt != nil {
						last = rb.Status.LastExecutedAt.Time.UTC().Format(time.RFC3339)
					}
					out = append(out, runbooks.RunbookSummary{
						Name:               rb.Name,
						Title:              rb.Spec.Title,
						Service:            rb.Spec.Service,
						Owner:              rb.Spec.Owner,
						Severity:           rb.Spec.Severity,
						Category:           rb.Spec.Category,
						EstimatedMinutes:   rb.Spec.EstimatedMinutes,
						StepCount:          int32(len(rb.Spec.Steps)),
						Active:             rb.Spec.Active,
						Version:            rb.Spec.Version,
						ExecutionCount:     rb.Status.ExecutionCount,
						SucceededCount:     rb.Status.SucceededCount,
						FailedCount:        rb.Status.FailedCount,
						SuccessRateBps:     rb.Status.SuccessRateBps,
						AvgDurationMinutes: rb.Status.AvgDurationMinutes,
						LastExecutedAt:     last,
						Tags:               rb.Spec.Tags,
					})
				}
				return map[string]any{"runbooks": out, "count": len(out)}, nil
			},
		},
		{
			Name:        "get_execution_detail",
			Description: "Get full details of a RunbookExecution including its parent runbook, ordered step statuses from Postgres, progress, elapsed time, and SLA variance.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "The RunbookExecution object name."},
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
					return nil, fmt.Errorf("name is required")
				}
				if err := checkAllowed(ctx, call, executionsGVR, name, "get"); err != nil {
					return nil, err
				}
				return loadExecutionDetail(ctx, db.Workspace(call.Cluster), call, name)
			},
		},
		{
			Name:        "start_runbook_execution",
			Description: "Start a new RunbookExecution from a Runbook and atomically materialize all ordered steps into Postgres.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runbook":     map[string]any{"type": "string", "description": "The Runbook object name to execute."},
					"title":       map[string]any{"type": "string", "description": "Optional execution title override."},
					"incidentRef": map[string]any{"type": "string", "description": "Optional incident reference (e.g. INC-2026-041)."},
					"environment": map[string]any{"type": "string", "description": "Environment: prod, staging, or dev."},
					"triggeredBy": map[string]any{"type": "string", "description": "Operator name starting the run."},
					"targetKind":  map[string]any{"type": "string", "description": "Optional target kind: kubernetescluster, linuxserver, macosserver, windowsserver, or instance."},
					"targetName":  map[string]any{"type": "string", "description": "Optional target Edge or Infrastructure resource name."},
					"targetLabel": map[string]any{"type": "string", "description": "Optional human-readable target label."},
				},
				"required":             []string{"runbook"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Runbook     string `json:"runbook"`
					Title       string `json:"title"`
					IncidentRef string `json:"incidentRef"`
					Environment string `json:"environment"`
					TriggeredBy string `json:"triggeredBy"`
					TargetKind  string `json:"targetKind"`
					TargetName  string `json:"targetName"`
					TargetLabel string `json:"targetLabel"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				rbName := strings.TrimSpace(in.Runbook)
				if rbName == "" {
					return nil, fmt.Errorf("runbook is required")
				}
				if err := checkAllowed(ctx, call, runbooksGVR, rbName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, executionsGVR, "", "create"); err != nil {
					return nil, err
				}
				return doStartExecution(ctx, db.Workspace(call.Cluster), call, rbName, startExecutionInput{
					Title:       in.Title,
					IncidentRef: in.IncidentRef,
					Environment: in.Environment,
					TriggeredBy: in.TriggeredBy,
					TargetKind:  in.TargetKind,
					TargetName:  in.TargetName,
					TargetLabel: in.TargetLabel,
				})
			},
		},
		{
			Name:        "update_runbook_step",
			Description: "Transition a single step in a running RunbookExecution to in_progress, completed, skipped, or failed.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"execution":      map[string]any{"type": "string", "description": "The RunbookExecution object name."},
					"stepId":         map[string]any{"type": "string", "description": "The step ID to update."},
					"stepOrder":      map[string]any{"type": "integer", "description": "The 1-based step order to update (alternative to stepId)."},
					"status":         map[string]any{"type": "string", "description": "Target status: in_progress, completed, skipped, or failed."},
					"operator":       map[string]any{"type": "string", "description": "Operator performing the step."},
					"outputNote":     map[string]any{"type": "string", "description": "Execution notes or observed output."},
					"overrideReason": map[string]any{"type": "string", "description": "Required when skipping an approval-gated step or proceeding past one."},
				},
				"required":             []string{"execution", "status"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Execution      string `json:"execution"`
					StepID         string `json:"stepId"`
					StepOrder      int32  `json:"stepOrder"`
					Status         string `json:"status"`
					Operator       string `json:"operator"`
					OutputNote     string `json:"outputNote"`
					OverrideReason string `json:"overrideReason"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				execName := strings.TrimSpace(in.Execution)
				if execName == "" {
					return nil, fmt.Errorf("execution is required")
				}
				if err := checkAllowed(ctx, call, executionsGVR, execName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, executionsGVR, execName, "update"); err != nil {
					return nil, err
				}
				return doUpdateStep(ctx, db.Workspace(call.Cluster), call, execName, updateStepInput{
					StepID:         in.StepID,
					StepOrder:      in.StepOrder,
					Status:         in.Status,
					Operator:       in.Operator,
					OutputNote:     in.OutputNote,
					OverrideReason: in.OverrideReason,
				})
			},
		},
		{
			Name:        "complete_runbook_execution",
			Description: "Finalize a running RunbookExecution as completed, failed, or aborted with an optional summary or abort reason.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"execution":   map[string]any{"type": "string", "description": "The RunbookExecution object name."},
					"state":       map[string]any{"type": "string", "description": "Final state: completed, failed, or aborted."},
					"summary":     map[string]any{"type": "string", "description": "Final summary or handoff notes."},
					"abortReason": map[string]any{"type": "string", "description": "Reason if state is aborted."},
				},
				"required":             []string{"execution", "state"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Execution   string `json:"execution"`
					State       string `json:"state"`
					Summary     string `json:"summary"`
					AbortReason string `json:"abortReason"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				execName := strings.TrimSpace(in.Execution)
				if execName == "" {
					return nil, fmt.Errorf("execution is required")
				}
				if err := checkAllowed(ctx, call, executionsGVR, execName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, executionsGVR, execName, "update"); err != nil {
					return nil, err
				}
				return doCompleteExecution(ctx, db.Workspace(call.Cluster), call, execName, completeExecutionInput{
					State:       in.State,
					Summary:     in.Summary,
					AbortReason: in.AbortReason,
				})
			},
		},
		{
			Name:        "get_reliability_metrics",
			Description: "Return per-runbook reliability metrics (success rate bps, avg duration, SLA variance) and top step bottlenecks.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"service":  map[string]any{"type": "string", "description": "Optional service filter."},
					"category": map[string]any{"type": "string", "description": "Optional category filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Service  string `json:"service"`
					Category string `json:"category"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, runbooksGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, executionsGVR, "", "list"); err != nil {
					return nil, err
				}
				rbs, err := listRunbooks(ctx, call)
				if err != nil {
					return nil, err
				}
				execs, err := listExecutions(ctx, call)
				if err != nil {
					return nil, err
				}
				bottlenecks, err := runbooks.StepBottlenecks(ctx, db.Workspace(call.Cluster), "", 15)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"reliability": runbooks.BuildReliabilityMetrics(rbs, execs, in.Service, in.Category, time.Now().UTC()),
					"bottlenecks": bottlenecks,
				}, nil
			},
		},
		{
			Name:        "search_runbook_history",
			Description: "Search and filter RunbookExecution history across the workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runbook":     map[string]any{"type": "string", "description": "Filter by Runbook object name."},
					"state":       map[string]any{"type": "string", "description": "Filter by execution state (running, completed, failed, aborted)."},
					"environment": map[string]any{"type": "string", "description": "Filter by environment (prod, staging, dev)."},
					"q":           map[string]any{"type": "string", "description": "Free-text search across execution title, incident ref, service, and summary."},
					"limit":       map[string]any{"type": "integer", "description": "Maximum number of executions to return (default 50, max 500)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Runbook     string `json:"runbook"`
					State       string `json:"state"`
					Environment string `json:"environment"`
					Q           string `json:"q"`
					Limit       int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, runbooksGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, executionsGVR, "", "list"); err != nil {
					return nil, err
				}
				limit := in.Limit
				if limit <= 0 {
					limit = 50
				}
				return loadHistory(ctx, db.Workspace(call.Cluster), call, runbooks.HistoryFilter{
					Runbook:     strings.TrimSpace(in.Runbook),
					State:       strings.TrimSpace(in.State),
					Environment: strings.TrimSpace(in.Environment),
					Query:       strings.TrimSpace(in.Q),
					Limit:       limit,
				})
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect connected optional Railgrid platform add-ons (Edges clusters/servers, Infrastructure instances/templates, Code repos/PRs, Worksuite docs, Factory pipelines/workitems, Agents).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, runbooksGVR, "", "list"); err != nil {
					return nil, err
				}
				return gatherIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_audit_doc",
			Description: "Publish a Post-Execution SRE Audit Report for a RunbookExecution to Worksuite (returns previewMarkdown and available=false cleanly if Worksuite is unavailable).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"execution":       map[string]any{"type": "string", "description": "The RunbookExecution object name."},
					"library":         map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (defaults to default)."},
					"title":           map[string]any{"type": "string", "description": "Optional document title override."},
					"rootCause":       map[string]any{"type": "string", "description": "Root cause and contributing factors."},
					"followUpActions": map[string]any{"type": "string", "description": "Follow-up and remediation checklist items."},
					"includeCommands": map[string]any{"type": "boolean", "description": "Include step CLI commands and rollback guards in the report."},
				},
				"required":             []string{"execution"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Execution       string `json:"execution"`
					Library         string `json:"library"`
					Title           string `json:"title"`
					RootCause       string `json:"rootCause"`
					FollowUpActions string `json:"followUpActions"`
					IncludeCommands bool   `json:"includeCommands"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				execName := strings.TrimSpace(in.Execution)
				if execName == "" {
					return nil, fmt.Errorf("execution is required")
				}
				if err := checkAllowed(ctx, call, executionsGVR, execName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, executionsGVR, execName, "update"); err != nil {
					return nil, err
				}
				return doPublishAuditDoc(ctx, db.Workspace(call.Cluster), call, execName, publishAuditDocInput{
					Library:         in.Library,
					Title:           in.Title,
					RootCause:       in.RootCause,
					FollowUpActions: in.FollowUpActions,
					IncludeCommands: in.IncludeCommands,
				})
			},
		},
		{
			Name:        "automate_step_workitem",
			Description: "Create a Draft-only Factory WorkItem to automate a manual step of a Runbook (never creates Active WorkItems; returns schemaLag YAML/JSON manifest if Factory rejects Draft).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runbook":            map[string]any{"type": "string", "description": "The Runbook object name."},
					"stepId":             map[string]any{"type": "string", "description": "The step ID inside the runbook to automate."},
					"pipelineRef":        map[string]any{"type": "string", "description": "Optional Factory Pipeline name."},
					"title":              map[string]any{"type": "string", "description": "Optional WorkItem title override."},
					"notes":              map[string]any{"type": "string", "description": "Additional SRE automation guidance."},
					"targetKind":         map[string]any{"type": "string", "description": "Optional target Edge/Infra kind."},
					"targetName":         map[string]any{"type": "string", "description": "Optional target Edge/Infra resource name."},
					"acceptanceCriteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional acceptance criteria list."},
				},
				"required":             []string{"runbook"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Runbook            string   `json:"runbook"`
					StepID             string   `json:"stepId"`
					PipelineRef        string   `json:"pipelineRef"`
					Title              string   `json:"title"`
					Notes              string   `json:"notes"`
					TargetKind         string   `json:"targetKind"`
					TargetName         string   `json:"targetName"`
					AcceptanceCriteria []string `json:"acceptanceCriteria"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				rbName := strings.TrimSpace(in.Runbook)
				if rbName == "" {
					return nil, fmt.Errorf("runbook is required")
				}
				if err := checkAllowed(ctx, call, runbooksGVR, rbName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, runbooksGVR, rbName, "update"); err != nil {
					return nil, err
				}
				return doAutomateStepWorkItem(ctx, call, rbName, automateStepWorkItemInput{
					StepID:             in.StepID,
					PipelineRef:        in.PipelineRef,
					Title:              in.Title,
					Notes:              in.Notes,
					TargetKind:         in.TargetKind,
					TargetName:         in.TargetName,
					AcceptanceCriteria: in.AcceptanceCriteria,
				})
			},
		},
	}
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
