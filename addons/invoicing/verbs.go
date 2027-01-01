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
	"fmt"
	"net/http"
	"strings"
	"time"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

type addLineInput struct {
	Description    string `json:"description"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int64  `json:"unitPriceCents"`
	SortOrder      int    `json:"sortOrder,omitempty"`
}

type deleteLineInput struct {
	ID string `json:"id"`
}

type issueInput struct {
	IssuedAt string `json:"issuedAt,omitempty"`
	DueAt    string `json:"dueAt,omitempty"`
}

type recordPaymentInput struct {
	AmountCents int64  `json:"amountCents"`
	Method      string `json:"method"`
	Reference   string `json:"reference,omitempty"`
	Note        string `json:"note,omitempty"`
	PaidAt      string `json:"paidAt,omitempty"`
}

type voidInput struct {
	Reason string `json:"reason"`
}

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "invoices",
			Name:     "add-line",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "update", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in addLineInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := execAddLine(r.Context(), db, call, call.Name, in)
				if err != nil {
					writeVerbError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "invoices",
			Name:     "delete-line",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "update", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in deleteLineInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := execDeleteLine(r.Context(), db, call, call.Name, in)
				if err != nil {
					writeVerbError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "invoices",
			Name:     "issue",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "update", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in issueInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := execIssue(r.Context(), db, call, call.Name, in)
				if err != nil {
					writeVerbError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "invoices",
			Name:     "record-payment",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "update", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in recordPaymentInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := execRecordPayment(r.Context(), db, call, call.Name, in)
				if err != nil {
					writeVerbError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "invoices",
			Name:     "void",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "update", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in voidInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := execVoid(r.Context(), db, call, call.Name, in)
				if err != nil {
					writeVerbError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "invoices",
			Name:     "publish-statement-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "update", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in publishStatementDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := execPublishStatementDoc(r.Context(), db, call, call.Name, in)
				if err != nil {
					writeVerbError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func writeVerbError(w http.ResponseWriter, r *http.Request, err error) {
	writeUpstreamOrDomainError(w, r, err)
}

func execAddLine(ctx context.Context, db *database.DB, call addon.Call, name string, in addLineInput) (map[string]any, error) {
	inv, err := getInvoice(ctx, call, name)
	if err != nil {
		return nil, err
	}
	if err := invoicing.ValidateEditLines(inv.Spec.State); err != nil {
		return nil, err
	}
	ws := db.Workspace(call.Cluster)
	li, err := invoicing.AddLineItem(ctx, ws, invoicing.LineItem{
		InvoiceUID:     string(inv.UID),
		InvoiceName:    inv.Name,
		Description:    in.Description,
		Quantity:       in.Quantity,
		UnitPriceCents: in.UnitPriceCents,
		SortOrder:      in.SortOrder,
	})
	if err != nil {
		return nil, err
	}
	lines, payments, totals, err := invoicing.LoadInvoiceTotals(ctx, ws, string(inv.UID), inv.Spec.TaxRateBps)
	if err != nil {
		return nil, err
	}
	updated, err := updateInvoiceStatus(ctx, call, inv, totals, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"lineItem":  li,
		"lineItems": lines,
		"payments":  payments,
		"totals":    totals,
		"invoice":   updated,
	}, nil
}

func execDeleteLine(ctx context.Context, db *database.DB, call addon.Call, name string, in deleteLineInput) (map[string]any, error) {
	inv, err := getInvoice(ctx, call, name)
	if err != nil {
		return nil, err
	}
	if err := invoicing.ValidateEditLines(inv.Spec.State); err != nil {
		return nil, err
	}
	ws := db.Workspace(call.Cluster)
	if err := invoicing.DeleteLineItem(ctx, ws, string(inv.UID), in.ID); err != nil {
		return nil, err
	}
	lines, payments, totals, err := invoicing.LoadInvoiceTotals(ctx, ws, string(inv.UID), inv.Spec.TaxRateBps)
	if err != nil {
		return nil, err
	}
	updated, err := updateInvoiceStatus(ctx, call, inv, totals, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"deletedId": in.ID,
		"lineItems": lines,
		"payments":  payments,
		"totals":    totals,
		"invoice":   updated,
	}, nil
}

func execIssue(ctx context.Context, db *database.DB, call addon.Call, name string, in issueInput) (map[string]any, error) {
	inv, err := getInvoice(ctx, call, name)
	if err != nil {
		return nil, err
	}
	ws := db.Workspace(call.Cluster)
	_, _, totals, err := invoicing.LoadInvoiceTotals(ctx, ws, string(inv.UID), inv.Spec.TaxRateBps)
	if err != nil {
		return nil, err
	}
	if err := invoicing.ValidateIssue(inv.Spec.State, totals.LineItemCount); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	issuedAt := strings.TrimSpace(in.IssuedAt)
	if issuedAt == "" {
		issuedAt = strings.TrimSpace(inv.Spec.IssuedAt)
	}
	if issuedAt == "" {
		issuedAt = now.Format("2006-01-02")
	}
	if err := invoicing.ValidateDate(issuedAt); err != nil {
		return nil, fmt.Errorf("%w: %s", invoicing.ErrInvalidAmount, err.Error())
	}

	dueAt := strings.TrimSpace(in.DueAt)
	if dueAt == "" {
		dueAt = strings.TrimSpace(inv.Spec.DueAt)
	}
	if dueAt == "" {
		terms := 30
		if acct, err := getCustomerAccount(ctx, call, inv.Spec.CustomerRef); err == nil && acct != nil && acct.Spec.PaymentTermsDays >= 0 {
			terms = acct.Spec.PaymentTermsDays
		}
		dueAt = invoicing.DefaultDueDate(issuedAt, terms)
	}
	if err := invoicing.ValidateDate(dueAt); err != nil {
		return nil, fmt.Errorf("%w: %s", invoicing.ErrInvalidAmount, err.Error())
	}

	inv.Spec.State = invv1alpha1.InvoiceStateIssued
	inv.Spec.IssuedAt = issuedAt
	inv.Spec.DueAt = dueAt
	updated, err := updateInvoiceSpec(ctx, call, inv)
	if err != nil {
		return nil, err
	}
	updated, err = updateInvoiceStatus(ctx, call, updated, totals, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"invoice": updated,
		"totals":  totals,
	}, nil
}

func execRecordPayment(ctx context.Context, db *database.DB, call addon.Call, name string, in recordPaymentInput) (map[string]any, error) {
	inv, err := getInvoice(ctx, call, name)
	if err != nil {
		return nil, err
	}
	ws := db.Workspace(call.Cluster)
	_, _, currentTotals, err := invoicing.LoadInvoiceTotals(ctx, ws, string(inv.UID), inv.Spec.TaxRateBps)
	if err != nil {
		return nil, err
	}
	method := strings.ToLower(strings.TrimSpace(in.Method))
	if method == "" {
		method = "ach"
	}
	if err := invoicing.ValidateRecordPayment(inv.Spec.State, in.AmountCents, currentTotals.BalanceDueCents, method); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	paidAt := now
	if raw := strings.TrimSpace(in.PaidAt); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			paidAt = t.UTC()
		} else if t, err := time.Parse("2006-01-02", raw); err == nil {
			paidAt = t.UTC()
		} else {
			return nil, fmt.Errorf("%w: paidAt must be YYYY-MM-DD or RFC 3339", invoicing.ErrInvalidAmount)
		}
	}

	recordedBy := ""
	if call.Caller != nil {
		recordedBy = call.Caller.GetName()
	}
	payment, err := invoicing.RecordPayment(ctx, ws, invoicing.Payment{
		InvoiceUID:  string(inv.UID),
		InvoiceName: inv.Name,
		AmountCents: in.AmountCents,
		Method:      method,
		Reference:   in.Reference,
		Note:        in.Note,
		RecordedBy:  recordedBy,
		PaidAt:      paidAt,
	})
	if err != nil {
		return nil, err
	}

	nextState := invoicing.NextStateAfterPayment(currentTotals.BalanceDueCents, in.AmountCents)
	inv.Spec.State = nextState
	updated, err := updateInvoiceSpec(ctx, call, inv)
	if err != nil {
		return nil, err
	}
	lines, payments, newTotals, err := invoicing.LoadInvoiceTotals(ctx, ws, string(inv.UID), updated.Spec.TaxRateBps)
	if err != nil {
		return nil, err
	}
	updated, err = updateInvoiceStatus(ctx, call, updated, newTotals, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"payment":   payment,
		"lineItems": lines,
		"payments":  payments,
		"totals":    newTotals,
		"invoice":   updated,
	}, nil
}

func execVoid(ctx context.Context, db *database.DB, call addon.Call, name string, in voidInput) (map[string]any, error) {
	inv, err := getInvoice(ctx, call, name)
	if err != nil {
		return nil, err
	}
	if err := invoicing.ValidateVoid(inv.Spec.State, in.Reason); err != nil {
		return nil, err
	}
	inv.Spec.State = invv1alpha1.InvoiceStateVoided
	inv.Spec.VoidReason = strings.TrimSpace(in.Reason)
	updated, err := updateInvoiceSpec(ctx, call, inv)
	if err != nil {
		return nil, err
	}
	_, _, totals, err := invoicing.LoadInvoiceTotals(ctx, db.Workspace(call.Cluster), string(inv.UID), updated.Spec.TaxRateBps)
	if err != nil {
		return nil, err
	}
	updated, err = updateInvoiceStatus(ctx, call, updated, totals, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"invoice": updated,
		"totals":  totals,
	}, nil
}
