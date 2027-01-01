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

package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	timeoffv1alpha1 "github.com/railgrid/addon-samples/addons/timeoff/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/timeoff/timeoff"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// EmployeeBalanceFinalizer holds an EmployeeBalance until its leave_requests
// and leave_ledger rows are deleted from Postgres.
const EmployeeBalanceFinalizer = "timeoff.samples.railgrid.ai/employee-data"

// EmployeeBalanceReconciler computes live balance status from Postgres and
// handles finalizer cleanup on deletion.
type EmployeeBalanceReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupEmployeeBalances registers the EmployeeBalance reconciler on mgr.
func SetupEmployeeBalances(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("employeebalance").
			For(&timeoffv1alpha1.EmployeeBalance{}).
			Complete(&EmployeeBalanceReconciler{manager: mgr, db: db})
	}
}

// Reconcile updates EmployeeBalance derived status and cleans up Postgres rows on delete.
func (r *EmployeeBalanceReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var emp timeoffv1alpha1.EmployeeBalance
	if err := kube.Get(ctx, req.NamespacedName, &emp); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !emp.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&emp, EmployeeBalanceFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := timeoff.DeleteEmployeeData(ctx, ws, string(emp.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&emp, EmployeeBalanceFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &emp)
	}
	if controllerutil.AddFinalizer(&emp, EmployeeBalanceFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &emp)
	}

	totals, err := timeoff.GetEmployeeTotals(ctx, ws, string(emp.UID), time.Now().UTC())
	if err != nil {
		_ = setEmployeeStatus(ctx, kube, &emp, timeoff.BalanceSummary{}, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read employee balance totals from database; retrying.")
		return ctrl.Result{}, err
	}
	summary := timeoff.ComputeBalance(emp.Spec.StartingHours, emp.Spec.AccruedHours, totals)

	ready := meta.FindStatusCondition(emp.Status.Conditions, timeoffv1alpha1.ConditionReady)
	if emp.Status.ObservedGeneration == emp.Generation &&
		emp.Status.UsedHours == summary.UsedHours &&
		emp.Status.PendingHours == summary.PendingHours &&
		emp.Status.AdjustedHours == summary.AdjustedHours &&
		emp.Status.AvailableHours == summary.AvailableHours &&
		emp.Status.PendingRequestCount == summary.PendingRequestCount &&
		emp.Status.UpcomingRequestCount == summary.UpcomingRequestCount &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	msg := fmt.Sprintf("Available %dh (used %dh, pending %dh, adjusted %dh).", summary.AvailableHours, summary.UsedHours, summary.PendingHours, summary.AdjustedHours)
	return ctrl.Result{}, setEmployeeStatus(ctx, kube, &emp, summary, metav1.ConditionTrue, "Reconciled", msg)
}

func setEmployeeStatus(
	ctx context.Context,
	kube client.Client,
	emp *timeoffv1alpha1.EmployeeBalance,
	summary timeoff.BalanceSummary,
	status metav1.ConditionStatus,
	reason, message string,
) error {
	if status == metav1.ConditionTrue {
		emp.Status.ObservedGeneration = emp.Generation
		emp.Status.UsedHours = summary.UsedHours
		emp.Status.PendingHours = summary.PendingHours
		emp.Status.AdjustedHours = summary.AdjustedHours
		emp.Status.AvailableHours = summary.AvailableHours
		emp.Status.PendingRequestCount = summary.PendingRequestCount
		emp.Status.UpcomingRequestCount = summary.UpcomingRequestCount
	}
	meta.SetStatusCondition(&emp.Status.Conditions, metav1.Condition{
		Type:               timeoffv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: emp.Generation,
	})
	return kube.Status().Update(ctx, emp)
}
