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
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"

	timeoffv1alpha1 "github.com/railgrid/addon-samples/addons/timeoff/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/timeoff/timeoff"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

const maxCalendarWindowDays = 92

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: employeeBalancesGVR.Resource,
			Name:     "request-leave",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, employeeBalancesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, leavePoliciesGVR, "", "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					StartDate string `json:"startDate"`
					EndDate   string `json:"endDate"`
					Hours     int32  `json:"hours"`
					Reason    string `json:"reason"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				req, summary, err := execRequestLeave(r.Context(), db, call, call.Name, in.StartDate, in.EndDate, in.Hours, in.Reason)
				if err != nil {
					respondError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"request": req, "balance": summary})
			},
		},
		{
			Resource: employeeBalancesGVR.Resource,
			Name:     "decide-leave",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, employeeBalancesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, leavePoliciesGVR, "", "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					RequestID    string `json:"requestId"`
					Decision     string `json:"decision"`
					DecisionNote string `json:"decisionNote"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				req, summary, err := execDecideLeave(r.Context(), db, call, call.Name, in.RequestID, in.Decision, in.DecisionNote)
				if err != nil {
					respondError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"request": req, "balance": summary})
			},
		},
		{
			Resource: employeeBalancesGVR.Resource,
			Name:     "cancel-leave",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, employeeBalancesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					RequestID string `json:"requestId"`
					Note      string `json:"note"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				req, summary, err := execCancelLeave(r.Context(), db, call, call.Name, in.RequestID, in.Note)
				if err != nil {
					respondError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"request": req, "balance": summary})
			},
		},
		{
			Resource: employeeBalancesGVR.Resource,
			Name:     "adjust-balance",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, employeeBalancesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Kind       string `json:"kind"`
					DeltaHours int32  `json:"deltaHours"`
					Note       string `json:"note"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				entry, summary, err := execAdjustBalance(r.Context(), db, call, call.Name, in.Kind, in.DeltaHours, in.Note)
				if err != nil {
					respondError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"entry": entry, "balance": summary})
			},
		},
	}
}

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkReadAll(r.Context(), call); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildOverview(r.Context(), db, call)
				if err != nil {
					respondError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "employee-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if call.Name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "employee name is required: GET .../employee-detail/<name>")
					return
				}
				if err := checkAllowed(r.Context(), call, employeeBalancesGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, leavePoliciesGVR, "", "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildEmployeeDetail(r.Context(), db, call, call.Name)
				if err != nil {
					respondError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "calendar",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkReadAll(r.Context(), call); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				out, err := buildCalendar(r.Context(), db, call, q.Get("from"), q.Get("to"), q.Get("department"))
				if err != nil {
					respondError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "export",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkReadAll(r.Context(), call); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
				switch kind {
				case "", "all", "balances", "requests":
				default:
					addon.Fail(w, http.StatusBadRequest, "BadInput", "kind must be all, balances, or requests")
					return
				}
				data, err := buildExportCSV(r.Context(), db, call, kind)
				if err != nil {
					respondError(w, r, err)
					return
				}
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition", `attachment; filename="timeoff-export.csv"`)
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
			},
		},
	}
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only: %s is not served", call.Resource, r.Method))
	return false
}

func checkAllowed(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check for %s %s failed: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, gvr.Resource)
	}
	return nil
}

func checkReadAll(ctx context.Context, call addon.Call) error {
	if err := checkAllowed(ctx, call, employeeBalancesGVR, "", "list"); err != nil {
		return err
	}
	return checkAllowed(ctx, call, leavePoliciesGVR, "", "list")
}

func callerIdentity(call addon.Call) string {
	if call.Caller != nil && call.Caller.GetName() != "" {
		return call.Caller.GetName()
	}
	return "unknown"
}

