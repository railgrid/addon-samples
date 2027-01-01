/*
Copyright 2026 The Railgrid Contrib Authors.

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

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/expenses/expenses"
)

// tools registers the expenses add-on's MCP tools.
// Every tool enforces call.Allowed before acting on behalf of the caller.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_expense_reports",
			Description: "List expense reports in this workspace, optionally filtered by workflow state or department.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":      map[string]any{"type": "string", "enum": []string{"draft", "submitted", "approved", "rejected", "reimbursed"}},
					"department": map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					State      string `json:"state"`
					Department string `json:"department"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadReports(ctx, call, ""); err != nil {
					return nil, err
				}
				reports, err := listReportsDyn(ctx, call)
				if err != nil {
					return nil, fmt.Errorf("listing expense reports failed: %w", err)
				}
				wantState := strings.ToLower(strings.TrimSpace(in.State))
				wantDept := strings.ToLower(strings.TrimSpace(in.Department))
				filtered := make([]expensesv1alpha1.ExpenseReport, 0, len(reports))
				for _, r := range reports {
					if wantState != "" && expenses.NormalizeState(r.Spec.State) != wantState {
						continue
					}
					if wantDept != "" && strings.ToLower(strings.TrimSpace(r.Spec.Department)) != wantDept {
						continue
					}
					filtered = append(filtered, r)
				}
				return map[string]any{"reports": filtered}, nil
			},
		},
		{
			Name:        "get_expense_report",
			Description: "Get one expense report with its PostgreSQL line items and immutable audit trail.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "ExpenseReport object name."},
				},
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
				if err := mayReadReports(ctx, call, name); err != nil {
					return nil, err
				}
				report, err := getReportDyn(ctx, call, name)
				if err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				items, err := expenses.ListReportItems(ctx, ws, string(report.UID))
				if err != nil {
					return nil, err
				}
				audit, err := expenses.ListAudit(ctx, ws, string(report.UID), 100)
				if err != nil {
					return nil, err
				}
				return map[string]any{"report": report, "items": items, "audit": audit}, nil
			},
		},
		{
			Name:        "create_expense_report",
			Description: "Create a new draft ExpenseReport in this workspace.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "title", "employeeEmail"},
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "DNS-label object name (lowercase, hyphens)."},
					"title":         map[string]any{"type": "string"},
					"employeeEmail": map[string]any{"type": "string"},
					"department":    map[string]any{"type": "string"},
					"policyRef":     map[string]any{"type": "string"},
					"currency":      map[string]any{"type": "string"},
					"notes":         map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name          string `json:"name"`
					Title         string `json:"title"`
					EmployeeEmail string `json:"employeeEmail"`
					Department    string `json:"department"`
					PolicyRef     string `json:"policyRef"`
					Currency      string `json:"currency"`
					Notes         string `json:"notes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayCreateReports(ctx, call); err != nil {
					return nil, err
				}
				report := &expensesv1alpha1.ExpenseReport{
					ObjectMeta: metav1.ObjectMeta{Name: strings.TrimSpace(in.Name)},
					Spec: expensesv1alpha1.ExpenseReportSpec{
						Title:         strings.TrimSpace(in.Title),
						EmployeeEmail: strings.TrimSpace(in.EmployeeEmail),
						Department:    strings.TrimSpace(in.Department),
						PolicyRef:     strings.TrimSpace(in.PolicyRef),
						State:         expensesv1alpha1.StateDraft,
						Currency:      expenses.NormalizeCurrency(in.Currency),
						Notes:         strings.TrimSpace(in.Notes),
					},
				}
				created, err := createReportDyn(ctx, call, report)
				if err != nil {
					return nil, err
				}
				_, _ = expenses.AppendAudit(ctx, db.Workspace(call.Cluster), string(created.UID), created.Name, callerName(call), "created", "Created draft report: "+created.Spec.Title, 0)
				return map[string]any{"report": created}, nil
			},
		},
		{
			Name:        "add_expense_item",
			Description: "Add a line item (amount in integer cents) to an ExpenseReport and evaluate it against the report's policy.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"report", "merchant", "category", "amountCents"},
				"properties": map[string]any{
					"report":       map[string]any{"type": "string", "description": "ExpenseReport object name."},
					"merchant":     map[string]any{"type": "string"},
					"category":     map[string]any{"type": "string"},
					"amountCents":  map[string]any{"type": "integer", "minimum": 1},
					"currency":     map[string]any{"type": "string"},
					"incurredOn":   map[string]any{"type": "string", "description": "YYYY-MM-DD"},
					"receiptRef":   map[string]any{"type": "string"},
					"memo":         map[string]any{"type": "string"},
					"reimbursable": map[string]any{"type": "boolean"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Report       string `json:"report"`
					Merchant     string `json:"merchant"`
					Category     string `json:"category"`
					AmountCents  int64  `json:"amountCents"`
					Currency     string `json:"currency"`
					IncurredOn   string `json:"incurredOn"`
					ReceiptRef   string `json:"receiptRef"`
					Memo         string `json:"memo"`
					Reimbursable *bool  `json:"reimbursable"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				reportName := strings.TrimSpace(in.Report)
				if reportName == "" {
					return nil, fmt.Errorf("report is required")
				}
				if err := allowVerb(ctx, call, reportName, "add-item"); err != nil {
					return nil, err
				}
				reimb := true
				if in.Reimbursable != nil {
					reimb = *in.Reimbursable
				}
				item, totals, err := addReportItem(ctx, db, call, reportName, callerName(call), addItemInput{
					Merchant:    in.Merchant,
					Category:    in.Category,
					AmountCents: in.AmountCents,
					Currency:    in.Currency,
					IncurredOn:  in.IncurredOn,
					ReceiptRef:  in.ReceiptRef,
					Memo:        in.Memo,
				}, reimb)
				if err != nil {
					return nil, err
				}
				return map[string]any{"item": item, "totals": totals}, nil
			},
		},
		{
			Name:        "submit_expense_report",
			Description: "Submit an ExpenseReport for approval. Auto-approves automatically when total is within the policy autoApproveUnderCents threshold and violations are zero.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"report"},
				"properties": map[string]any{
					"report": map[string]any{"type": "string", "description": "ExpenseReport object name."},
					"note":   map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Report string `json:"report"`
					Note   string `json:"note"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				reportName := strings.TrimSpace(in.Report)
				if reportName == "" {
					return nil, fmt.Errorf("report is required")
				}
				if err := allowVerb(ctx, call, reportName, "submit"); err != nil {
					return nil, err
				}
				report, autoApproved, err := submitReport(ctx, db, call, reportName, callerName(call), in.Note)
				if err != nil {
					return nil, err
				}
				return map[string]any{"report": report, "autoApproved": autoApproved}, nil
			},
		},
		{
			Name:        "review_expense_report",
			Description: "Approve, reject, or reimburse an ExpenseReport.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"report", "action"},
				"properties": map[string]any{
					"report": map[string]any{"type": "string", "description": "ExpenseReport object name."},
					"action": map[string]any{"type": "string", "enum": []string{"approve", "reject", "reimburse"}},
					"note":   map[string]any{"type": "string"},
					"reason": map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Report string `json:"report"`
					Action string `json:"action"`
					Note   string `json:"note"`
					Reason string `json:"reason"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				reportName := strings.TrimSpace(in.Report)
				if reportName == "" {
					return nil, fmt.Errorf("report is required")
				}
				action := strings.ToLower(strings.TrimSpace(in.Action))
				switch action {
				case "approve":
					if err := allowVerb(ctx, call, reportName, "approve"); err != nil {
						return nil, err
					}
					r, err := approveReport(ctx, db, call, reportName, callerName(call), in.Note)
					if err != nil {
						return nil, err
					}
					return map[string]any{"report": r}, nil
				case "reject":
					if err := allowVerb(ctx, call, reportName, "reject"); err != nil {
						return nil, err
					}
					reason := strings.TrimSpace(in.Reason)
					if reason == "" {
						reason = strings.TrimSpace(in.Note)
					}
					r, err := rejectReport(ctx, db, call, reportName, callerName(call), reason)
					if err != nil {
						return nil, err
					}
					return map[string]any{"report": r}, nil
				case "reimburse":
					if err := allowVerb(ctx, call, reportName, "reimburse"); err != nil {
						return nil, err
					}
					r, err := reimburseReport(ctx, db, call, reportName, callerName(call), in.Note)
					if err != nil {
						return nil, err
					}
					return map[string]any{"report": r}, nil
				default:
					return nil, fmt.Errorf("invalid action %q: must be approve, reject, or reimburse", action)
				}
			},
		},
		{
			Name:        "get_spend_summary",
			Description: "Get workspace-wide spend summary broken down by department and category, with recent audit trail entries.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reportUID": map[string]any{"type": "string", "description": "Optional report UID to scope the audit trail."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					ReportUID string `json:"reportUID"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadReports(ctx, call, ""); err != nil {
					return nil, err
				}
				reports, err := listReportsDyn(ctx, call)
				if err != nil {
					return nil, err
				}
				sum, err := expenses.BuildSummary(ctx, db.Workspace(call.Cluster), reports, strings.TrimSpace(in.ReportUID))
				if err != nil {
					return nil, err
				}
				return sum, nil
			},
		},
		{
			Name:        "get_compliance_report",
			Description: "Get spend-by-category shares, policy compliance rate, violation breakdown, and monthly budget utilization.",
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadReports(ctx, call, ""); err != nil {
					return nil, err
				}
				if err := mayReadPolicies(ctx, call, ""); err != nil {
					return nil, err
				}
				reports, err := listReportsDyn(ctx, call)
				if err != nil {
					return nil, err
				}
				policies, err := listPoliciesDyn(ctx, call)
				if err != nil {
					return nil, err
				}
				return expenses.BuildOverview(ctx, db.Workspace(call.Cluster), reports, policies)
			},
		},
		{
			Name:        "get_integrations",
			Description: "Check availability of optional platform integrations (Worksuite and Agents) in this workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadReports(ctx, call, ""); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_audit_packet",
			Description: "Generate a Markdown audit packet for an ExpenseReport and publish it to Worksuite Documents. Returns previewMarkdown when Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"report"},
				"properties": map[string]any{
					"report":       map[string]any{"type": "string", "description": "ExpenseReport object name."},
					"title":        map[string]any{"type": "string", "description": "Optional Document title override."},
					"documentName": map[string]any{"type": "string", "description": "Optional DNS-label Document resource name."},
					"parentName":   map[string]any{"type": "string", "description": "Optional parent Worksuite Document name."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Report       string `json:"report"`
					Title        string `json:"title"`
					DocumentName string `json:"documentName"`
					ParentName   string `json:"parentName"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				reportName := strings.TrimSpace(in.Report)
				if reportName == "" {
					return nil, fmt.Errorf("report is required")
				}
				if err := allowVerb(ctx, call, reportName, "publish-audit-packet"); err != nil {
					return nil, err
				}
				if err := mayReadReports(ctx, call, reportName); err != nil {
					return nil, err
				}
				return publishAuditPacket(ctx, db, call, reportName, callerName(call), AuditPacketInput{
					Title:        in.Title,
					DocumentName: in.DocumentName,
					ParentName:   in.ParentName,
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
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
