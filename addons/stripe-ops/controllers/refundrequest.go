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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	stripeopsv1alpha1 "github.com/railgrid/addon-samples/addons/stripe-ops/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/stripe-ops/audit"
	"github.com/railgrid/addon-samples/addons/stripe-ops/refunds"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// AuditFinalizer holds a RefundRequest until its Postgres audit rows are deleted.
const AuditFinalizer = "stripeops.samples.railgrid.ai/audit-events"

// RefundRequestReconciler initializes RefundRequest status and cleans up
// Postgres audit events when the RefundRequest is deleted.
type RefundRequestReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupRefundRequests registers the RefundRequest reconciler on mgr.
func SetupRefundRequests(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("refundrequest").
			For(&stripeopsv1alpha1.RefundRequest{}).
			Complete(&RefundRequestReconciler{manager: mgr, db: db})
	}
}

// Reconcile maintains a RefundRequest's initial phase, Ready condition, and
// finalizer-guarded Postgres audit timeline cleanup.
func (r *RefundRequestReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	client := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var rr stripeopsv1alpha1.RefundRequest
	if err := client.Get(ctx, req.NamespacedName, &rr); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !rr.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&rr, AuditFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := audit.Delete(ctx, ws, string(rr.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&rr, AuditFinalizer)
		return ctrl.Result{}, client.Update(ctx, &rr)
	}

	if controllerutil.AddFinalizer(&rr, AuditFinalizer) {
		return ctrl.Result{}, client.Update(ctx, &rr)
	}

	phase := rr.EffectivePhase()
	if rr.Status.Phase == "" {
		events, err := audit.List(ctx, ws, string(rr.UID))
		if err != nil {
			return ctrl.Result{}, err
		}
		if len(events) == 0 {
			detail := fmt.Sprintf("Refund request created for charge %s (%d cents, reason: %s, customer: %s).",
				rr.Spec.ChargeID, rr.Spec.AmountCents, rr.Spec.Reason, rr.Spec.CustomerEmail)
			if _, err := audit.Append(ctx, ws, string(rr.UID), audit.EventRequested, "system", detail); err != nil {
				return ctrl.Result{}, err
			}
		}
	}

	ready := metav1.Condition{
		Type:               refunds.ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             phase,
		Message:            "Awaiting human approval via approve-and-issue or reject.",
		ObservedGeneration: rr.Generation,
	}
	switch phase {
	case stripeopsv1alpha1.PhaseIssued:
		ready.Status = metav1.ConditionTrue
		ready.Message = fmt.Sprintf("Issued refund %s.", rr.Status.StripeRefundID)
	case stripeopsv1alpha1.PhaseRejected:
		ready.Message = rr.Status.LastError
		if ready.Message == "" {
			ready.Message = "Refund request rejected."
		}
	case stripeopsv1alpha1.PhaseFailed:
		ready.Message = rr.Status.LastError
		if ready.Message == "" {
			ready.Message = "Refund issuance failed."
		}
	}

	curReady := meta.FindStatusCondition(rr.Status.Conditions, refunds.ConditionReady)
	if rr.Status.Phase == phase &&
		rr.Status.ObservedGeneration == rr.Generation &&
		conditionMatches(curReady, ready) {
		return ctrl.Result{}, nil
	}

	rr.Status.Phase = phase
	rr.Status.ObservedGeneration = rr.Generation
	meta.SetStatusCondition(&rr.Status.Conditions, ready)
	return ctrl.Result{}, client.Status().Update(ctx, &rr)
}