func respondError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, timeoff.ErrInvalidInput),
		errors.Is(err, timeoff.ErrInvalidDates),
		errors.Is(err, timeoff.ErrMinNotice):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	case errors.Is(err, timeoff.ErrOverlap):
		addon.Fail(w, http.StatusConflict, "OverlapConflict", err.Error())
	case errors.Is(err, timeoff.ErrInsufficientBalance):
		addon.Fail(w, http.StatusConflict, "InsufficientBalance", err.Error())
	case errors.Is(err, timeoff.ErrInvalidTransition):
		addon.Fail(w, http.StatusConflict, "InvalidTransition", err.Error())
	case errors.Is(err, timeoff.ErrPolicyInactive):
		addon.Fail(w, http.StatusConflict, "PolicyInactive", err.Error())
	case errors.Is(err, timeoff.ErrNotFound), apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	default:
		klog.FromContext(r.Context()).Error(err, "timeoff backend call failed")
		w.Header().Set("Retry-After", "5")
		addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
	}
}

// --- Shared business operations (reused by verbs, endpoints, and MCP tools) ---

func getEmployee(ctx context.Context, call addon.Call, name string) (*timeoffv1alpha1.EmployeeBalance, error) {
	u, err := call.Workspace.Resource(employeeBalancesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("%w: employee balance %q", timeoff.ErrNotFound, name)
		}
		return nil, err
	}
	var emp timeoffv1alpha1.EmployeeBalance
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &emp); err != nil {
		return nil, err
	}
	return &emp, nil
}

func getPolicy(ctx context.Context, call addon.Call, name string) (*timeoffv1alpha1.LeavePolicy, error) {
	u, err := call.Workspace.Resource(leavePoliciesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("%w: leave policy %q", timeoff.ErrNotFound, name)
		}
		return nil, err
	}
	var policy timeoffv1alpha1.LeavePolicy
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &policy); err != nil {
		return nil, err
	}
	return &policy, nil
}

func listEmployees(ctx context.Context, call addon.Call) ([]timeoffv1alpha1.EmployeeBalance, error) {
	ul, err := call.Workspace.Resource(employeeBalancesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]timeoffv1alpha1.EmployeeBalance, 0, len(ul.Items))
	for _, item := range ul.Items {
		var emp timeoffv1alpha1.EmployeeBalance
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &emp); err != nil {
			return nil, err
		}
		out = append(out, emp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Spec.EmployeeName < out[j].Spec.EmployeeName
	})
	return out, nil
}

func listPolicies(ctx context.Context, call addon.Call) ([]timeoffv1alpha1.LeavePolicy, error) {
	ul, err := call.Workspace.Resource(leavePoliciesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]timeoffv1alpha1.LeavePolicy, 0, len(ul.Items))
	for _, item := range ul.Items {
		var p timeoffv1alpha1.LeavePolicy
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Spec.DisplayName < out[j].Spec.DisplayName
	})
	return out, nil
}

func toEmployeeParams(emp *timeoffv1alpha1.EmployeeBalance) timeoff.EmployeeParams {
	return timeoff.EmployeeParams{
		ObjectName:    emp.Name,
		UID:           string(emp.UID),
		EmployeeName:  emp.Spec.EmployeeName,
		EmployeeEmail: emp.Spec.EmployeeEmail,
		Department:    emp.Spec.Department,
		StartingHours: emp.Spec.StartingHours,
		AccruedHours:  emp.Spec.AccruedHours,
	}
}

func toPolicyParams(p *timeoffv1alpha1.LeavePolicy) timeoff.PolicyParams {
	return timeoff.PolicyParams{
		Name:             p.Name,
		LeaveType:        p.Spec.LeaveType,
		MaxNegativeHours: p.Spec.MaxNegativeHours,
		RequiresApproval: p.Spec.RequiresApproval,
		MinNoticeDays:    p.Spec.MinNoticeDays,
		Holidays:         p.Spec.Holidays,
		Active:           p.Spec.Active,
	}
}

