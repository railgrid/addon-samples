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
	"time"

	"github.com/railgrid/addon-samples/addons/timeoff/timeoff"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// tools registers the 7 MCP tools for addon-timeoff. Every tool enforces
// checkAllowed (call.Allowed) before reading or mutating workspace state.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_leave_policies",
			Description: "List all LeavePolicies in this workspace with accrual limits, carryover caps, holidays, and live employee/pending/YTD stats.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := checkReadAll(ctx, call); err != nil {
					return nil, err
				}
				overview, err := buildOverview(ctx, db, call)
				if err != nil {
					return nil, err
				}
				return map[string]any{"policies": overview["policies"]}, nil
			},
		},
		{
			Name:        "get_employee_balance",
			Description: "Get an employee's full leave balance breakdown, governing policy, leave requests, and immutable balance ledger.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "EmployeeBalance object name."},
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
				if in.Name == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := checkAllowed(ctx, call, employeeBalancesGVR, in.Name, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, leavePoliciesGVR, "", "get"); err != nil {
					return nil, err
				}
				return buildEmployeeDetail(ctx, db, call, in.Name)
			},
		},
		{
			Name:        "request_time_off",
			Description: "Submit a leave request for an employee. Validates working dates, policy holidays, overlaps, and balance limits under advisory lock.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"employee":  map[string]any{"type": "string", "description": "EmployeeBalance object name."},
					"startDate": map[string]any{"type": "string", "description": "Start date (YYYY-MM-DD)."},
					"endDate":   map[string]any{"type": "string", "description": "End date (YYYY-MM-DD)."},
					"hours":     map[string]any{"type": "integer", "description": "Optional exact integer hours override (0 = workingDays * 8)."},
					"reason":    map[string]any{"type": "string", "description": "Optional reason or note."},
				},
				"required":             []string{"employee", "startDate", "endDate"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Employee  string `json:"employee"`
					StartDate string `json:"startDate"`
					EndDate   string `json:"endDate"`
					Hours     int32  `json:"hours"`
					Reason    string `json:"reason"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, employeeBalancesGVR, in.Employee, "update"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, leavePoliciesGVR, "", "get"); err != nil {
					return nil, err
				}
				req, summary, err := execRequestLeave(ctx, db, call, in.Employee, in.StartDate, in.EndDate, in.Hours, in.Reason)
				if err != nil {
					return nil, err
				}
				return map[string]any{"request": req, "balance": summary}, nil
			},
		},
		{
			Name:        "decide_leave_request",
			Description: "Approve or deny a pending leave request. Approving atomically writes a usage row to the immutable leave ledger.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"employee":     map[string]any{"type": "string", "description": "EmployeeBalance object name."},
					"requestId":    map[string]any{"type": "string", "description": "Leave request ID."},
					"decision":     map[string]any{"type": "string", "enum": []string{"approve", "deny"}, "description": "Decision: approve or deny."},
					"decisionNote": map[string]any{"type": "string", "description": "Optional reviewer note."},
				},
				"required":             []string{"employee", "requestId", "decision"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Employee     string `json:"employee"`
					RequestID    string `json:"requestId"`
					Decision     string `json:"decision"`
					DecisionNote string `json:"decisionNote"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, employeeBalancesGVR, in.Employee, "update"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, leavePoliciesGVR, "", "get"); err != nil {
					return nil, err
				}
				req, summary, err := execDecideLeave(ctx, db, call, in.Employee, in.RequestID, in.Decision, in.DecisionNote)
				if err != nil {
					return nil, err
				}
				return map[string]any{"request": req, "balance": summary}, nil
			},
		},
		{
			Name:        "get_team_ooo_calendar",
			Description: "Get the team OOO calendar across a date range with department coverage overlap conflict detection and policy holidays.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"from":       map[string]any{"type": "string", "description": "Window start date (YYYY-MM-DD)."},
					"to":         map[string]any{"type": "string", "description": "Window end date (YYYY-MM-DD)."},
					"department": map[string]any{"type": "string", "description": "Optional department filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					From       string `json:"from"`
					To         string `json:"to"`
					Department string `json:"department"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkReadAll(ctx, call); err != nil {
					return nil, err
				}
				return buildCalendar(ctx, db, call, in.From, in.To, in.Department)
			},
		},
		{
			Name:        "list_pending_approvals",
			Description: "List all pending leave requests awaiting manager approval in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"department": map[string]any{"type": "string", "description": "Optional department filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Department string `json:"department"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkReadAll(ctx, call); err != nil {
					return nil, err
				}
				reqs, err := timeoff.ListRequests(ctx, db.Workspace(call.Cluster), timeoff.RequestFilter{
					Department: in.Department,
					Status:     timeoff.StatusPending,
					Limit:      200,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"pending": reqs, "count": len(reqs), "asOf": timeoff.FormatDate(time.Now().UTC())}, nil
			},
		},
		{
			Name:        "adjust_leave_balance",
			Description: "Record an immutable balance adjustment, accrual, or carryover entry in an employee's leave ledger.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"employee":   map[string]any{"type": "string", "description": "EmployeeBalance object name."},
					"kind":       map[string]any{"type": "string", "enum": []string{"adjustment", "accrual", "carryover"}, "description": "Ledger entry kind."},
					"deltaHours": map[string]any{"type": "integer", "description": "Signed integer hours adjustment (non-zero)."},
					"note":       map[string]any{"type": "string", "description": "Audit explanation."},
				},
				"required":             []string{"employee", "kind", "deltaHours"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Employee   string `json:"employee"`
					Kind       string `json:"kind"`
					DeltaHours int32  `json:"deltaHours"`
					Note       string `json:"note"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, employeeBalancesGVR, in.Employee, "update"); err != nil {
					return nil, err
				}
				entry, summary, err := execAdjustBalance(ctx, db, call, in.Employee, in.Kind, in.DeltaHours, in.Note)
				if err != nil {
					return nil, err
				}
				return map[string]any{"entry": entry, "balance": summary}, nil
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
