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
	"net/http"
	"sort"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

var (
	invoicesGVR         = invv1alpha1.SchemeGroupVersion.WithResource("invoices")
	customerAccountsGVR = invv1alpha1.SchemeGroupVersion.WithResource("customeraccounts")
)

var allowAccess = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func checkAllowed(ctx context.Context, call addon.Call, resource, verb, name string) error {
	allowed, err := allowAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    invv1alpha1.GroupName,
		Version:  invv1alpha1.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, resource)
	}
	return nil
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
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s requires POST: %s is not served", call.Resource, r.Method))
	return false
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "Database operation failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

func writeUpstreamOrDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		switch ve.Status {
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			addon.Fail(w, http.StatusBadRequest, "BadInput", ve.Error())
		case http.StatusForbidden, http.StatusUnauthorized:
			addon.Fail(w, http.StatusForbidden, "Forbidden", ve.Error())
		case http.StatusNotFound:
			addon.Fail(w, http.StatusNotFound, "NotFound", ve.Error())
		default:
			addon.Fail(w, http.StatusBadGateway, "UpstreamError", ve.Error())
		}
		return
	}
	if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
		return
	}
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
		return
	}
	if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
		return
	}
	if apierrors.IsConflict(err) {
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
		return
	}
	status, code := domainErrorStatus(err)
	if status != http.StatusInternalServerError {
		addon.Fail(w, status, code, err.Error())
		return
	}
	databaseFailed(w, r, err)
}

func sanitizeDownloadFilename(raw string) string {
	s := sanitizeDNSName(raw)
	if s == "" {
		return "invoice"
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func domainErrorStatus(err error) (int, string) {
	switch {
	case errors.Is(err, invoicing.ErrNotFound):
		return http.StatusNotFound, "NotFound"
	case errors.Is(err, invoicing.ErrInvalidState):
		return http.StatusConflict, "InvalidState"
	case errors.Is(err, invoicing.ErrOverpayment):
		return http.StatusConflict, "Overpayment"
	case errors.Is(err, invoicing.ErrNoLineItems):
		return http.StatusConflict, "NoLineItems"
	case errors.Is(err, invoicing.ErrInvalidAmount),
		errors.Is(err, invoicing.ErrInvalidQuantity),
		errors.Is(err, invoicing.ErrInvalidUnitPrice),
		errors.Is(err, invoicing.ErrInvalidTaxRate),
		errors.Is(err, invoicing.ErrInvalidMethod),
		errors.Is(err, invoicing.ErrMissingDescription),
		errors.Is(err, invoicing.ErrMissingReason),
		errors.Is(err, invoicing.ErrOverflow):
		return http.StatusBadRequest, "BadInput"
	default:
		return http.StatusInternalServerError, "InternalError"
	}
}

func fromUnstructured[T any](u *unstructured.Unstructured, out *T) error {
	return runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, out)
}

func toUnstructured(obj any) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}

