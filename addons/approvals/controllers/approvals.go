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

// Package controllers holds the approvals add-on reconcilers. They run over
// every workspace that bound the add-on, acting as the add-on.
package controllers

import (
	"context"
	"fmt"
	"reflect"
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

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/approvals/approvals"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds an ApprovalRequest until its decision rows are deleted from Postgres.
const Finalizer = "approvals.samples.railgrid.ai/decisions"

// ApprovalRequestReconciler maintains stage progress, decision metrics, SLA state,
// and finalizer cleanup for ApprovalRequest objects.
type ApprovalRequestReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupApprovalRequests registers ApprovalRequestReconciler on mgr.
func SetupApprovalRequests(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("approval-request").
			For(&approvalsv1alpha1.ApprovalRequest{}).
			Complete(&ApprovalRequestReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes one ApprovalRequest's derived status and cleans up DB rows on deletion.
func (r *ApprovalRequestReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var request approvalsv1alpha1.ApprovalRequest
	if err := kube.Get(ctx, req.NamespacedName, &request); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !request.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&request, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := approvals.DeleteRequestRows(ctx, rows, string(request.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&request, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &request)
	}
	if controllerutil.AddFinalizer(&request, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &request)
	}

	now := time.Now().UTC()
	decisions, err := approvals.ListDecisionsForRequest(ctx, rows, string(request.UID))
	if err != nil {
		_ = setRequestCondition(ctx, kube, &request, metav1.ConditionFalse, "DatabaseUnavailable", "Decision history could not be read; retrying.")
		return ctrl.Result{}, err
	}

	var policy *approvalsv1alpha1.ApprovalPolicy
	if request.Spec.PolicyRef != "" {
		var p approvalsv1alpha1.ApprovalPolicy
		if err := kube.Get(ctx, types.NamespacedName{Name: request.Spec.PolicyRef}, &p); err == nil {
			policy = &p
		} else if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
	}

	enriched := approvals.EnrichRequest(request, policy, decisions, now)
	newStatus := approvalsv1alpha1.ApprovalRequestStatus{
		StageCount:         enriched.StageCount,
		ApprovalsInStage:   enriched.ApprovalsInStage,
		RequiredInStage:    enriched.RequiredInStage,
		DecisionCount:      enriched.DecisionCount,
		SLABreached:        enriched.SLABreached,
		Escalated:          enriched.Escalated,
		ObservedGeneration: request.Generation,
		Conditions:         append([]metav1.Condition{}, request.Status.Conditions...),
	}
	if policy == nil {
		meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
			Type:               approvalsv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "PolicyNotFound",
			Message:            fmt.Sprintf("Referenced ApprovalPolicy %q was not found.", request.Spec.PolicyRef),
			ObservedGeneration: request.Generation,
		})
	} else {
		msg := fmt.Sprintf("Stage %d/%d (%d/%d approvals), %d decisions.",
			min(request.Spec.CurrentStageIndex+1, max(enriched.StageCount, 1)),
			enriched.StageCount,
			enriched.ApprovalsInStage,
			enriched.RequiredInStage,
			enriched.DecisionCount,
		)
		meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
			Type:               approvalsv1alpha1.ConditionReady,
			Status:             metav1.ConditionTrue,
			Reason:             "Synced",
			Message:            msg,
			ObservedGeneration: request.Generation,
		})
	}

	if !reflect.DeepEqual(request.Status, newStatus) {
		request.Status = newStatus
		if err := kube.Status().Update(ctx, &request); err != nil {
			return ctrl.Result{}, err
		}
	}

	if policy == nil {
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	if enriched.State == approvalsv1alpha1.StatePending && !enriched.SLABreached {
		if due, ok := approvals.ParseTimestamp(request.Spec.DueAt); ok {
			wait := time.Until(due)
			if wait > 0 && wait <= 24*time.Hour {
				return ctrl.Result{RequeueAfter: wait + time.Second}, nil
			}
		}
	}
	return ctrl.Result{}, nil
}

func setRequestCondition(ctx context.Context, kube client.Client, request *approvalsv1alpha1.ApprovalRequest, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&request.Status.Conditions, metav1.Condition{
		Type:               approvalsv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: request.Generation,
	})
	return kube.Status().Update(ctx, request)
}

// ApprovalPolicyReconciler aggregates live request, pending, and SLA-breached
// counts onto each ApprovalPolicy status.
type ApprovalPolicyReconciler struct {
	manager mcmanager.Manager
}

// SetupApprovalPolicies registers ApprovalPolicyReconciler on mgr.
func SetupApprovalPolicies() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("approval-policy").
			For(&approvalsv1alpha1.ApprovalPolicy{}).
			Watches(&approvalsv1alpha1.ApprovalRequest{}, mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
				req, ok := obj.(*approvalsv1alpha1.ApprovalRequest)
				if !ok || req.Spec.PolicyRef == "" {
					return nil
				}
				return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: req.Spec.PolicyRef}}}
			})).
			Complete(&ApprovalPolicyReconciler{manager: mgr})
	}
}

// Reconcile aggregates request counts for one ApprovalPolicy.
func (r *ApprovalPolicyReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var policy approvalsv1alpha1.ApprovalPolicy
	if err := kube.Get(ctx, req.NamespacedName, &policy); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var list approvalsv1alpha1.ApprovalRequestList
	if err := kube.List(ctx, &list); err != nil {
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	var total, pending, breached int
	for _, item := range list.Items {
		if item.Spec.PolicyRef != policy.Name {
			continue
		}
		total++
		state := item.Spec.State
		if state == "" {
			state = approvalsv1alpha1.StatePending
		}
		if state == approvalsv1alpha1.StatePending {
			pending++
			if approvals.IsSLABreached(state, item.Spec.DueAt, now) {
				breached++
			}
		}
	}

	newStatus := approvalsv1alpha1.ApprovalPolicyStatus{
		RequestCount:       total,
		PendingCount:       pending,
		BreachedCount:      breached,
		ObservedGeneration: policy.Generation,
		Conditions:         append([]metav1.Condition{}, policy.Status.Conditions...),
	}
	meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
		Type:               approvalsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            fmt.Sprintf("%d stages, %d requests (%d pending, %d breached).", len(policy.Spec.Stages), total, pending, breached),
		ObservedGeneration: policy.Generation,
	})

	if !reflect.DeepEqual(policy.Status, newStatus) {
		policy.Status = newStatus
		if err := kube.Status().Update(ctx, &policy); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}