func syncEmployeeStatusBestEffort(ctx context.Context, call addon.Call, emp *timeoffv1alpha1.EmployeeBalance, summary timeoff.BalanceSummary) {
	u, err := call.Workspace.Resource(employeeBalancesGVR).Get(ctx, emp.Name, metav1.GetOptions{})
	if err != nil {
		return
	}
	status := map[string]any{
		"usedHours":            int64(summary.UsedHours),
		"pendingHours":         int64(summary.PendingHours),
		"adjustedHours":        int64(summary.AdjustedHours),
		"availableHours":       int64(summary.AvailableHours),
		"pendingRequestCount":  int64(summary.PendingRequestCount),
		"upcomingRequestCount": int64(summary.UpcomingRequestCount),
		"observedGeneration":   u.GetGeneration(),
	}
	existing, _, _ := unstructured.NestedMap(u.Object, "status")
	if conds, ok := existing["conditions"]; ok {
		status["conditions"] = conds
	}
	_ = unstructured.SetNestedMap(u.Object, status, "status")
	if _, err := call.Workspace.Resource(employeeBalancesGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{}); err != nil {
		klog.FromContext(ctx).V(2).Info("best-effort employee status sync skipped", "employee", emp.Name, "err", err)
	}
}

func syncPolicyStatusBestEffort(ctx context.Context, db *database.DB, call addon.Call, policyName string) {
	u, err := call.Workspace.Resource(leavePoliciesGVR).Get(ctx, policyName, metav1.GetOptions{})
	if err != nil {
		return
	}
	emps, err := listEmployees(ctx, call)
	if err != nil {
		return
	}
	var empCount int64
	for _, e := range emps {
		if e.Spec.PolicyRef == policyName {
			empCount++
		}
	}
	totals, err := timeoff.GetPolicyTotals(ctx, db.Workspace(call.Cluster), policyName, time.Now().UTC().Year())
	if err != nil {
		return
	}
	status := map[string]any{
		"employeeCount":      empCount,
		"pendingCount":       int64(totals.PendingCount),
		"approvedHoursYTD":   int64(totals.ApprovedHoursYTD),
		"observedGeneration": u.GetGeneration(),
	}
	existing, _, _ := unstructured.NestedMap(u.Object, "status")
	if conds, ok := existing["conditions"]; ok {
		status["conditions"] = conds
	}
	_ = unstructured.SetNestedMap(u.Object, status, "status")
	if _, err := call.Workspace.Resource(leavePoliciesGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{}); err != nil {
		klog.FromContext(ctx).V(2).Info("best-effort policy status sync skipped", "policy", policyName, "err", err)
	}
}

func execRequestLeave(ctx context.Context, db *database.DB, call addon.Call, empName, startDate, endDate string, hours int32, reason string) (timeoff.LeaveRequest, timeoff.BalanceSummary, error) {
	emp, err := getEmployee(ctx, call, empName)
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	policy, err := getPolicy(ctx, call, emp.Spec.PolicyRef)
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	req, summary, err := timeoff.RequestLeave(ctx, db.Workspace(call.Cluster), timeoff.RequestLeaveInput{
		Employee:         toEmployeeParams(emp),
		Policy:           toPolicyParams(policy),
		StartDate:        startDate,
		EndDate:          endDate,
		Hours:            hours,
		Reason:           reason,
		RequestedBy:      callerIdentity(call),
		Now:              time.Now().UTC(),
		EnforceMinNotice: true,
	})
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	syncEmployeeStatusBestEffort(ctx, call, emp, summary)
	syncPolicyStatusBestEffort(ctx, db, call, policy.Name)
	return req, summary, nil
}

func execDecideLeave(ctx context.Context, db *database.DB, call addon.Call, empName, requestID, decision, note string) (timeoff.LeaveRequest, timeoff.BalanceSummary, error) {
	emp, err := getEmployee(ctx, call, empName)
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	policy, err := getPolicy(ctx, call, emp.Spec.PolicyRef)
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	req, summary, err := timeoff.DecideLeave(ctx, db.Workspace(call.Cluster), timeoff.DecideLeaveInput{
		RequestID:    requestID,
		Employee:     toEmployeeParams(emp),
		Policy:       toPolicyParams(policy),
		Decision:     decision,
		DecisionNote: note,
		DecidedBy:    callerIdentity(call),
		Now:          time.Now().UTC(),
	})
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	syncEmployeeStatusBestEffort(ctx, call, emp, summary)
	syncPolicyStatusBestEffort(ctx, db, call, policy.Name)
	return req, summary, nil
}

