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

// Package controllers holds addon-timeoff's reconcilers for LeavePolicy and
// EmployeeBalance. Each watches its CRD across all bound workspaces and cleans
// up owned Postgres rows via finalizers on deletion.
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

// LeavePolicyFinalizer holds a LeavePolicy until its associated database rows
// are removed.
const LeavePolicyFinalizer = "timeoff.samples.railgrid.ai/policy-data"

// LeavePolicyReconciler reconciles LeavePolicy status and finalizer cleanup.
type LeavePolicyReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupLeavePolicies registers the LeavePolicy reconciler on mgr.
func SetupLeavePolicies(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("leavepolicy").
			For(&timeoffv1alpha1.LeavePolicy{}).
			Complete(&LeavePolicyReconciler{manager: mgr, db: db})
	}
}

// Reconcile updates LeavePolicy status metrics and handles finalizer cleanup.
func (r *LeavePolicyReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var policy timeoffv1alpha1.LeavePolicy
	if err := kube.Get(ctx, req.NamespacedName, &policy); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !policy.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&policy, LeavePolicyFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := timeoff.DeletePolicyData(ctx, ws, policy.Name); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&policy, LeavePolicyFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &policy)
	}
	if controllerutil.AddFinalizer(&policy, LeavePolicyFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &policy)
	}

	var employees timeoffv1alpha1.EmployeeBalanceList
	if err := kube.List(ctx, &employees); err != nil {
		return ctrl.Result{}, err
	}
	var employeeCount int32
	for _, eb := range employees.Items {
		if eb.Spec.PolicyRef == policy.Name {
			employeeCount++
		}
	}

	totals, err := timeoff.GetPolicyTotals(ctx, ws, policy.Name, time.Now().UTC().Year())
	if err != nil {
		_ = setPolicyStatus(ctx, kube, &policy, policy.Status.EmployeeCount, policy.Status.PendingCount, policy.Status.ApprovedHoursYTD, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read policy metrics from database; retrying.")
		return ctrl.Result{}, err
	}

	ready := meta.FindStatusCondition(policy.Status.Conditions, timeoffv1alpha1.ConditionReady)
	if policy.Status.ObservedGeneration == policy.Generation &&
		policy.Status.EmployeeCount == employeeCount &&
		policy.Status.PendingCount == totals.PendingCount &&
		policy.Status.ApprovedHoursYTD == totals.ApprovedHoursYTD &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	msg := fmt.Sprintf("Policy %s tracks %d employees (%d pending, %dh approved YTD).", policy.Spec.DisplayName, employeeCount, totals.PendingCount, totals.ApprovedHoursYTD)
	return ctrl.Result{}, setPolicyStatus(ctx, kube, &policy, employeeCount, totals.PendingCount, totals.ApprovedHoursYTD, metav1.ConditionTrue, "Reconciled", msg)
}

func setPolicyStatus(
	ctx context.Context,
	kube client.Client,
	policy *timeoffv1alpha1.LeavePolicy,
	employeeCount, pendingCount, approvedHoursYTD int32,
	status metav1.ConditionStatus,
	reason, message string,
) error {
	if status == metav1.ConditionTrue {
		policy.Status.ObservedGeneration = policy.Generation
		policy.Status.EmployeeCount = employeeCount
		policy.Status.PendingCount = pendingCount
		policy.Status.ApprovedHoursYTD = approvedHoursYTD
	}
	meta.SetStatusCondition(&policy.Status.Conditions, metav1.Condition{
		Type:               timeoffv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: policy.Generation,
	})
	return kube.Status().Update(ctx, policy)
}