func getInvoice(ctx context.Context, call addon.Call, name string) (*invv1alpha1.Invoice, error) {
	u, err := call.Workspace.Resource(invoicesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var inv invv1alpha1.Invoice
	if err := fromUnstructured(u, &inv); err != nil {
		return nil, err
	}
	return &inv, nil
}

func listInvoices(ctx context.Context, call addon.Call) ([]invv1alpha1.Invoice, error) {
	ul, err := call.Workspace.Resource(invoicesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]invv1alpha1.Invoice, 0, len(ul.Items))
	for i := range ul.Items {
		var inv invv1alpha1.Invoice
		if err := fromUnstructured(&ul.Items[i], &inv); err != nil {
			return nil, err
		}
		if inv.DeletionTimestamp.IsZero() {
			out = append(out, inv)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Spec.DueAt != out[j].Spec.DueAt {
			return out[i].Spec.DueAt < out[j].Spec.DueAt
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func getCustomerAccount(ctx context.Context, call addon.Call, name string) (*invv1alpha1.CustomerAccount, error) {
	if name == "" {
		return nil, nil
	}
	u, err := call.Workspace.Resource(customerAccountsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	var acct invv1alpha1.CustomerAccount
	if err := fromUnstructured(u, &acct); err != nil {
		return nil, err
	}
	return &acct, nil
}

func listCustomerAccounts(ctx context.Context, call addon.Call) ([]invv1alpha1.CustomerAccount, error) {
	ul, err := call.Workspace.Resource(customerAccountsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]invv1alpha1.CustomerAccount, 0, len(ul.Items))
	for i := range ul.Items {
		var acct invv1alpha1.CustomerAccount
		if err := fromUnstructured(&ul.Items[i], &acct); err != nil {
			return nil, err
		}
		if acct.DeletionTimestamp.IsZero() {
			out = append(out, acct)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Spec.DisplayName != out[j].Spec.DisplayName {
			return out[i].Spec.DisplayName < out[j].Spec.DisplayName
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func updateInvoiceSpec(ctx context.Context, call addon.Call, inv *invv1alpha1.Invoice) (*invv1alpha1.Invoice, error) {
	u, err := toUnstructured(inv)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(invoicesGVR).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out invv1alpha1.Invoice
	if err := fromUnstructured(updated, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateInvoiceStatus(ctx context.Context, call addon.Call, inv *invv1alpha1.Invoice, totals invoicing.Totals, now time.Time) (*invv1alpha1.Invoice, error) {
	state := invoicing.EffectiveState(inv.Spec.State)
	daysPastDue := invoicing.DaysPastDue(inv.Spec.DueAt, totals.BalanceDueCents, state, now)
	inv.Status.LineItemCount = totals.LineItemCount
	inv.Status.SubtotalCents = totals.SubtotalCents
	inv.Status.TaxCents = totals.TaxCents
	inv.Status.TotalCents = totals.TotalCents
	inv.Status.PaidCents = totals.PaidCents
	inv.Status.BalanceDueCents = totals.BalanceDueCents
	inv.Status.Overdue = daysPastDue > 0
	inv.Status.DaysPastDue = daysPastDue
	inv.Status.ObservedGeneration = inv.Generation

	u, err := toUnstructured(inv)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(invoicesGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out invv1alpha1.Invoice
	if err := fromUnstructured(updated, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type invoiceDetailDTO struct {
	Invoice     *invv1alpha1.Invoice         `json:"invoice"`
	Customer    *invv1alpha1.CustomerAccount `json:"customer,omitempty"`
	LineItems   []invoicing.LineItem         `json:"lineItems"`
	Payments    []invoicing.Payment          `json:"payments"`
	Totals      invoicing.Totals             `json:"totals"`
	AgingBucket invoicing.AgingBucket        `json:"agingBucket"`
	DaysPastDue int                          `json:"daysPastDue"`
	Overdue     bool                         `json:"overdue"`
}

func loadInvoiceDetail(ctx context.Context, db *database.DB, call addon.Call, name string, now time.Time) (*invoiceDetailDTO, error) {
	inv, err := getInvoice(ctx, call, name)
	if err != nil {
		return nil, err
	}
	var acct *invv1alpha1.CustomerAccount
	if inv.Spec.CustomerRef != "" && checkAllowed(ctx, call, "customeraccounts", "get", inv.Spec.CustomerRef) == nil {
		acct, err = getCustomerAccount(ctx, call, inv.Spec.CustomerRef)
		if err != nil {
			return nil, err
		}
	}
	lines, payments, totals, err := invoicing.LoadInvoiceTotals(ctx, db.Workspace(call.Cluster), string(inv.UID), inv.Spec.TaxRateBps)
	if err != nil {
		return nil, err
	}
	state := invoicing.EffectiveState(inv.Spec.State)
	days := invoicing.DaysPastDue(inv.Spec.DueAt, totals.BalanceDueCents, state, now)
	bucket := invoicing.ClassifyAging(inv.Spec.DueAt, totals.BalanceDueCents, state, now)
	return &invoiceDetailDTO{
		Invoice:     inv,
		Customer:    acct,
		LineItems:   lines,
		Payments:    payments,
		Totals:      totals,
		AgingBucket: bucket,
		DaysPastDue: days,
		Overdue:     days > 0,
	}, nil
}

func groupByInvoiceUID[T any](items []T, uidFn func(T) string) map[string][]T {
	m := make(map[string][]T)
	for _, it := range items {
		k := uidFn(it)
		m[k] = append(m[k], it)
	}
	return m
}

func buildEnrichedInvoices(ctx context.Context, db *database.DB, call addon.Call, now time.Time) ([]invv1alpha1.Invoice, []invv1alpha1.CustomerAccount, map[string][]invoicing.LineItem, map[string][]invoicing.Payment, error) {
	invoices, err := listInvoices(ctx, call)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	var customers []invv1alpha1.CustomerAccount
	if checkAllowed(ctx, call, "customeraccounts", "list", "") == nil {
		customers, err = listCustomerAccounts(ctx, call)
		if err != nil {
			return nil, nil, nil, nil, err
		}
	}
	ws := db.Workspace(call.Cluster)
	allLines, err := invoicing.ListAllLineItems(ctx, ws)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	allPayments, err := invoicing.ListAllPayments(ctx, ws)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	linesByUID := groupByInvoiceUID(allLines, func(l invoicing.LineItem) string { return l.InvoiceUID })
	paymentsByUID := groupByInvoiceUID(allPayments, func(p invoicing.Payment) string { return p.InvoiceUID })

	// Populate fresh computed totals in-memory so read endpoints are immediately
	// consistent even before async reconciler status updates settle.
	for i := range invoices {
		uid := string(invoices[i].UID)
		totals := invoicing.ComputeTotals(linesByUID[uid], invoices[i].Spec.TaxRateBps, paymentsByUID[uid])
		state := invoicing.EffectiveState(invoices[i].Spec.State)
		days := invoicing.DaysPastDue(invoices[i].Spec.DueAt, totals.BalanceDueCents, state, now)
		invoices[i].Status.LineItemCount = totals.LineItemCount
		invoices[i].Status.SubtotalCents = totals.SubtotalCents
		invoices[i].Status.TaxCents = totals.TaxCents
		invoices[i].Status.TotalCents = totals.TotalCents
		invoices[i].Status.PaidCents = totals.PaidCents
		invoices[i].Status.BalanceDueCents = totals.BalanceDueCents
		invoices[i].Status.DaysPastDue = days
		invoices[i].Status.Overdue = days > 0
	}
	return invoices, customers, linesByUID, paymentsByUID, nil
}

func decodeJSON(raw json.RawMessage, into any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}