func execCancelLeave(ctx context.Context, db *database.DB, call addon.Call, empName, requestID, note string) (timeoff.LeaveRequest, timeoff.BalanceSummary, error) {
	emp, err := getEmployee(ctx, call, empName)
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	req, summary, err := timeoff.CancelLeave(ctx, db.Workspace(call.Cluster), timeoff.CancelLeaveInput{
		RequestID:   requestID,
		Employee:    toEmployeeParams(emp),
		Note:        note,
		CancelledBy: callerIdentity(call),
		Now:         time.Now().UTC(),
	})
	if err != nil {
		return timeoff.LeaveRequest{}, timeoff.BalanceSummary{}, err
	}
	syncEmployeeStatusBestEffort(ctx, call, emp, summary)
	syncPolicyStatusBestEffort(ctx, db, call, emp.Spec.PolicyRef)
	return req, summary, nil
}

func execAdjustBalance(ctx context.Context, db *database.DB, call addon.Call, empName, kind string, deltaHours int32, note string) (timeoff.LedgerEntry, timeoff.BalanceSummary, error) {
	emp, err := getEmployee(ctx, call, empName)
	if err != nil {
		return timeoff.LedgerEntry{}, timeoff.BalanceSummary{}, err
	}
	entry, summary, err := timeoff.AdjustBalance(ctx, db.Workspace(call.Cluster), timeoff.AdjustBalanceInput{
		Employee:   toEmployeeParams(emp),
		Kind:       kind,
		DeltaHours: deltaHours,
		Note:       note,
		RecordedBy: callerIdentity(call),
		Now:        time.Now().UTC(),
	})
	if err != nil {
		return timeoff.LedgerEntry{}, timeoff.BalanceSummary{}, err
	}
	syncEmployeeStatusBestEffort(ctx, call, emp, summary)
	return entry, summary, nil
}

type policySummaryView struct {
	Name               string   `json:"name"`
	DisplayName        string   `json:"displayName"`
	Slug               string   `json:"slug"`
	LeaveType          string   `json:"leaveType"`
	AnnualAccrualHours int32    `json:"annualAccrualHours"`
	CarryoverCapHours  int32    `json:"carryoverCapHours"`
	MaxNegativeHours   int32    `json:"maxNegativeHours"`
	RequiresApproval   bool     `json:"requiresApproval"`
	MinNoticeDays      int32    `json:"minNoticeDays"`
	Holidays           []string `json:"holidays"`
	Active             bool     `json:"active"`
	Notes              string   `json:"notes"`
	EmployeeCount      int32    `json:"employeeCount"`
	PendingCount       int32    `json:"pendingCount"`
	ApprovedHoursYTD   int32    `json:"approvedHoursYTD"`
}

type employeeSummaryView struct {
	Name          string                 `json:"name"`
	UID           string                 `json:"uid"`
	EmployeeName  string                 `json:"employeeName"`
	EmployeeEmail string                 `json:"employeeEmail"`
	Department    string                 `json:"department"`
	ManagerEmail  string                 `json:"managerEmail"`
	PolicyRef     string                 `json:"policyRef"`
	LeaveType     string                 `json:"leaveType"`
	Notes         string                 `json:"notes"`
	Balance       timeoff.BalanceSummary `json:"balance"`
}

type pendingQueueItem struct {
	timeoff.LeaveRequest
	ObjectName string `json:"objectName"`
}

