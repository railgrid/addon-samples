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

// Package controllers holds the assets add-on's reconcilers.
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
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	assetsv1alpha1 "github.com/railgrid/addon-samples/addons/assets/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/assets/assets"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// AssetFinalizer holds an Asset until its assignment and maintenance rows are
// deleted from Postgres.
const AssetFinalizer = "assets.samples.railgrid.ai/data"

// AssetReconciler reconciles Asset status (seat usage, counts, straight-line
// book value, warranty flags) and cleans up Postgres rows on deletion.
type AssetReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupAssets registers the Asset reconciler on mgr with a cluster-aware watch
// on AssetCategory so depreciation policy updates re-reconcile referencing assets.
func SetupAssets(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("asset").
			For(&assetsv1alpha1.Asset{}).
			Watches(&assetsv1alpha1.AssetCategory{}, func(clusterName multicluster.ClusterName, cl cluster.Cluster) mchandler.EventHandler {
				return handler.TypedEnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []mcreconcile.Request {
					var list assetsv1alpha1.AssetList
					if err := cl.GetClient().List(ctx, &list); err != nil {
						return nil
					}
					var reqs []mcreconcile.Request
					for _, item := range list.Items {
						if item.Spec.CategoryRef == obj.GetName() {
							reqs = append(reqs, mcreconcile.Request{
								ClusterName: clusterName,
								Request:     ctrl.Request{NamespacedName: types.NamespacedName{Name: item.Name}},
							})
						}
					}
					return reqs
				})
			}).
			Complete(&AssetReconciler{manager: mgr, db: db})
	}
}

// Reconcile brings an Asset's status up to date and cleans up Postgres rows on delete.
func (r *AssetReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var asset assetsv1alpha1.Asset
	if err := kube.Get(ctx, req.NamespacedName, &asset); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !asset.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&asset, AssetFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := assets.DeleteAssetData(ctx, rows, string(asset.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&asset, AssetFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &asset)
	}

	if controllerutil.AddFinalizer(&asset, AssetFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &asset)
	}

	var depMonths int32
	if asset.Spec.CategoryRef != "" {
		var cat assetsv1alpha1.AssetCategory
		if err := kube.Get(ctx, types.NamespacedName{Name: asset.Spec.CategoryRef}, &cat); err == nil {
			depMonths = cat.Spec.DepreciationMonths
		} else if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
	}

	counts, err := assets.GetAssetCounts(ctx, rows, string(asset.UID))
	if err != nil {
		_ = updateAssetCondition(ctx, kube, &asset, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read asset ledger from Postgres; retrying.")
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	bookValue := assets.BookValueCents(asset.Spec.PurchasePriceCents, asset.Spec.PurchaseDate, depMonths, now)
	expSoon, expired, _, _ := assets.WarrantyStatus(asset.Spec.WarrantyExpiresAt, now)

	ready := meta.FindStatusCondition(asset.Status.Conditions, assetsv1alpha1.ConditionReady)
	unchanged := asset.Status.ObservedGeneration == asset.Generation &&
		asset.Status.SeatsUsed == counts.SeatsUsed &&
		asset.Status.AssignmentCount == counts.AssignmentCount &&
		asset.Status.MaintenanceCount == counts.MaintenanceCount &&
		asset.Status.BookValueCents == bookValue &&
		asset.Status.WarrantyExpiringSoon == expSoon &&
		asset.Status.WarrantyExpired == expired &&
		ready != nil && ready.Status == metav1.ConditionTrue

	if unchanged {
		return ctrl.Result{}, nil
	}

	asset.Status.ObservedGeneration = asset.Generation
	asset.Status.SeatsUsed = counts.SeatsUsed
	asset.Status.AssignmentCount = counts.AssignmentCount
	asset.Status.MaintenanceCount = counts.MaintenanceCount
	asset.Status.BookValueCents = bookValue
	asset.Status.WarrantyExpiringSoon = expSoon
	asset.Status.WarrantyExpired = expired

	totalSeats := asset.Spec.TotalSeats
	if totalSeats <= 0 {
		totalSeats = 1
	}
	msg := fmt.Sprintf("%d/%d seats used, %d maintenance event(s).", counts.SeatsUsed, totalSeats, counts.MaintenanceCount)
	meta.SetStatusCondition(&asset.Status.Conditions, metav1.Condition{
		Type:               assetsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            msg,
		ObservedGeneration: asset.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &asset)
}

func updateAssetCondition(ctx context.Context, kube client.Client, asset *assetsv1alpha1.Asset, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&asset.Status.Conditions, metav1.Condition{
		Type:               assetsv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: asset.Generation,
	})
	return kube.Status().Update(ctx, asset)
}
