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

// Package controllers holds the go-links add-on's reconcilers.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	golinksv1alpha1 "github.com/railgrid/addon-samples/addons/go-links/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/go-links/golinks"
)

// Finalizer holds a ShortLink until its click events are deleted from Postgres.
const Finalizer = "golinks.samples.railgrid.ai/clicks"

// ShortLinkReconciler manages click row cleanup via finalizer and keeps each
// ShortLink's status counters and Ready condition in sync with Postgres.
type ShortLinkReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupShortLinks registers the ShortLink reconciler on mgr.
func SetupShortLinks(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("shortlink").
			For(&golinksv1alpha1.ShortLink{}).
			Complete(&ShortLinkReconciler{manager: mgr, db: db})
	}
}

func (r *ShortLinkReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var link golinksv1alpha1.ShortLink
	if err := kube.Get(ctx, req.NamespacedName, &link); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !link.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&link, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := golinks.DeleteLinkRows(ctx, rows, string(link.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&link, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &link)
	}
	if controllerutil.AddFinalizer(&link, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &link)
	}

	now := time.Now().UTC()
	expired, _ := golinks.IsExpired(link.Spec.ExpiresAt, now)

	if _, err := golinks.NormalizeSlug(link.Spec.Slug); err != nil {
		return ctrl.Result{}, r.updateStatus(ctx, kube, &link, golinks.LinkStats{}, expired, metav1.ConditionFalse, "InvalidSlug", err.Error())
	}
	if _, err := golinks.ValidateTargetURL(link.Spec.TargetURL); err != nil {
		return ctrl.Result{}, r.updateStatus(ctx, kube, &link, golinks.LinkStats{}, expired, metav1.ConditionFalse, "InvalidTargetURL", err.Error())
	}

	stats, err := golinks.GetLinkStats(ctx, rows, string(link.UID))
	if err != nil {
		_ = r.updateStatus(ctx, kube, &link, stats, expired, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read click metrics from Postgres; retrying.")
		return ctrl.Result{}, err
	}

	reason, msg := "Active", fmt.Sprintf("go/%s active with %d click(s).", link.Spec.Slug, stats.ClickCount)
	if link.Spec.Archived {
		reason, msg = "Archived", fmt.Sprintf("go/%s is archived.", link.Spec.Slug)
	} else if expired {
		reason, msg = "Expired", fmt.Sprintf("go/%s has expired.", link.Spec.Slug)
	}

	if err := r.updateStatus(ctx, kube, &link, stats, expired, metav1.ConditionTrue, reason, msg); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

func (r *ShortLinkReconciler) updateStatus(
	ctx context.Context,
	kube client.Client,
	link *golinksv1alpha1.ShortLink,
	stats golinks.LinkStats,
	expired bool,
	condStatus metav1.ConditionStatus,
	reason, message string,
) error {
	var lastPtr *metav1.Time
	if stats.LastClickedAt != nil {
		t := metav1.NewTime(stats.LastClickedAt.UTC())
		lastPtr = &t
	}
	prev := meta.FindStatusCondition(link.Status.Conditions, golinksv1alpha1.ConditionReady)
	unchanged := link.Status.ObservedGeneration == link.Generation &&
		link.Status.ClickCount == stats.ClickCount &&
		link.Status.UniqueActors == stats.UniqueActors &&
		link.Status.Expired == expired &&
		timesEqual(link.Status.LastClickedAt, lastPtr) &&
		prev != nil && prev.Status == condStatus && prev.Reason == reason && prev.Message == message && prev.ObservedGeneration == link.Generation
	if unchanged {
		return nil
	}

	link.Status.ObservedGeneration = link.Generation
	link.Status.ClickCount = stats.ClickCount
	link.Status.UniqueActors = stats.UniqueActors
	link.Status.LastClickedAt = lastPtr
	link.Status.Expired = expired
	meta.SetStatusCondition(&link.Status.Conditions, metav1.Condition{
		Type:               golinksv1alpha1.ConditionReady,
		Status:             condStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: link.Generation,
	})
	return kube.Status().Update(ctx, link)
}

func timesEqual(a, b *metav1.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Time.Equal(b.Time)
}

// LinkCollectionReconciler aggregates linkCount, activeCount, and totalClicks
// across ShortLinks referencing each LinkCollection.
type LinkCollectionReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupLinkCollections registers the LinkCollection reconciler on mgr.
func SetupLinkCollections(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("linkcollection").
			For(&golinksv1alpha1.LinkCollection{}).
			Watches(&golinksv1alpha1.ShortLink{}, collectionRefHandler()).
			Complete(&LinkCollectionReconciler{manager: mgr, db: db})
	}
}