func buildOverview(ctx context.Context, db *database.DB, call addon.Call) (map[string]any, error) {
	now := time.Now().UTC()
	today := timeoff.FormatDate(now)
	upcomingEnd := timeoff.FormatDate(now.AddDate(0, 0, 60))
	ws := db.Workspace(call.Cluster)

	policies, err := listPolicies(ctx, call)
	if err != nil {
		return nil, err
	}
	employees, err := listEmployees(ctx, call)
	if err != nil {
		return nil, err
	}
	empTotals, err := timeoff.AllEmployeeTotals(ctx, ws, now)
	if err != nil {
		return nil, err
	}
	policyTotals, err := timeoff.AllPolicyTotals(ctx, ws, now.Year())
	if err != nil {
		return nil, err
	}
	pendingReqs, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{Status: timeoff.StatusPending, Limit: 200})
	if err != nil {
		return nil, err
	}
	upcomingReqs, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{Status: timeoff.StatusApproved, From: today, To: upcomingEnd, Limit: 200})
	if err != nil {
		return nil, err
	}
	oooTodayReqs, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{Status: timeoff.StatusApproved, From: today, To: today, Limit: 500})
	if err != nil {
		return nil, err
	}

	policyLeaveType := map[string]string{}
	policyEmpCount := map[string]int32{}
	activePolicies := 0
	for _, p := range policies {
		policyLeaveType[p.Name] = p.Spec.LeaveType
		if p.Spec.Active {
			activePolicies++
		}
	}

	uidToObjectName := map[string]string{}
	empViews := make([]employeeSummaryView, 0, len(employees))
	var totalAvailableHours int64
	for _, e := range employees {
		uid := string(e.UID)
		uidToObjectName[uid] = e.Name
		policyEmpCount[e.Spec.PolicyRef]++
		bal := timeoff.ComputeBalance(e.Spec.StartingHours, e.Spec.AccruedHours, empTotals[uid])
		totalAvailableHours += int64(bal.AvailableHours)
		empViews = append(empViews, employeeSummaryView{
			Name:          e.Name,
			UID:           uid,
			EmployeeName:  e.Spec.EmployeeName,
			EmployeeEmail: e.Spec.EmployeeEmail,
			Department:    e.Spec.Department,
			ManagerEmail:  e.Spec.ManagerEmail,
			PolicyRef:     e.Spec.PolicyRef,
			LeaveType:     policyLeaveType[e.Spec.PolicyRef],
			Notes:         e.Spec.Notes,
			Balance:       bal,
		})
	}

	var approvedHoursYTD int64
	policyViews := make([]policySummaryView, 0, len(policies))
	for _, p := range policies {
		pt := policyTotals[p.Name]
		approvedHoursYTD += int64(pt.ApprovedHoursYTD)
		holidays := p.Spec.Holidays
		if holidays == nil {
			holidays = []string{}
		}
		policyViews = append(policyViews, policySummaryView{
			Name:               p.Name,
			DisplayName:        p.Spec.DisplayName,
			Slug:               p.Spec.Slug,
			LeaveType:          p.Spec.LeaveType,
			AnnualAccrualHours: p.Spec.AnnualAccrualHours,
			CarryoverCapHours:  p.Spec.CarryoverCapHours,
			MaxNegativeHours:   p.Spec.MaxNegativeHours,
			RequiresApproval:   p.Spec.RequiresApproval,
			MinNoticeDays:      p.Spec.MinNoticeDays,
			Holidays:           holidays,
			Active:             p.Spec.Active,
			Notes:              p.Spec.Notes,
			EmployeeCount:      policyEmpCount[p.Name],
			PendingCount:       pt.PendingCount,
			ApprovedHoursYTD:   pt.ApprovedHoursYTD,
		})
	}

	pendingQueue := make([]pendingQueueItem, 0, len(pendingReqs))
	for _, r := range pendingReqs {
		pendingQueue = append(pendingQueue, pendingQueueItem{
			LeaveRequest: r,
			ObjectName:   uidToObjectName[r.EmployeeUID],
		})
	}

	upcoming := make([]pendingQueueItem, 0, len(upcomingReqs))
	for _, r := range upcomingReqs {
		upcoming = append(upcoming, pendingQueueItem{
			LeaveRequest: r,
			ObjectName:   uidToObjectName[r.EmployeeUID],
		})
	}

	oooEmpSet := map[string]struct{}{}
	for _, r := range oooTodayReqs {
		oooEmpSet[r.EmployeeUID] = struct{}{}
	}

	return map[string]any{
		"today": today,
		"kpis": map[string]any{
			"employeesTracked":    len(employees),
			"pendingApprovals":    len(pendingReqs),
			"currentlyOOOToday":   len(oooEmpSet),
			"totalAvailableHours": totalAvailableHours,
			"approvedHoursYTD":    approvedHoursYTD,
			"activePolicies":      activePolicies,
		},
		"policies":     policyViews,
		"employees":    empViews,
		"pendingQueue": pendingQueue,
		"upcomingOOO":  upcoming,
	}, nil
}

