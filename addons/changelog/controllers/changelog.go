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

// Package controllers holds the changelog add-on's reconcilers.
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
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	changelogv1alpha1 "github.com/railgrid/addon-samples/addons/changelog/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/changelog/changelog"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds a ReleaseNote until its reactions and views are deleted from Postgres.
const Finalizer = "changelog.samples.railgrid.ai/engagement"

// ReleaseNoteReconciler manages the engagement finalizer and rolls up
// viewCount / reactionCount into each ReleaseNote's status.
type ReleaseNoteReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupReleaseNotes registers ReleaseNoteReconciler on mgr.
func SetupReleaseNotes(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("releasenote").
			For(&changelogv1alpha1.ReleaseNote{}).
			Complete(&ReleaseNoteReconciler{manager: mgr, db: db})
	}
}

// Reconcile cleans up engagement rows on deletion and updates status metrics.
func (r *ReleaseNoteReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var rn changelogv1alpha1.ReleaseNote
	if err := kube.Get(ctx, req.NamespacedName, &rn); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !rn.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&rn, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := changelog.DeleteReleaseRows(ctx, ws, string(rn.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&rn, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &rn)
	}
	if controllerutil.AddFinalizer(&rn, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &rn)
	}

	views, err := changelog.CountViewsForRelease(ctx, ws, string(rn.UID))
	if err != nil {
		_ = setReleaseStatus(ctx, kube, &rn, rn.Status.ViewCount, rn.Status.ReactionCount, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read engagement counts; retrying.")
		return ctrl.Result{}, err
	}
	_, reactions, err := changelog.ListReactionsForRelease(ctx, ws, string(rn.UID), "")
	if err != nil {
		_ = setReleaseStatus(ctx, kube, &rn, views, rn.Status.ReactionCount, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read reaction counts; retrying.")
		return ctrl.Result{}, err
	}

	ready := meta.FindStatusCondition(rn.Status.Conditions, changelogv1alpha1.ConditionReady)
	if rn.Status.ObservedGeneration == rn.Generation &&
		rn.Status.ViewCount == views &&
		rn.Status.ReactionCount == reactions &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}
	msg := fmt.Sprintf("%d views, %d reactions recorded.", views, reactions)
	return ctrl.Result{}, setReleaseStatus(ctx, kube, &rn, views, reactions, metav1.ConditionTrue, "Reconciled", msg)
}

func setReleaseStatus(ctx context.Context, kube client.Client, rn *changelogv1alpha1.ReleaseNote, views, reactions int64, status metav1.ConditionStatus, reason, message string) error {
	rn.Status.ViewCount = views
	rn.Status.ReactionCount = reactions
	if status == metav1.ConditionTrue {
		rn.Status.ObservedGeneration = rn.Generation
	}
	meta.SetStatusCondition(&rn.Status.Conditions, metav1.Condition{
		Type:               changelogv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: rn.Generation,
	})
	return kube.Status().Update(ctx, rn)
}

// ProductAreaReconciler aggregates releaseCount, publishedCount, and subscriberCount
// for each ProductArea whenever areas or release notes change.
type ProductAreaReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupProductAreas registers ProductAreaReconciler on mgr.
func SetupProductAreas(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("productarea").
			For(&changelogv1alpha1.ProductArea{}).
			Watches(&changelogv1alpha1.ReleaseNote{}, mchandler.EnqueueRequestsFromMapFunc(
				func(_ context.Context, obj client.Object) []reconcile.Request {
					rn, ok := obj.(*changelogv1alpha1.ReleaseNote)
					if !ok || rn.Spec.ProductAreaRef == "" {
						return nil
					}
					return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: rn.Spec.ProductAreaRef}}}
				},
			)).
			Complete(&ProductAreaReconciler{manager: mgr, db: db})
	}
}

// Reconcile computes release and subscriber counts for one ProductArea.
func (r *ProductAreaReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var area changelogv1alpha1.ProductArea
	if err := kube.Get(ctx, req.NamespacedName, &area); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var list changelogv1alpha1.ReleaseNoteList
	if err := kube.List(ctx, &list); err != nil {
		return ctrl.Result{}, err
	}
	var releaseCount, publishedCount int64
	for i := range list.Items {
		rn := &list.Items[i]
		if !rn.DeletionTimestamp.IsZero() || rn.Spec.ProductAreaRef != area.Name {
			continue
		}
		releaseCount++
		if rn.Spec.State == changelogv1alpha1.StatePublished {
			publishedCount++
		}
	}

	_, wildcardCount, byArea, err := changelog.CountSubscribersByArea(ctx, ws)
	if err != nil {
		_ = setAreaStatus(ctx, kube, &area, releaseCount, publishedCount, area.Status.SubscriberCount, metav1.ConditionFalse, "DatabaseUnavailable", "Could not count subscribers; retrying.")
		return ctrl.Result{}, err
	}
	subscriberCount := byArea[area.Name] + wildcardCount

	ready := meta.FindStatusCondition(area.Status.Conditions, changelogv1alpha1.ConditionReady)
	if area.Status.ObservedGeneration == area.Generation &&
		area.Status.ReleaseCount == releaseCount &&
		area.Status.PublishedCount == publishedCount &&
		area.Status.SubscriberCount == subscriberCount &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}
	msg := fmt.Sprintf("%d releases (%d published), %d subscribers.", releaseCount, publishedCount, subscriberCount)
	return ctrl.Result{}, setAreaStatus(ctx, kube, &area, releaseCount, publishedCount, subscriberCount, metav1.ConditionTrue, "Reconciled", msg)
}

func setAreaStatus(ctx context.Context, kube client.Client, area *changelogv1alpha1.ProductArea, releaseCount, publishedCount, subscriberCount int64, status metav1.ConditionStatus, reason, message string) error {
	area.Status.ReleaseCount = releaseCount
	area.Status.PublishedCount = publishedCount
	area.Status.SubscriberCount = subscriberCount
	if status == metav1.ConditionTrue {
		area.Status.ObservedGeneration = area.Generation
	}
	meta.SetStatusCondition(&area.Status.Conditions, metav1.Condition{
		Type:               changelogv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: area.Generation,
	})
	return kube.Status().Update(ctx, area)
}
