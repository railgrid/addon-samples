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

// Package controllers reconciles Invoice and CustomerAccount resources across
// every workspace bound to the invoicing add-on.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds an Invoice until its PostgreSQL line items and payments are
// deleted so ledger rows never outlive their owning object.
const Finalizer = "invoicing.samples.railgrid.ai/ledger"

// InvoiceReconciler computes exact integer-cents totals, overdue state, and
// cleans up PostgreSQL ledger rows via finalizer on deletion.
type InvoiceReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupInvoices registers InvoiceReconciler on mgr.
func SetupInvoices(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("invoice").
			For(&invv1alpha1.Invoice{}).
			Complete(&InvoiceReconciler{manager: mgr, db: db})
	}
}

// Reconcile syncs one Invoice's status with its spec and PostgreSQL rows.
func (r *InvoiceReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var inv invv1alpha1.Invoice
	if err := kube.Get(ctx, req.NamespacedName, &inv); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !inv.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&inv, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := invoicing.DeleteInvoiceRows(ctx, ws, string(inv.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&inv, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &inv)
	}

	if controllerutil.AddFinalizer(&inv, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &inv)
	}

	_, _, totals, err := invoicing.LoadInvoiceTotals(ctx, ws, string(inv.UID), inv.Spec.TaxRateBps)
	if err != nil {
		meta.SetStatusCondition(&inv.Status.Conditions, metav1.Condition{
			Type:               invv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Invoice ledger rows could not be read; retrying.",
			ObservedGeneration: inv.Generation,
		})
		_ = kube.Status().Update(ctx, &inv)
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	state := invoicing.EffectiveState(inv.Spec.State)
	daysPastDue := invoicing.DaysPastDue(inv.Spec.DueAt, totals.BalanceDueCents, state, now)
	overdue := daysPastDue > 0

	nextStatus := invv1alpha1.InvoiceStatus{
		LineItemCount:      totals.LineItemCount,
		SubtotalCents:      totals.SubtotalCents,
		TaxCents:           totals.TaxCents,
		TotalCents:         totals.TotalCents,
		PaidCents:          totals.PaidCents,
		BalanceDueCents:    totals.BalanceDueCents,
		Overdue:            overdue,
		DaysPastDue:        daysPastDue,
		ObservedGeneration: inv.Generation,
		Conditions:         inv.Status.Conditions,
	}
	msg := fmt.Sprintf("State %s, %d lines, total %s, balance due %s.",
		state, totals.LineItemCount, invoicing.FormatCents(totals.TotalCents), invoicing.FormatCents(totals.BalanceDueCents))
	if overdue {
		msg = fmt.Sprintf("Overdue by %d days: balance due %s.", daysPastDue, invoicing.FormatCents(totals.BalanceDueCents))
	}
	meta.SetStatusCondition(&nextStatus.Conditions, metav1.Condition{
		Type:               invv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            msg,
		ObservedGeneration: inv.Generation,
	})

	ready := meta.FindStatusCondition(inv.Status.Conditions, invv1alpha1.ConditionReady)
	unchanged := inv.Status.ObservedGeneration == nextStatus.ObservedGeneration &&
		inv.Status.LineItemCount == nextStatus.LineItemCount &&
		inv.Status.SubtotalCents == nextStatus.SubtotalCents &&
		inv.Status.TaxCents == nextStatus.TaxCents &&
		inv.Status.TotalCents == nextStatus.TotalCents &&
		inv.Status.PaidCents == nextStatus.PaidCents &&
		inv.Status.BalanceDueCents == nextStatus.BalanceDueCents &&
		inv.Status.Overdue == nextStatus.Overdue &&
		inv.Status.DaysPastDue == nextStatus.DaysPastDue &&
		ready != nil && ready.Status == metav1.ConditionTrue && ready.Message == msg

	if !unchanged {
		inv.Status = nextStatus
		if err := kube.Status().Update(ctx, &inv); err != nil {
			return ctrl.Result{}, err
		}
	}

	return ctrl.Result{}, nil
}

// CustomerAccountReconciler aggregates invoice counts and exact integer-cents
// balances onto each CustomerAccount's status whenever accounts or invoices change.
type CustomerAccountReconciler struct {
	manager mcmanager.Manager
}

// SetupCustomerAccounts registers CustomerAccountReconciler on mgr.
func SetupCustomerAccounts() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("customeraccount").
			For(&invv1alpha1.CustomerAccount{}).
			Watches(&invv1alpha1.Invoice{}, mchandler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []reconcile.Request {
				inv, ok := obj.(*invv1alpha1.Invoice)
				if !ok || inv.Spec.CustomerRef == "" {
					return nil
				}
				return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: inv.Spec.CustomerRef}}}
			})).
			Complete(&CustomerAccountReconciler{manager: mgr})
	}
}

// Reconcile aggregates all invoices referencing this CustomerAccount.
func (r *CustomerAccountReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var acct invv1alpha1.CustomerAccount
	if err := kube.Get(ctx, req.NamespacedName, &acct); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var list invv1alpha1.InvoiceList
	if err := kube.List(ctx, &list); err != nil {
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	var (
		invoiceCount     int
		openBalanceCents int64
		totalPaidCents   int64
		overdueCount     int
	)
	for _, inv := range list.Items {
		if !inv.DeletionTimestamp.IsZero() || inv.Spec.CustomerRef != acct.Name {
			continue
		}
		state := invoicing.EffectiveState(inv.Spec.State)
		if state == invv1alpha1.InvoiceStateVoided {
			continue
		}
		invoiceCount++
		totalPaidCents += inv.Status.PaidCents
		if invoicing.IsOpenState(state) {
			openBalanceCents += inv.Status.BalanceDueCents
			if invoicing.IsOverdue(inv.Spec.DueAt, inv.Status.BalanceDueCents, state, now) {
				overdueCount++
			}
		}
	}

	msg := fmt.Sprintf("%d active invoices, open balance %s, collected %s.",
		invoiceCount, invoicing.FormatCents(openBalanceCents), invoicing.FormatCents(totalPaidCents))
	if overdueCount > 0 {
		msg = fmt.Sprintf("%d active invoices (%d overdue), open balance %s.",
			invoiceCount, overdueCount, invoicing.FormatCents(openBalanceCents))
	}

	ready := meta.FindStatusCondition(acct.Status.Conditions, invv1alpha1.ConditionReady)
	unchanged := acct.Status.ObservedGeneration == acct.Generation &&
		acct.Status.InvoiceCount == invoiceCount &&
		acct.Status.OpenBalanceCents == openBalanceCents &&
		acct.Status.TotalPaidCents == totalPaidCents &&
		acct.Status.OverdueCount == overdueCount &&
		ready != nil && ready.Status == metav1.ConditionTrue && ready.Message == msg

	if unchanged {
		return ctrl.Result{}, nil
	}

	acct.Status.InvoiceCount = invoiceCount
	acct.Status.OpenBalanceCents = openBalanceCents
	acct.Status.TotalPaidCents = totalPaidCents
	acct.Status.OverdueCount = overdueCount
	acct.Status.ObservedGeneration = acct.Generation
	meta.SetStatusCondition(&acct.Status.Conditions, metav1.Condition{
		Type:               invv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Aggregated",
		Message:            msg,
		ObservedGeneration: acct.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &acct)
}
