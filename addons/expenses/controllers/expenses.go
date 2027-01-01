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

// Package controllers holds the expenses add-on's multicluster reconcilers.
package controllers

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/expenses/expenses"
)

// ReportFinalizer holds a deleted ExpenseReport until its expense_items and
// expense_audit_log rows are removed from PostgreSQL.
const ReportFinalizer = "expenses.samples.railgrid.ai/ledger"

// ExpenseReportReconciler keeps ExpenseReport status synchronized with its
// PostgreSQL line items and enforces finalizer cleanup on deletion.
type ExpenseReportReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupReports registers the ExpenseReport reconciler on mgr.
func SetupReports(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("expensereport").
			For(&expensesv1alpha1.ExpenseReport{}).
			Complete(&ExpenseReportReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes one ExpenseReport's status and cleans up rows on deletion.
func (r *ExpenseReportReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var report expensesv1alpha1.ExpenseReport
	if err := kube.Get(ctx, req.NamespacedName, &report); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !report.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&report, ReportFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := expenses.DeleteReportRows(ctx, rows, string(report.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&report, ReportFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &report)
	}

	if controllerutil.AddFinalizer(&report, ReportFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &report)
	}

	var policy *expensesv1alpha1.ExpensePolicy
	if report.Spec.PolicyRef != "" {
		var p expensesv1alpha1.ExpensePolicy
		if err := kube.Get(ctx, types.NamespacedName{Name: report.Spec.PolicyRef}, &p); err == nil {
			policy = &p
		}
	}
	if err := expenses.ReevaluateReportItems(ctx, rows, string(report.UID), policy); err != nil {
		_ = setReportCondition(ctx, kube, &report, metav1.ConditionFalse, "DatabaseUnavailable", "Failed to evaluate report items against policy.")
		return ctrl.Result{}, err
	}

	totals, err := expenses.ComputeReportTotals(ctx, rows, string(report.UID))
	if err != nil {
		_ = setReportCondition(ctx, kube, &report, metav1.ConditionFalse, "DatabaseUnavailable", "Failed to compute report totals from database.")
		return ctrl.Result{}, err
	}

	ready := meta.FindStatusCondition(report.Status.Conditions, expensesv1alpha1.ConditionReady)
	upToDate := report.Status.ObservedGeneration == report.Generation &&
		report.Status.ItemCount == totals.ItemCount &&
		report.Status.TotalCents == totals.TotalCents &&
		report.Status.PolicyViolationCount == totals.PolicyViolationCount &&
		report.Status.ReimbursableCents == totals.ReimbursableCents &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if upToDate {
		return ctrl.Result{}, nil
	}

	report.Status.ObservedGeneration = report.Generation
	report.Status.ItemCount = totals.ItemCount
	report.Status.TotalCents = totals.TotalCents
	report.Status.PolicyViolationCount = totals.PolicyViolationCount
	report.Status.ReimbursableCents = totals.ReimbursableCents
	msg := fmt.Sprintf("%d items, %s %s (%d violations).",
		totals.ItemCount,
		expenses.NormalizeCurrency(report.Spec.Currency),
		expenses.FormatCents(totals.TotalCents),
		totals.PolicyViolationCount,
	)
	meta.SetStatusCondition(&report.Status.Conditions, metav1.Condition{
		Type:               expensesv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            msg,
		ObservedGeneration: report.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &report)
}

func setReportCondition(ctx context.Context, kube client.Client, report *expensesv1alpha1.ExpenseReport, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&report.Status.Conditions, metav1.Condition{
		Type:               expensesv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: report.Generation,
	})
	return kube.Status().Update(ctx, report)
}

// ExpensePolicyReconciler aggregates report counts, pending counts, approved
// spend, and budget utilization percentage across all ExpenseReports referencing
// each ExpensePolicy.
type ExpensePolicyReconciler struct {
	manager mcmanager.Manager
}

// SetupPolicies registers the ExpensePolicy reconciler on mgr.
func SetupPolicies() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("expensepolicy").
			For(&expensesv1alpha1.ExpensePolicy{}).
			Watches(
				&expensesv1alpha1.ExpenseReport{},
				mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []ctrl.Request {
					_ = ctx
					r, ok := obj.(*expensesv1alpha1.ExpenseReport)
					if !ok || r.Spec.PolicyRef == "" {
						return nil
					}
					return []ctrl.Request{{NamespacedName: types.NamespacedName{Name: r.Spec.PolicyRef}}}
				}),
			).
			Complete(&ExpensePolicyReconciler{manager: mgr})
	}
}

// Reconcile aggregates policy status from ExpenseReports in the same workspace.
func (r *ExpensePolicyReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var policy expensesv1alpha1.ExpensePolicy
	if err := kube.Get(ctx, req.NamespacedName, &policy); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var reportList expensesv1alpha1.ExpenseReportList
	if err := kube.List(ctx, &reportList); err != nil {
		return ctrl.Result{}, err
	}

	agg := expenses.AggregatePolicy(&policy, reportList.Items)
	ready := meta.FindStatusCondition(policy.Status.Conditions, expensesv1alpha1.ConditionReady)
	upToDate := policy.Status.ObservedGeneration == policy.Generation &&
		policy.Status.ReportCount == agg.ReportCount &&
		policy.Status.PendingCount == agg.PendingCount &&
		policy.Status.ApprovedSpendCents == agg.ApprovedSpendCents &&
		policy.Status.BudgetUtilizationPct == agg.BudgetUtilizationPct &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if upToDate {
		return ctrl.Result{}, nil
	}

	policy.Status.ObservedGeneration = policy.Generation
	policy.Status.ReportCount = agg.ReportCount
	policy.Status.PendingCount = agg.PendingCount
	policy.Status.ApprovedSpendCents = agg.ApprovedSpendCents
	policy.Status.BudgetUtilizationPct = agg.BudgetUtilizationPct
	msg := fmt.Sprintf("%d reports (%d pending), %d%% budget used.", agg.ReportCount, agg.PendingCount, agg.BudgetUtilizationPct)
	meta.SetStatusCondition(&policy.Status.Conditions, metav1.Condition{
		Type:               expensesv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Aggregated",
		Message:            msg,
		ObservedGeneration: policy.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &policy)
}