func buildEmployeeDetail(ctx context.Context, db *database.DB, call addon.Call, name string) (map[string]any, error) {
	now := time.Now().UTC()
	ws := db.Workspace(call.Cluster)
	emp, err := getEmployee(ctx, call, name)
	if err != nil {
		return nil, err
	}
	var policy *timeoffv1alpha1.LeavePolicy
	if emp.Spec.PolicyRef != "" {
		if p, pErr := getPolicy(ctx, call, emp.Spec.PolicyRef); pErr == nil {
			policy = p
		}
	}
	totals, err := timeoff.GetEmployeeTotals(ctx, ws, string(emp.UID), now)
	if err != nil {
		return nil, err
	}
	requests, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{EmployeeUID: string(emp.UID), Limit: 200})
	if err != nil {
		return nil, err
	}
	ledger, err := timeoff.ListLedger(ctx, ws, string(emp.UID), 200)
	if err != nil {
		return nil, err
	}
	summary := timeoff.ComputeBalance(emp.Spec.StartingHours, emp.Spec.AccruedHours, totals)
	return map[string]any{
		"employee": emp,
		"policy":   policy,
		"balance":  summary,
		"requests": requests,
		"ledger":   ledger,
	}, nil
}

func buildCalendar(ctx context.Context, db *database.DB, call addon.Call, fromStr, toStr, department string) (map[string]any, error) {
	now := timeoff.TodayUTC(time.Now().UTC())
	// Default start: Monday of current week.
	offset := (int(now.Weekday()) + 6) % 7
	defaultFrom := now.AddDate(0, 0, -offset)
	defaultTo := defaultFrom.AddDate(0, 0, 27) // 4 weeks inclusive

	from := defaultFrom
	if fromStr != "" {
		parsed, err := timeoff.ParseDate(fromStr)
		if err != nil {
			return nil, err
		}
		from = parsed
	}
	to := defaultTo
	if toStr != "" {
		parsed, err := timeoff.ParseDate(toStr)
		if err != nil {
			return nil, err
		}
		to = parsed
	} else if fromStr != "" {
		to = from.AddDate(0, 0, 27)
	}
	if to.Before(from) {
		return nil, fmt.Errorf("%w: to date must be on or after from date", timeoff.ErrInvalidDates)
	}
	spanDays := int(to.Sub(from)/(24*time.Hour)) + 1
	if spanDays > maxCalendarWindowDays {
		return nil, fmt.Errorf("%w: calendar window cannot exceed %d days", timeoff.ErrInvalidDates, maxCalendarWindowDays)
	}

	ws := db.Workspace(call.Cluster)
	policies, err := listPolicies(ctx, call)
	if err != nil {
		return nil, err
	}
	employees, err := listEmployees(ctx, call)
	if err != nil {
		return nil, err
	}
	policyTotals, err := timeoff.AllPolicyTotals(ctx, ws, now.Year())
	if err != nil {
		return nil, err
	}
	reqs, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{
		Department: department,
		From:       timeoff.FormatDate(from),
		To:         timeoff.FormatDate(to),
		Limit:      500,
	})
	if err != nil {
		return nil, err
	}

	uidToObjectName := map[string]string{}
	deptSet := map[string]struct{}{}
	policyEmpCount := map[string]int32{}
	for _, e := range employees {
		uidToObjectName[string(e.UID)] = e.Name
		deptSet[e.Spec.Department] = struct{}{}
		policyEmpCount[e.Spec.PolicyRef]++
	}
	departments := make([]string, 0, len(deptSet))
	for d := range deptSet {
		departments = append(departments, d)
	}
	sort.Strings(departments)

	entries := make([]timeoff.CalendarEntry, 0, len(reqs))
	for _, r := range reqs {
		if r.Status != timeoff.StatusApproved && r.Status != timeoff.StatusPending {
			continue
		}
		entries = append(entries, timeoff.CalendarEntry{
			ID:           r.ID,
			EmployeeUID:  r.EmployeeUID,
			EmployeeName: r.EmployeeName,
			ObjectName:   uidToObjectName[r.EmployeeUID],
			Department:   r.Department,
			PolicyName:   r.PolicyName,
			LeaveType:    r.LeaveType,
			StartDate:    r.StartDate,
			EndDate:      r.EndDate,
			Hours:        r.Hours,
			Status:       r.Status,
		})
	}

	conflicts := timeoff.DetectDepartmentConflicts(entries, from, to, 2)

	holidaySet := map[string]struct{}{}
	policyViews := make([]policySummaryView, 0, len(policies))
	for _, p := range policies {
		pt := policyTotals[p.Name]
		holidays := p.Spec.Holidays
		if holidays == nil {
			holidays = []string{}
		}
		if p.Spec.Active {
			for _, h := range holidays {
				ht, hErr := timeoff.ParseDate(h)
				if hErr == nil && !ht.Before(from) && !ht.After(to) {
					holidaySet[timeoff.FormatDate(ht)] = struct{}{}
				}
			}
		}
		policyViews = append(policyViews, policySummaryView{
			Name:               p.Name,
			DisplayName:        p.Spec.DisplayName,
			Slug:               p.Spec.Slug,
			LeaveType:          p.Spec.LeaveType,
			AnnualAccrualHours: p.Spec.AnnualAccrualHours,
			CarryoverCapHours:  p.Spec.CarryoverCapHours,
			MaxNegativeHours:   p.Spec.MaxNegativeHours,
			RequiresApproval:   p.Spec.RequiresApproval,
			MinNoticeDays:      p.Spec.MinNoticeDays,
			Holidays:           holidays,
			Active:             p.Spec.Active,
			Notes:              p.Spec.Notes,
			EmployeeCount:      policyEmpCount[p.Name],
			PendingCount:       pt.PendingCount,
			ApprovedHoursYTD:   pt.ApprovedHoursYTD,
		})
	}
	holidaysInWindow := make([]string, 0, len(holidaySet))
	for h := range holidaySet {
		holidaysInWindow = append(holidaysInWindow, h)
	}
	sort.Strings(holidaysInWindow)

	return map[string]any{
		"from":                timeoff.FormatDate(from),
		"to":                  timeoff.FormatDate(to),
		"today":               timeoff.FormatDate(now),
		"department":          department,
		"departments":         departments,
		"holidays":            holidaysInWindow,
		"entries":             entries,
		"departmentConflicts": conflicts,
		"policies":            policyViews,
	}, nil
}

