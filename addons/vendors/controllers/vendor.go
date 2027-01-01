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

// Package controllers holds the vendors add-on's reconcilers. They run over
// every workspace that bound the add-on, as the add-on.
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
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// VendorFinalizer holds a Vendor until its derived assessment rows are cleaned up.
const VendorFinalizer = "vendors.samples.railgrid.ai/assessments"

// VendorReconciler maintains Vendor status (riskScore, expiry flags, review and
// open findings counts) and removes Postgres rows on Vendor deletion.
type VendorReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupVendors registers the Vendor reconciler on mgr.
func SetupVendors(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("vendor").
			For(&vendorsv1alpha1.Vendor{}).
			Watches(&vendorsv1alpha1.SecurityReview{}, mchandler.EnqueueRequestsFromMapFunc(
				func(_ context.Context, obj client.Object) []ctrl.Request {
					rev, ok := obj.(*vendorsv1alpha1.SecurityReview)
					if !ok || rev.Spec.VendorRef == "" {
						return nil
					}
					return []ctrl.Request{{
						NamespacedName: types.NamespacedName{Name: rev.Spec.VendorRef},
					}}
				},
			)).
			Complete(&VendorReconciler{manager: mgr, db: db})
	}
}

// Reconcile brings a Vendor's status into sync with its spec, reviews, and findings.
func (r *VendorReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var vendor vendorsv1alpha1.Vendor
	if err := kube.Get(ctx, req.NamespacedName, &vendor); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !vendor.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&vendor, VendorFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := assessments.DeleteByVendor(ctx, ws, string(vendor.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&vendor, VendorFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &vendor)
	}
	if controllerutil.AddFinalizer(&vendor, VendorFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &vendor)
	}

	var reviewList vendorsv1alpha1.SecurityReviewList
	if err := kube.List(ctx, &reviewList); err != nil {
		return ctrl.Result{}, err
	}
	var reviewCount int32
	for _, rev := range reviewList.Items {
		if rev.Spec.VendorRef == vendor.Name && rev.DeletionTimestamp.IsZero() {
			reviewCount++
		}
	}

	rows, err := assessments.ListByVendor(ctx, ws, string(vendor.UID))
	if err != nil {
		meta.SetStatusCondition(&vendor.Status.Conditions, metav1.Condition{
			Type:               vendorsv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not read vendor assessments from the database; retrying.",
			ObservedGeneration: vendor.Generation,
		})
		_ = kube.Status().Update(ctx, &vendor)
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	expiry := assessments.ComputeExpiryStatus(&vendor.Spec, now)
	risk := assessments.ComputeRiskScore(&vendor, rows, now)
	var openFindings int32
	for _, a := range rows {
		if a.Result == "fail" && a.RemediationStatus == "open" {
			openFindings++
		}
	}

	ready := meta.FindStatusCondition(vendor.Status.Conditions, vendorsv1alpha1.ConditionReady)
	unchanged := vendor.Status.ObservedGeneration == vendor.Generation &&
		vendor.Status.RiskScore == risk.Total &&
		vendor.Status.ReviewCount == reviewCount &&
		vendor.Status.OpenFindingsCount == openFindings &&
		vendor.Status.SOC2ExpiringSoon == expiry.SOC2ExpiringSoon &&
		vendor.Status.SOC2Expired == expiry.SOC2Expired &&
		vendor.Status.RenewalSoon == expiry.RenewalSoon &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	vendor.Status.ObservedGeneration = vendor.Generation
	vendor.Status.RiskScore = risk.Total
	vendor.Status.ReviewCount = reviewCount
	vendor.Status.OpenFindingsCount = openFindings
	vendor.Status.SOC2ExpiringSoon = expiry.SOC2ExpiringSoon
	vendor.Status.SOC2Expired = expiry.SOC2Expired
	vendor.Status.RenewalSoon = expiry.RenewalSoon
	meta.SetStatusCondition(&vendor.Status.Conditions, metav1.Condition{
		Type:               vendorsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("Risk score %d (%s), %d reviews, %d open findings.", risk.Total, risk.Tier, reviewCount, openFindings),
		ObservedGeneration: vendor.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &vendor)
}
