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

// Package controllers holds the wiki add-on's reconcilers for DocPage and
// Space across every workspace that binds the add-on.
package controllers

import (
	"context"
	"fmt"
	"strings"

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

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	wikiv1alpha1 "github.com/railgrid/addon-samples/addons/wiki/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/wiki/wiki"
)

// Finalizer holds a DocPage until its immutable revisions and view events are
// deleted from PostgreSQL.
const Finalizer = "wiki.samples.railgrid.ai/revisions"

// DocPageReconciler manages the DocPage finalizer, seeds initial v1 revisions
// when needed, and mirrors PostgreSQL revision/view metrics into status.
type DocPageReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupDocPages registers the DocPage reconciler on mgr.
func SetupDocPages(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("docpage").
			For(&wikiv1alpha1.DocPage{}).
			Complete(&DocPageReconciler{manager: mgr, db: db})
	}
}

// Reconcile ensures a DocPage's finalizer, initial revision, and status match
// PostgreSQL state.
func (r *DocPageReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var page wikiv1alpha1.DocPage
	if err := kube.Get(ctx, req.NamespacedName, &page); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !page.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&page, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := wiki.DeletePageRows(ctx, rows, string(page.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&page, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &page)
	}
	if controllerutil.AddFinalizer(&page, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &page)
	}

	stats, err := wiki.GetPageStats(ctx, rows, string(page.UID))
	if err != nil {
		_ = setDocPageCondition(ctx, kube, &page, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read revision metrics from the database; retrying.")
		return ctrl.Result{}, err
	}

	// Seed revision v1 if the page has content and no revisions recorded yet.
	if stats.RevisionCount == 0 && (strings.TrimSpace(page.Spec.BodyMarkdown) != "" || strings.TrimSpace(page.Spec.Title) != "") {
		editor := strings.TrimSpace(page.Spec.Author)
		if editor == "" {
			editor = "system"
		}
		if _, err := wiki.CreateRevision(ctx, rows, wiki.CreateRevisionInput{
			PageUID:      string(page.UID),
			PageName:     page.Name,
			SpaceRef:     page.Spec.SpaceRef,
			Title:        page.Spec.Title,
			BodyMarkdown: page.Spec.BodyMarkdown,
			Summary:      page.Spec.Summary,
			ChangeNote:   "Initial revision",
			Editor:       editor,
		}); err != nil {
			_ = setDocPageCondition(ctx, kube, &page, metav1.ConditionFalse, "DatabaseUnavailable", "Could not seed initial revision; retrying.")
			return ctrl.Result{}, err
		}
		stats, err = wiki.GetPageStats(ctx, rows, string(page.UID))
		if err != nil {
			return ctrl.Result{}, err
		}
	}

	var lastEditedAt *metav1.Time
	if stats.LastEditedAt != nil {
		t := metav1.NewTime(*stats.LastEditedAt)
		lastEditedAt = &t
	}

	ready := meta.FindStatusCondition(page.Status.Conditions, wikiv1alpha1.ConditionReady)
	unchanged := page.Status.ObservedGeneration == page.Generation &&
		page.Status.RevisionCount == stats.RevisionCount &&
		page.Status.CurrentVersion == stats.CurrentVersion &&
		page.Status.ViewCount == stats.ViewCount &&
		page.Status.LastEditedBy == stats.LastEditedBy &&
		timesEqual(page.Status.LastEditedAt, lastEditedAt) &&
		ready != nil && ready.Status == metav1.ConditionTrue &&
		ready.ObservedGeneration == page.Generation
	if unchanged {
		return ctrl.Result{}, nil
	}

	page.Status.ObservedGeneration = page.Generation
	page.Status.RevisionCount = stats.RevisionCount
	page.Status.CurrentVersion = stats.CurrentVersion
	page.Status.ViewCount = stats.ViewCount
	page.Status.LastEditedBy = stats.LastEditedBy
	page.Status.LastEditedAt = lastEditedAt
	meta.SetStatusCondition(&page.Status.Conditions, metav1.Condition{
		Type:               wikiv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("v%d (%d revisions, %d views).", stats.CurrentVersion, stats.RevisionCount, stats.ViewCount),
		ObservedGeneration: page.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &page)
}

func setDocPageCondition(ctx context.Context, kube client.Client, page *wikiv1alpha1.DocPage, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&page.Status.Conditions, metav1.Condition{
		Type:               wikiv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: page.Generation,
	})
	return kube.Status().Update(ctx, page)
}

// SpaceReconciler aggregates page counts, published counts, and total views
// for each Space whenever spaces or pages change.
type SpaceReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupSpaces registers the Space reconciler on mgr, watching both Spaces and
// DocPages mapped by spec.spaceRef.
func SetupSpaces(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("space").
			For(&wikiv1alpha1.Space{}).
			Watches(&wikiv1alpha1.DocPage{}, mchandler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []ctrl.Request {
				page, ok := obj.(*wikiv1alpha1.DocPage)
				if !ok || strings.TrimSpace(page.Spec.SpaceRef) == "" {
					return nil
				}
				return []ctrl.Request{{NamespacedName: types.NamespacedName{Name: page.Spec.SpaceRef}}}
			})).
			Complete(&SpaceReconciler{manager: mgr, db: db})
	}
}

// Reconcile aggregates DocPage metrics into Space.Status.
func (r *SpaceReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var space wikiv1alpha1.Space
	if err := kube.Get(ctx, req.NamespacedName, &space); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var pages wikiv1alpha1.DocPageList
	if err := kube.List(ctx, &pages); err != nil {
		return ctrl.Result{}, err
	}

	wsStats, err := wiki.GetWorkspaceStats(ctx, rows, 1)
	if err != nil {
		meta.SetStatusCondition(&space.Status.Conditions, metav1.Condition{
			Type:               wikiv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not aggregate view counts from the database; retrying.",
			ObservedGeneration: space.Generation,
		})
		_ = kube.Status().Update(ctx, &space)
		return ctrl.Result{}, err
	}

	var pageCount, publishedCount int32
	var totalViews int64
	for _, p := range pages.Items {
		if p.Spec.SpaceRef != space.Name {
			continue
		}
		pageCount++
		if p.Spec.State == wikiv1alpha1.PageStatePublished {
			publishedCount++
		}
		if v, ok := wsStats.ViewsByPageUID[string(p.UID)]; ok {
			totalViews += v
		} else {
			totalViews += p.Status.ViewCount
		}
	}

	ready := meta.FindStatusCondition(space.Status.Conditions, wikiv1alpha1.ConditionReady)
	unchanged := space.Status.ObservedGeneration == space.Generation &&
		space.Status.PageCount == pageCount &&
		space.Status.PublishedCount == publishedCount &&
		space.Status.TotalViews == totalViews &&
		ready != nil && ready.Status == metav1.ConditionTrue &&
		ready.ObservedGeneration == space.Generation
	if unchanged {
		return ctrl.Result{}, nil
	}

	space.Status.ObservedGeneration = space.Generation
	space.Status.PageCount = pageCount
	space.Status.PublishedCount = publishedCount
	space.Status.TotalViews = totalViews
	meta.SetStatusCondition(&space.Status.Conditions, metav1.Condition{
		Type:               wikiv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Aggregated",
		Message:            fmt.Sprintf("%d pages (%d published, %d views).", pageCount, publishedCount, totalViews),
		ObservedGeneration: space.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &space)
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
