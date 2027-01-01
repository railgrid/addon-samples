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
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/expenses/expenses"
)

// verbs returns all POST-only workflow verbs on ExpenseReport objects.
// Every verb enforces call.Allowed and decodes input via addon.Input ({"input": ...}).
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: expenseReports.Resource,
			Name:     "add-item",
			Handle:   handleAddItem(db),
		},
		{
			Resource: expenseReports.Resource,
			Name:     "delete-item",
			Handle:   handleDeleteItem(db),
		},
		{
			Resource: expenseReports.Resource,
			Name:     "submit",
			Handle:   handleSubmit(db),
		},
		{
			Resource: expenseReports.Resource,
			Name:     "approve",
			Handle:   handleApprove(db),
		},
		{
			Resource: expenseReports.Resource,
			Name:     "reject",
			Handle:   handleReject(db),
		},
		{
			Resource: expenseReports.Resource,
			Name:     "reimburse",
			Handle:   handleReimburse(db),
		},
		{
			Resource: expenseReports.Resource,
			Name:     "publish-audit-packet",
			Handle:   handlePublishAuditPacket(db),
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is POST-only: %s is not served", call.Resource, r.Method))
	return false
}

func allowVerb(ctx context.Context, call addon.Call, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:       expenseReports.Group,
		Version:     expenseReports.Version,
		Resource:    expenseReports.Resource,
		Subresource: verb,
		Name:        name,
		Verb:        "create",
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s/%s: %w", name, verb, err)
	}
	if !allowed {
		return fmt.Errorf("you may not call %s on expense report %q", verb, name)
	}
	return nil
}

func callerName(call addon.Call) string {
	if call.Caller != nil && strings.TrimSpace(call.Caller.GetName()) != "" {
		return call.Caller.GetName()
	}
	return "unknown"
}

type addItemInput struct {
	Merchant     string `json:"merchant"`
	Category     string `json:"category"`
	AmountCents  int64  `json:"amountCents"`
	Currency     string `json:"currency"`
	IncurredOn   string `json:"incurredOn"`
	ReceiptRef   string `json:"receiptRef"`
	Memo         string `json:"memo"`
	Reimbursable *bool  `json:"reimbursable"`
}

func handleAddItem(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := allowVerb(r.Context(), call, call.Name, "add-item"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in addItemInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		reimbursable := true
		if in.Reimbursable != nil {
			reimbursable = *in.Reimbursable
		}
		item, totals, err := addReportItem(r.Context(), db, call, call.Name, callerName(call), in, reimbursable)
		if err != nil {
			respondDomainError(w, r, err)
			return
		}
		addon.Result(w, map[string]any{
			"item":   item,
			"totals": totals,
		})
	}
}

type deleteItemInput struct {
	ItemID string `json:"itemId"`
	ID     string `json:"id"`
}

func handleDeleteItem(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := allowVerb(r.Context(), call, call.Name, "delete-item"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in deleteItemInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		itemID := strings.TrimSpace(in.ItemID)
		if itemID == "" {
			itemID = strings.TrimSpace(in.ID)
		}
		if itemID == "" {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "itemId is required")
			return
		}
		deleted, totals, err := deleteReportItem(r.Context(), db, call, call.Name, callerName(call), itemID)
		if err != nil {
			respondDomainError(w, r, err)
			return
		}
		addon.Result(w, map[string]any{
			"deleted": deleted,
			"totals":  totals,
		})
	}
}

type noteInput struct {
	Note   string `json:"note"`
	Reason string `json:"reason"`
}

func handleSubmit(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := allowVerb(r.Context(), call, call.Name, "submit"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in noteInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		report, autoApproved, err := submitReport(r.Context(), db, call, call.Name, callerName(call), in.Note)
		if err != nil {
			respondDomainError(w, r, err)
			return
		}
		addon.Result(w, map[string]any{
			"report":       report,
			"autoApproved": autoApproved,
		})
	}
}

func handleApprove(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := allowVerb(r.Context(), call, call.Name, "approve"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in noteInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		report, err := approveReport(r.Context(), db, call, call.Name, callerName(call), in.Note)
		if err != nil {
			respondDomainError(w, r, err)
			return
		}
		addon.Result(w, map[string]any{"report": report})
	}
}