func buildExportCSV(ctx context.Context, db *database.DB, call addon.Call, kind string) ([]byte, error) {
	now := time.Now().UTC()
	ws := db.Workspace(call.Cluster)
	employees, err := listEmployees(ctx, call)
	if err != nil {
		return nil, err
	}
	totals, err := timeoff.AllEmployeeTotals(ctx, ws, now)
	if err != nil {
		return nil, err
	}
	empRows := make([]timeoff.ExportEmployeeRow, 0, len(employees))
	for _, e := range employees {
		bal := timeoff.ComputeBalance(e.Spec.StartingHours, e.Spec.AccruedHours, totals[string(e.UID)])
		empRows = append(empRows, timeoff.ExportEmployeeRow{
			ObjectName:     e.Name,
			EmployeeName:   e.Spec.EmployeeName,
			EmployeeEmail:  e.Spec.EmployeeEmail,
			Department:     e.Spec.Department,
			PolicyRef:      e.Spec.PolicyRef,
			StartingHours:  bal.StartingHours,
			AccruedHours:   bal.AccruedHours,
			AdjustedHours:  bal.AdjustedHours,
			UsedHours:      bal.UsedHours,
			PendingHours:   bal.PendingHours,
			AvailableHours: bal.AvailableHours,
		})
	}
	reqs, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}
	return timeoff.FormatCSV(kind, empRows, reqs)
}
