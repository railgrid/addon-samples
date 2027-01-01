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

// CategoryFinalizer tracks cleanup on AssetCategory deletion.
const CategoryFinalizer = "assets.samples.railgrid.ai/category"

// AssetCategoryReconciler aggregates asset counts, book values, and monthly
// SaaS costs for each AssetCategory.
type AssetCategoryReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupAssetCategories registers the AssetCategory reconciler on mgr with a
// cluster-aware watch on Asset so category totals stay up to date.
func SetupAssetCategories(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("asset-category").
			For(&assetsv1alpha1.AssetCategory{}).
			Watches(&assetsv1alpha1.Asset{}, func(clusterName multicluster.ClusterName, cl cluster.Cluster) mchandler.EventHandler {
				return handler.TypedEnqueueRequestsFromMapFunc(func(ctx context.Context, _ client.Object) []mcreconcile.Request {
					var cats assetsv1alpha1.AssetCategoryList
					if err := cl.GetClient().List(ctx, &cats); err != nil {
						return nil
					}
					reqs := make([]mcreconcile.Request, 0, len(cats.Items))
					for _, c := range cats.Items {
						reqs = append(reqs, mcreconcile.Request{
							ClusterName: clusterName,
							Request:     ctrl.Request{NamespacedName: types.NamespacedName{Name: c.Name}},
						})
					}
					return reqs
				})
			}).
			Complete(&AssetCategoryReconciler{manager: mgr, db: db})
	}
}

// Reconcile aggregates matching Asset objects into AssetCategory.Status.
func (r *AssetCategoryReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var cat assetsv1alpha1.AssetCategory
	if err := kube.Get(ctx, req.NamespacedName, &cat); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !cat.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&cat, CategoryFinalizer) {
			return ctrl.Result{}, nil
		}
		controllerutil.RemoveFinalizer(&cat, CategoryFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &cat)
	}
	if controllerutil.AddFinalizer(&cat, CategoryFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &cat)
	}

	var list assetsv1alpha1.AssetList
	if err := kube.List(ctx, &list); err != nil {
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	var assetCount, assignedCount int32
	var totalValueCents, monthlyCostCents int64
	for _, a := range list.Items {
		if !a.DeletionTimestamp.IsZero() || a.Spec.CategoryRef != cat.Name {
			continue
		}
		assetCount++
		if a.Spec.State == assetsv1alpha1.AssetStateAssigned {
			assignedCount++
		}
		totalValueCents += assets.BookValueCents(a.Spec.PurchasePriceCents, a.Spec.PurchaseDate, cat.Spec.DepreciationMonths, now)
		monthlyCostCents += a.Spec.MonthlyCostCents
	}

	ready := meta.FindStatusCondition(cat.Status.Conditions, assetsv1alpha1.ConditionReady)
	unchanged := cat.Status.ObservedGeneration == cat.Generation &&
		cat.Status.AssetCount == assetCount &&
		cat.Status.AssignedCount == assignedCount &&
		cat.Status.TotalValueCents == totalValueCents &&
		cat.Status.MonthlyCostCents == monthlyCostCents &&
		ready != nil && ready.Status == metav1.ConditionTrue

	if unchanged {
		return ctrl.Result{}, nil
	}

	cat.Status.ObservedGeneration = cat.Generation
	cat.Status.AssetCount = assetCount
	cat.Status.AssignedCount = assignedCount
	cat.Status.TotalValueCents = totalValueCents
	cat.Status.MonthlyCostCents = monthlyCostCents
	meta.SetStatusCondition(&cat.Status.Conditions, metav1.Condition{
		Type:               assetsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d asset(s), %d assigned.", assetCount, assignedCount),
		ObservedGeneration: cat.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &cat)
}