func handleReject(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := allowVerb(r.Context(), call, call.Name, "reject"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in noteInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			reason = strings.TrimSpace(in.Note)
		}
		report, err := rejectReport(r.Context(), db, call, call.Name, callerName(call), reason)
		if err != nil {
			respondDomainError(w, r, err)
			return
		}
		addon.Result(w, map[string]any{"report": report})
	}
}

func handleReimburse(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := allowVerb(r.Context(), call, call.Name, "reimburse"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in noteInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		report, err := reimburseReport(r.Context(), db, call, call.Name, callerName(call), in.Note)
		if err != nil {
			respondDomainError(w, r, err)
			return
		}
		addon.Result(w, map[string]any{"report": report})
	}
}

// --- Shared domain mutation helpers used by both verbs and MCP tools ---

type badRequestError struct{ msg string }

func (e badRequestError) Error() string { return e.msg }

type conflictError struct{ msg string }

func (e conflictError) Error() string { return e.msg }

func respondDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var br badRequestError
	var cf conflictError
	var vcErr *verbcall.Error
	switch {
	case errors.As(err, &br):
		addon.Fail(w, http.StatusBadRequest, "BadInput", br.Error())
	case errors.As(err, &cf):
		addon.Fail(w, http.StatusConflict, "Conflict", cf.Error())
	case errors.As(err, &vcErr):
		status := vcErr.Status
		code := vcErr.Code
		if code == "" {
			code = "UpstreamError"
		}
		switch status {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict,
			http.StatusUnprocessableEntity:
			addon.Fail(w, status, code, vcErr.Error())
		default:
			addon.Fail(w, http.StatusBadGateway, code, vcErr.Error())
		}
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsConflict(err), apierrors.IsAlreadyExists(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case errors.Is(err, expenses.ErrNotFound), apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	default:
		databaseFailed(w, r, err)
	}
}

func addReportItem(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor string,
	in addItemInput,
	reimbursable bool,
) (expenses.Item, expenses.ReportTotals, error) {
	report, err := getReportDyn(ctx, call, reportName)
	if err != nil {
		return expenses.Item{}, expenses.ReportTotals{}, err
	}
	state := expenses.NormalizeState(report.Spec.State)
	if state != expensesv1alpha1.StateDraft && state != expensesv1alpha1.StateRejected {
		return expenses.Item{}, expenses.ReportTotals{}, conflictError{msg: fmt.Sprintf("cannot add items to %s report", state)}
	}

	var policy *expensesv1alpha1.ExpensePolicy
	if report.Spec.PolicyRef != "" {
		policy, _ = getPolicyDyn(ctx, call, report.Spec.PolicyRef)
	}
	ws := db.Workspace(call.Cluster)
	cur := in.Currency
	if strings.TrimSpace(cur) == "" {
		cur = report.Spec.Currency
	}
	item, err := expenses.AddItem(ctx, ws, expenses.NewItem{
		ReportUID:    string(report.UID),
		ReportName:   report.Name,
		Merchant:     in.Merchant,
		Category:     in.Category,
		AmountCents:  in.AmountCents,
		Currency:     cur,
		IncurredOn:   in.IncurredOn,
		ReceiptRef:   in.ReceiptRef,
		Memo:         in.Memo,
		Reimbursable: reimbursable,
	}, policy)
	if err != nil {
		if errors.Is(err, expenses.ErrInvalidInput) {
			return expenses.Item{}, expenses.ReportTotals{}, badRequestError{msg: err.Error()}
		}
		return expenses.Item{}, expenses.ReportTotals{}, err
	}

	detail := fmt.Sprintf("Added %s (%s) — %s %s", item.Merchant, item.Category, item.Currency, expenses.FormatCents(item.AmountCents))
	if item.PolicyViolation != "" {
		detail += " [policy violation: " + item.PolicyViolation + "]"
	}
	if _, err := expenses.AppendAudit(ctx, ws, string(report.UID), report.Name, actor, "item_added", detail, item.AmountCents); err != nil {
		return expenses.Item{}, expenses.ReportTotals{}, err
	}

	totals, err := syncReportStatus(ctx, ws, call, report)
	if err != nil {
		return expenses.Item{}, expenses.ReportTotals{}, err
	}
	return item, totals, nil
}