func collectionRefHandler() func(multicluster.ClusterName, cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
	return func(clusterName multicluster.ClusterName, _ cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
		return handler.TypedFuncs[client.Object, mcreconcile.Request]{
			CreateFunc: func(_ context.Context, e event.TypedCreateEvent[client.Object], q workqueue.TypedRateLimitingInterface[mcreconcile.Request]) {
				enqueueCollection(q, clusterName, e.Object)
			},
			UpdateFunc: func(_ context.Context, e event.TypedUpdateEvent[client.Object], q workqueue.TypedRateLimitingInterface[mcreconcile.Request]) {
				enqueueCollection(q, clusterName, e.ObjectOld)
				enqueueCollection(q, clusterName, e.ObjectNew)
			},
			DeleteFunc: func(_ context.Context, e event.TypedDeleteEvent[client.Object], q workqueue.TypedRateLimitingInterface[mcreconcile.Request]) {
				enqueueCollection(q, clusterName, e.Object)
			},
		}
	}
}

func enqueueCollection(q workqueue.TypedRateLimitingInterface[mcreconcile.Request], clusterName multicluster.ClusterName, obj client.Object) {
	link, ok := obj.(*golinksv1alpha1.ShortLink)
	if !ok || link == nil || link.Spec.CollectionRef == "" {
		return
	}
	q.Add(mcreconcile.Request{
		ClusterName: clusterName,
		Request: ctrl.Request{
			NamespacedName: types.NamespacedName{Name: link.Spec.CollectionRef},
		},
	})
}

func (r *LinkCollectionReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var col golinksv1alpha1.LinkCollection
	if err := kube.Get(ctx, req.NamespacedName, &col); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var list golinksv1alpha1.ShortLinkList
	if err := kube.List(ctx, &list); err != nil {
		return ctrl.Result{}, err
	}

	statsByLink, err := golinks.GetWorkspaceStatsByLink(ctx, rows)
	if err != nil {
		meta.SetStatusCondition(&col.Status.Conditions, metav1.Condition{
			Type:               golinksv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not aggregate collection click metrics from Postgres; retrying.",
			ObservedGeneration: col.Generation,
		})
		_ = kube.Status().Update(ctx, &col)
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	var linkCount, activeCount int32
	var totalClicks int64
	for _, link := range list.Items {
		if link.Spec.CollectionRef != col.Name {
			continue
		}
		linkCount++
		expired, _ := golinks.IsExpired(link.Spec.ExpiresAt, now)
		if !link.Spec.Archived && !expired {
			activeCount++
		}
		if st, ok := statsByLink[string(link.UID)]; ok {
			totalClicks += st.ClickCount
		} else {
			totalClicks += link.Status.ClickCount
		}
	}

	msg := fmt.Sprintf("%d link(s), %d active, %d click(s).", linkCount, activeCount, totalClicks)
	prev := meta.FindStatusCondition(col.Status.Conditions, golinksv1alpha1.ConditionReady)
	if col.Status.ObservedGeneration == col.Generation &&
		col.Status.LinkCount == linkCount &&
		col.Status.ActiveCount == activeCount &&
		col.Status.TotalClicks == totalClicks &&
		prev != nil && prev.Status == metav1.ConditionTrue && prev.Reason == "Aggregated" && prev.Message == msg && prev.ObservedGeneration == col.Generation {
		return ctrl.Result{}, nil
	}

	col.Status.ObservedGeneration = col.Generation
	col.Status.LinkCount = linkCount
	col.Status.ActiveCount = activeCount
	col.Status.TotalClicks = totalClicks
	meta.SetStatusCondition(&col.Status.Conditions, metav1.Condition{
		Type:               golinksv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Aggregated",
		Message:            msg,
		ObservedGeneration: col.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &col)
}
