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

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/approvals/approvals"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_pending_approvals",
			Description: "List pending approval requests in this workspace sorted by SLA urgency, optionally filtered by approver email, category, or priority.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"actor":    map[string]any{"type": "string", "description": "Filter to requests awaiting approval from this actor/email in the current stage."},
					"category": map[string]any{"type": "string", "enum": []string{"purchase", "access", "security", "legal", "headcount"}},
					"priority": map[string]any{"type": "string", "enum": []string{"low", "normal", "high", "urgent"}},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Actor, Category, Priority string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadRequests(ctx, call, ""); err != nil {
					return nil, err
				}
				items, err := queryInbox(ctx, db, call, inboxFilter{
					Actor:    strings.TrimSpace(in.Actor),
					State:    approvalsv1alpha1.StatePending,
					Category: strings.TrimSpace(in.Category),
					Priority: strings.TrimSpace(in.Priority),
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"items": items, "total": len(items)}, nil
			},
		},
		{
			Name:        "get_approval_request",
			Description: "Get full details, stage quorum progress, and immutable decision history for a single ApprovalRequest.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "The ApprovalRequest object name."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Name string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := mayReadRequests(ctx, call, name); err != nil {
					return nil, err
				}
				req, err := getRequestObj(ctx, call, name)
				if err != nil {
					return nil, err
				}
				var policy *approvalsv1alpha1.ApprovalPolicy
				if req.Spec.PolicyRef != "" && mayReadPolicies(ctx, call, req.Spec.PolicyRef) == nil {
					policy, _ = getPolicyObj(ctx, call, req.Spec.PolicyRef)
				}
				decisions, err := approvals.ListDecisionsForRequest(ctx, db.Workspace(call.Cluster), string(req.UID))
				if err != nil {
					return nil, err
				}
				enriched := approvals.EnrichRequest(*req, policy, decisions, time.Now().UTC())
				return map[string]any{
					"request":   req,
					"summary":   enriched,
					"policy":    policy,
					"decisions": decisions,
				}, nil
			},
		},
		{
			Name:        "create_approval_request",
			Description: "Create a new ApprovalRequest governed by an existing ApprovalPolicy. Computes the SLA deadline automatically from the policy.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "title", "category", "policyRef", "requester"},
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "DNS-safe object name (e.g. req-datadog-renewal)."},
					"title":         map[string]any{"type": "string"},
					"description":   map[string]any{"type": "string"},
					"category":      map[string]any{"type": "string", "enum": []string{"purchase", "access", "security", "legal", "headcount"}},
					"policyRef":     map[string]any{"type": "string"},
					"requester":     map[string]any{"type": "string"},
					"team":          map[string]any{"type": "string"},
					"amountCents":   map[string]any{"type": "integer", "minimum": 0},
					"currency":      map[string]any{"type": "string"},
					"priority":      map[string]any{"type": "string", "enum": []string{"low", "normal", "high", "urgent"}},
					"justification": map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name          string `json:"name"`
					Title         string `json:"title"`
					Description   string `json:"description"`
					Category      string `json:"category"`
					PolicyRef     string `json:"policyRef"`
					Requester     string `json:"requester"`
					Team          string `json:"team"`
					AmountCents   int64  `json:"amountCents"`
					Currency      string `json:"currency"`
					Priority      string `json:"priority"`
					Justification string `json:"justification"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayCreateRequests(ctx, call); err != nil {
					return nil, err
				}
				reqName := strings.TrimSpace(in.Name)
				if reqName == "" {
					return nil, errors.New("name is required")
				}
				policyRef := strings.TrimSpace(in.PolicyRef)
				if policyRef == "" {
					return nil, errors.New("policyRef is required")
				}
				category := strings.TrimSpace(in.Category)
				if !approvals.ValidCategories[category] {
					return nil, fmt.Errorf("invalid category %q", in.Category)
				}
				priority := strings.TrimSpace(in.Priority)
				if priority == "" {
					priority = approvalsv1alpha1.PriorityNormal
				}
				if !approvals.ValidPriorities[priority] {
					return nil, fmt.Errorf("invalid priority %q", in.Priority)
				}
				currency := strings.ToUpper(strings.TrimSpace(in.Currency))
				if currency == "" {
					currency = "USD"
				}
				policy, err := getPolicyObj(ctx, call, policyRef)
				if err != nil {
					return nil, fmt.Errorf("policy %q could not be loaded: %w", policyRef, err)
				}
				now := time.Now().UTC()
				slaHours := policy.Spec.SLAHours
				if slaHours <= 0 {
					slaHours = 24
				}
				req := &approvalsv1alpha1.ApprovalRequest{
					ObjectMeta: metav1.ObjectMeta{Name: reqName},
					Spec: approvalsv1alpha1.ApprovalRequestSpec{
						Title:             strings.TrimSpace(in.Title),
						Description:       strings.TrimSpace(in.Description),
						Category:          category,
						PolicyRef:         policyRef,
						Requester:         strings.TrimSpace(in.Requester),
						Team:              strings.TrimSpace(in.Team),
						AmountCents:       in.AmountCents,
						Currency:          currency,
						Priority:          priority,
						State:             approvalsv1alpha1.StatePending,
						CurrentStageIndex: 0,
						SubmittedAt:       approvals.FormatTimestamp(now),
						DueAt:             approvals.FormatTimestamp(now.Add(time.Duration(slaHours) * time.Hour)),
						Justification:     strings.TrimSpace(in.Justification),
					},
				}
				created, err := createRequestObj(ctx, call, req)
				if err != nil {
					return nil, err
				}
				return created, nil
			},
		},
		{
			Name:        "decide_approval",
			Description: "Record an approve, reject, escalate, or cancel decision on a pending ApprovalRequest. Enforces stage quorum and prevents duplicate approvals.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "decision"},
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "description": "The ApprovalRequest object name."},
					"decision": map[string]any{"type": "string", "enum": []string{"approve", "reject", "escalate", "cancel"}},
					"actor":    map[string]any{"type": "string", "description": "Actor identifier; defaults to the authenticated caller."},
					"comment":  map[string]any{"type": "string", "description": "Required when decision is reject."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name     string `json:"name"`
					Decision string `json:"decision"`
					Actor    string `json:"actor"`
					Comment  string `json:"comment"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := mayActOnRequest(ctx, call, name); err != nil {
					return nil, err
				}
				result, _, _, err := executeDecision(ctx, db, call, name, in.Decision, in.Actor, in.Comment)
				if err != nil {
					return nil, err
				}
				return result, nil
			},
		},
		{
			Name:        "list_approval_policies",
			Description: "List approval policies configured in this workspace with stage definitions, quorum requirements, SLA targets, and request counts.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"category": map[string]any{"type": "string", "enum": []string{"purchase", "access", "security", "legal", "headcount"}},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Category string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadPolicies(ctx, call, ""); err != nil {
					return nil, err
				}
				policies, err := listPolicyObjs(ctx, call)
				if err != nil {
					return nil, err
				}
				out := make([]approvalsv1alpha1.ApprovalPolicy, 0, len(policies))
				cat := strings.TrimSpace(in.Category)
				for _, p := range policies {
					if cat != "" && p.Spec.Category != cat {
						continue
					}
					out = append(out, p)
				}
				return map[string]any{"policies": out, "total": len(out)}, nil
			},
		},
		{
			Name:        "get_approval_audit",
			Description: "Read the immutable decision audit trail for this workspace or for a specific ApprovalRequest, with optional safe substring search.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"request": map[string]any{"type": "string", "description": "Optional ApprovalRequest object name to filter by."},
					"q":       map[string]any{"type": "string", "description": "Optional substring filter matched against actor, decision, stage, or comment."},
					"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 500},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request string `json:"request"`
					Q       string `json:"q"`
					Limit   int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				reqName := strings.TrimSpace(in.Request)
				if err := mayReadRequests(ctx, call, reqName); err != nil {
					return nil, err
				}
				decisions, err := approvals.SearchDecisions(ctx, db.Workspace(call.Cluster), reqName, strings.TrimSpace(in.Q), in.Limit)
				if err != nil {
					return nil, err
				}
				return map[string]any{"decisions": decisions, "total": len(decisions)}, nil
			},
		},
		{
			Name:        "get_integrations",
			Description: "Report which optional Railgrid platform add-ons (worksuite, factory, code, agents) are currently bound and reachable in this workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := mayReadRequests(ctx, call, ""); err != nil {
					return nil, err
				}
				return gatherIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_audit_doc",
			Description: "Publish a formatted Markdown approval audit trail document directly into Worksuite. Returns available=false with previewMarkdown when Worksuite is unbound or inaccessible.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"request"},
				"properties": map[string]any{
					"request":          map[string]any{"type": "string", "description": "The ApprovalRequest object name."},
					"library":          map[string]any{"type": "string", "description": "Optional Worksuite library name (defaults to workspace library or 'default')."},
					"title":            map[string]any{"type": "string"},
					"executiveSummary": map[string]any{"type": "string"},
					"followUpNotes":    map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request          string `json:"request"`
					Library          string `json:"library"`
					Title            string `json:"title"`
					ExecutiveSummary string `json:"executiveSummary"`
					FollowUpNotes    string `json:"followUpNotes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				reqName := strings.TrimSpace(in.Request)
				if reqName == "" {
					return nil, errors.New("request is required")
				}
				if err := mayActOnRequest(ctx, call, reqName); err != nil {
					return nil, err
				}
				res, _, _, err := doPublishAuditDoc(ctx, db, call, reqName, publishAuditDocInput{
					Library:          strings.TrimSpace(in.Library),
					Title:            in.Title,
					ExecutiveSummary: in.ExecutiveSummary,
					FollowUpNotes:    in.FollowUpNotes,
				})
				if err != nil {
					return nil, err
				}
				return res, nil
			},
		},
		{
			Name:        "create_followup_workitem",
			Description: "Create a Draft-only Factory WorkItem to track provisioning, onboarding, or remediation follow-up for an ApprovalRequest. Never creates Active WorkItems.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"request"},
				"properties": map[string]any{
					"request":            map[string]any{"type": "string", "description": "The ApprovalRequest object name."},
					"pipelineRef":        map[string]any{"type": "string", "description": "Optional Factory Pipeline name."},
					"title":              map[string]any{"type": "string"},
					"notes":              map[string]any{"type": "string"},
					"acceptanceCriteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request            string   `json:"request"`
					PipelineRef        string   `json:"pipelineRef"`
					Title              string   `json:"title"`
					Notes              string   `json:"notes"`
					AcceptanceCriteria []string `json:"acceptanceCriteria"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				reqName := strings.TrimSpace(in.Request)
				if reqName == "" {
					return nil, errors.New("request is required")
				}
				if err := mayActOnRequest(ctx, call, reqName); err != nil {
					return nil, err
				}
				res, _, _, err := doCreateFollowupWorkItem(ctx, call, reqName, createFollowupWorkItemInput{
					PipelineRef:        strings.TrimSpace(in.PipelineRef),
					Title:              in.Title,
					Notes:              in.Notes,
					AcceptanceCriteria: in.AcceptanceCriteria,
				})
				if err != nil {
					return nil, err
				}
				return res, nil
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