func deleteReportItem(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor, itemID string,
) (expenses.Item, expenses.ReportTotals, error) {
	report, err := getReportDyn(ctx, call, reportName)
	if err != nil {
		return expenses.Item{}, expenses.ReportTotals{}, err
	}
	state := expenses.NormalizeState(report.Spec.State)
	if state != expensesv1alpha1.StateDraft && state != expensesv1alpha1.StateRejected {
		return expenses.Item{}, expenses.ReportTotals{}, conflictError{msg: fmt.Sprintf("cannot remove items from %s report", state)}
	}
	ws := db.Workspace(call.Cluster)
	deleted, err := expenses.DeleteItem(ctx, ws, string(report.UID), itemID)
	if err != nil {
		return expenses.Item{}, expenses.ReportTotals{}, err
	}
	detail := fmt.Sprintf("Removed %s (%s) — %s %s", deleted.Merchant, deleted.Category, deleted.Currency, expenses.FormatCents(deleted.AmountCents))
	if _, err := expenses.AppendAudit(ctx, ws, string(report.UID), report.Name, actor, "item_deleted", detail, deleted.AmountCents); err != nil {
		return expenses.Item{}, expenses.ReportTotals{}, err
	}
	totals, err := syncReportStatus(ctx, ws, call, report)
	if err != nil {
		return expenses.Item{}, expenses.ReportTotals{}, err
	}
	return deleted, totals, nil
}

