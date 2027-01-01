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

package controllers

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ReviewFinalizer holds a SecurityReview until its assessment rows are deleted.
const ReviewFinalizer = "vendors.samples.railgrid.ai/review-assessments"

// SecurityReviewReconciler ensures every SecurityReview has its default control
// checklist rows in Postgres (idempotently under advisory lock), keeps status
// rolled up, and cleans up rows on deletion.
type SecurityReviewReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupSecurityReviews registers the SecurityReview reconciler on mgr.
func SetupSecurityReviews(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("securityreview").
			For(&vendorsv1alpha1.SecurityReview{}).
			Complete(&SecurityReviewReconciler{manager: mgr, db: db})
	}
}

// Reconcile brings a SecurityReview's checklist rows and status up to date.
func (r *SecurityReviewReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var rev vendorsv1alpha1.SecurityReview
	if err := kube.Get(ctx, req.NamespacedName, &rev); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !rev.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&rev, ReviewFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := assessments.DeleteByReview(ctx, ws, string(rev.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&rev, ReviewFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &rev)
	}
	if controllerutil.AddFinalizer(&rev, ReviewFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &rev)
	}

	var vendorUID string
	var vendor vendorsv1alpha1.Vendor
	if err := kube.Get(ctx, types.NamespacedName{Name: rev.Spec.VendorRef}, &vendor); err == nil {
		vendorUID = string(vendor.UID)
	}

	rows, err := assessments.EnsureDefaultChecklist(ctx, ws, string(rev.UID), rev.Name, vendorUID, rev.Spec.VendorRef)
	if err != nil {
		meta.SetStatusCondition(&rev.Status.Conditions, metav1.Condition{
			Type:               vendorsv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not seed security review checklist in the database; retrying.",
			ObservedGeneration: rev.Generation,
		})
		_ = kube.Status().Update(ctx, &rev)
		return ctrl.Result{}, err
	}

	summary := assessments.Summarize(rows)
	ready := meta.FindStatusCondition(rev.Status.Conditions, vendorsv1alpha1.ConditionReady)
	unchanged := rev.Status.ObservedGeneration == rev.Generation &&
		rev.Status.AssessmentCount == summary.AssessmentCount &&
		rev.Status.PassedCount == summary.PassedCount &&
		rev.Status.FailedCount == summary.FailedCount &&
		rev.Status.NACount == summary.NACount &&
		rev.Status.OpenFindingsCount == summary.OpenFindingsCount &&
		rev.Status.ComplianceBps == summary.ComplianceBps &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	rev.Status.ObservedGeneration = rev.Generation
	rev.Status.AssessmentCount = summary.AssessmentCount
	rev.Status.PassedCount = summary.PassedCount
	rev.Status.FailedCount = summary.FailedCount
	rev.Status.NACount = summary.NACount
	rev.Status.OpenFindingsCount = summary.OpenFindingsCount
	rev.Status.ComplianceBps = summary.ComplianceBps
	meta.SetStatusCondition(&rev.Status.Conditions, metav1.Condition{
		Type:               vendorsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d controls (%d passed, %d failed, %d open findings).", summary.AssessmentCount, summary.PassedCount, summary.FailedCount, summary.OpenFindingsCount),
		ObservedGeneration: rev.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &rev)
}