func submitReport(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor, note string,
) (*expensesv1alpha1.ExpenseReport, bool, error) {
	report, err := getReportDyn(ctx, call, reportName)
	if err != nil {
		return nil, false, err
	}
	from := expenses.NormalizeState(report.Spec.State)
	if !expenses.ValidTransition(from, expensesv1alpha1.StateSubmitted) {
		return nil, false, conflictError{msg: fmt.Sprintf("cannot submit report in state %q", from)}
	}
	ws := db.Workspace(call.Cluster)
	var policy *expensesv1alpha1.ExpensePolicy
	if report.Spec.PolicyRef != "" {
		policy, _ = getPolicyDyn(ctx, call, report.Spec.PolicyRef)
		if err := expenses.ReevaluateReportItems(ctx, ws, string(report.UID), policy); err != nil {
			return nil, false, err
		}
	}
	totals, err := expenses.ComputeReportTotals(ctx, ws, string(report.UID))
	if err != nil {
		return nil, false, err
	}
	if totals.ItemCount == 0 {
		return nil, false, badRequestError{msg: "cannot submit an expense report with zero line items"}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	report.Spec.State = expensesv1alpha1.StateSubmitted
	report.Spec.SubmittedAt = now
	report.Spec.RejectionReason = ""

	autoApproved := false
	if expenses.CanAutoApprove(policy, totals.TotalCents, totals.PolicyViolationCount) {
		report.Spec.State = expensesv1alpha1.StateApproved
		report.Spec.ApprovedBy = "policy:auto-approve"
		report.Spec.ApprovedAt = now
		autoApproved = true
	}

	updated, err := updateReportDyn(ctx, call, report)
	if err != nil {
		return nil, false, err
	}
	detail := "Submitted for approval"
	if strings.TrimSpace(note) != "" {
		detail += ": " + strings.TrimSpace(note)
	}
	if _, err := expenses.AppendAudit(ctx, ws, string(updated.UID), updated.Name, actor, "submitted", detail, totals.TotalCents); err != nil {
		return nil, false, err
	}
	if autoApproved {
		autoDetail := fmt.Sprintf("Auto-approved under policy %s limit (%s %s)",
			policy.Name,
			expenses.NormalizeCurrency(policy.Spec.Currency),
			expenses.FormatCents(policy.Spec.AutoApproveUnderCents),
		)
		if _, err := expenses.AppendAudit(ctx, ws, string(updated.UID), updated.Name, "policy:auto-approve", "auto_approved", autoDetail, totals.TotalCents); err != nil {
			return nil, false, err
		}
	}
	_, _ = syncReportStatus(ctx, ws, call, updated)
	_ = syncPolicyStatus(ctx, call, updated.Spec.PolicyRef)
	return updated, autoApproved, nil
}

func approveReport(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor, note string,
) (*expensesv1alpha1.ExpenseReport, error) {
	report, err := getReportDyn(ctx, call, reportName)
	if err != nil {
		return nil, err
	}
	from := expenses.NormalizeState(report.Spec.State)
	if !expenses.ValidTransition(from, expensesv1alpha1.StateApproved) {
		return nil, conflictError{msg: fmt.Sprintf("cannot approve report in state %q", from)}
	}
	ws := db.Workspace(call.Cluster)
	totals, err := expenses.ComputeReportTotals(ctx, ws, string(report.UID))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	report.Spec.State = expensesv1alpha1.StateApproved
	report.Spec.ApprovedBy = actor
	report.Spec.ApprovedAt = now
	report.Spec.RejectionReason = ""
	updated, err := updateReportDyn(ctx, call, report)
	if err != nil {
		return nil, err
	}
	detail := "Approved report"
	if strings.TrimSpace(note) != "" {
		detail += ": " + strings.TrimSpace(note)
	}
	if _, err := expenses.AppendAudit(ctx, ws, string(updated.UID), updated.Name, actor, "approved", detail, totals.TotalCents); err != nil {
		return nil, err
	}
	_, _ = syncReportStatus(ctx, ws, call, updated)
	_ = syncPolicyStatus(ctx, call, updated.Spec.PolicyRef)
	return updated, nil
}

func rejectReport(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor, reason string,
) (*expensesv1alpha1.ExpenseReport, error) {
	report, err := getReportDyn(ctx, call, reportName)
	if err != nil {
		return nil, err
	}
	from := expenses.NormalizeState(report.Spec.State)
	if !expenses.ValidTransition(from, expensesv1alpha1.StateRejected) {
		return nil, conflictError{msg: fmt.Sprintf("cannot reject report in state %q", from)}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, badRequestError{msg: "rejection reason is required"}
	}
	ws := db.Workspace(call.Cluster)
	totals, err := expenses.ComputeReportTotals(ctx, ws, string(report.UID))
	if err != nil {
		return nil, err
	}
	report.Spec.State = expensesv1alpha1.StateRejected
	report.Spec.RejectionReason = reason
	updated, err := updateReportDyn(ctx, call, report)
	if err != nil {
		return nil, err
	}
	if _, err := expenses.AppendAudit(ctx, ws, string(updated.UID), updated.Name, actor, "rejected", reason, totals.TotalCents); err != nil {
		return nil, err
	}
	_, _ = syncReportStatus(ctx, ws, call, updated)
	_ = syncPolicyStatus(ctx, call, updated.Spec.PolicyRef)
	return updated, nil
}

func reimburseReport(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor, note string,
) (*expensesv1alpha1.ExpenseReport, error) {
	report, err := getReportDyn(ctx, call, reportName)
	if err != nil {
		return nil, err
	}
	from := expenses.NormalizeState(report.Spec.State)
	if !expenses.ValidTransition(from, expensesv1alpha1.StateReimbursed) {
		return nil, conflictError{msg: fmt.Sprintf("cannot reimburse report in state %q", from)}
	}
	ws := db.Workspace(call.Cluster)
	totals, err := expenses.ComputeReportTotals(ctx, ws, string(report.UID))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	report.Spec.State = expensesv1alpha1.StateReimbursed
	report.Spec.ReimbursedAt = now
	updated, err := updateReportDyn(ctx, call, report)
	if err != nil {
		return nil, err
	}
	detail := fmt.Sprintf("Reimbursed %s %s", expenses.NormalizeCurrency(updated.Spec.Currency), expenses.FormatCents(totals.ReimbursableCents))
	if strings.TrimSpace(note) != "" {
		detail += " (" + strings.TrimSpace(note) + ")"
	}
	if _, err := expenses.AppendAudit(ctx, ws, string(updated.UID), updated.Name, actor, "reimbursed", detail, totals.ReimbursableCents); err != nil {
		return nil, err
	}
	_, _ = syncReportStatus(ctx, ws, call, updated)
	_ = syncPolicyStatus(ctx, call, updated.Spec.PolicyRef)
	return updated, nil
}

// --- Dynamic client helpers for verbs, backend endpoints, and MCP tools ---

func getReportDyn(ctx context.Context, call addon.Call, name string) (*expensesv1alpha1.ExpenseReport, error) {
	u, err := call.Workspace.Resource(expenseReports).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out expensesv1alpha1.ExpenseReport
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listReportsDyn(ctx context.Context, call addon.Call) ([]expensesv1alpha1.ExpenseReport, error) {
	list, err := call.Workspace.Resource(expenseReports).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]expensesv1alpha1.ExpenseReport, 0, len(list.Items))
	for i := range list.Items {
		var r expensesv1alpha1.ExpenseReport
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func getPolicyDyn(ctx context.Context, call addon.Call, name string) (*expensesv1alpha1.ExpensePolicy, error) {
	u, err := call.Workspace.Resource(expensePolicies).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out expensesv1alpha1.ExpensePolicy
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listPoliciesDyn(ctx context.Context, call addon.Call) ([]expensesv1alpha1.ExpensePolicy, error) {
	list, err := call.Workspace.Resource(expensePolicies).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]expensesv1alpha1.ExpensePolicy, 0, len(list.Items))
	for i := range list.Items {
		var p expensesv1alpha1.ExpensePolicy
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func updateReportDyn(ctx context.Context, call addon.Call, report *expensesv1alpha1.ExpenseReport) (*expensesv1alpha1.ExpenseReport, error) {
	specBytes, err := json.Marshal(report.Spec)
	if err != nil {
		return nil, err
	}
	patch := []byte(fmt.Sprintf(`{"spec":%s}`, string(specBytes)))
	u, err := call.Workspace.Resource(expenseReports).Patch(ctx, report.Name, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, err
	}
	var out expensesv1alpha1.ExpenseReport
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func syncReportStatus(ctx context.Context, ws database.Workspace, call addon.Call, report *expensesv1alpha1.ExpenseReport) (expenses.ReportTotals, error) {
	totals, err := expenses.ComputeReportTotals(ctx, ws, string(report.UID))
	if err != nil {
		return expenses.ReportTotals{}, err
	}
	statusObj := map[string]any{
		"status": map[string]any{
			"itemCount":            totals.ItemCount,
			"totalCents":           totals.TotalCents,
			"policyViolationCount": totals.PolicyViolationCount,
			"reimbursableCents":    totals.ReimbursableCents,
			"observedGeneration":   report.Generation,
		},
	}
	patchBytes, err := json.Marshal(statusObj)
	if err == nil {
		_, _ = call.Workspace.Resource(expenseReports).Patch(
			ctx, report.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}, "status",
		)
	}
	report.Status.ItemCount = totals.ItemCount
	report.Status.TotalCents = totals.TotalCents
	report.Status.PolicyViolationCount = totals.PolicyViolationCount
	report.Status.ReimbursableCents = totals.ReimbursableCents
	report.Status.ObservedGeneration = report.Generation
	return totals, nil
}

func syncPolicyStatus(ctx context.Context, call addon.Call, policyName string) error {
	if strings.TrimSpace(policyName) == "" {
		return nil
	}
	policy, err := getPolicyDyn(ctx, call, policyName)
	if err != nil {
		return err
	}
	reports, err := listReportsDyn(ctx, call)
	if err != nil {
		return err
	}
	agg := expenses.AggregatePolicy(policy, reports)
	patchBytes, err := json.Marshal(map[string]any{
		"status": map[string]any{
			"reportCount":          agg.ReportCount,
			"pendingCount":         agg.PendingCount,
			"approvedSpendCents":   agg.ApprovedSpendCents,
			"budgetUtilizationPct": agg.BudgetUtilizationPct,
			"observedGeneration":   policy.Generation,
		},
	})
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(expensePolicies).Patch(
		ctx, policy.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}, "status",
	)
	return err
}

func createReportDyn(ctx context.Context, call addon.Call, report *expensesv1alpha1.ExpenseReport) (*expensesv1alpha1.ExpenseReport, error) {
	report.APIVersion = expensesv1alpha1.SchemeGroupVersion.String()
	report.Kind = "ExpenseReport"
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(report)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: obj}
	created, err := call.Workspace.Resource(expenseReports).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out expensesv1alpha1.ExpenseReport
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
