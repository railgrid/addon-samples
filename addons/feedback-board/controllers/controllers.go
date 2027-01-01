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

// Package controllers holds the watch-driven multicluster reconcilers for
// FeedbackBoard, FeatureRequest, and ChangelogEntry.
package controllers

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/feedback-board/feedback"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds a deleted FeatureRequest until its votes and comments are
// removed from Postgres.
const Finalizer = "feedback.samples.railgrid.ai/data"

// SetupBoards registers the FeedbackBoard reconciler, watching FeatureRequests
// in the same cluster (preserving clusterName via mchandler.ForCluster).
func SetupBoards(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("feedback-board").
			For(&feedbackv1alpha1.FeedbackBoard{}).
			Watches(&feedbackv1alpha1.FeatureRequest{}, requestsToBoards).
			Complete(&BoardReconciler{manager: mgr, db: db})
	}
}

func requestsToBoards(clusterName multicluster.ClusterName, cl cluster.Cluster) mchandler.EventHandler {
	return mchandler.ForCluster(handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
		req, ok := obj.(*feedbackv1alpha1.FeatureRequest)
		if !ok {
			return nil
		}
		var boards feedbackv1alpha1.FeedbackBoardList
		if err := cl.GetClient().List(ctx, &boards); err != nil {
			klog.FromContext(ctx).Error(err, "listing feedback boards to enqueue", "cluster", clusterName, "request", req.Name)
			return nil
		}
		seen := map[string]bool{}
		var out []reconcile.Request
		if req.Spec.BoardRef != "" {
			seen[req.Spec.BoardRef] = true
			out = append(out, reconcile.Request{NamespacedName: types.NamespacedName{Name: req.Spec.BoardRef}})
		}
		// Enqueue remaining boards when a request may have moved between boards.
		for i := range boards.Items {
			name := boards.Items[i].Name
			if !seen[name] {
				out = append(out, reconcile.Request{NamespacedName: types.NamespacedName{Name: name}})
			}
		}
		return out
	}), clusterName)
}

// BoardReconciler aggregates requestCount, totalVotes, and totalImpactCents
// into each FeedbackBoard's status.
type BoardReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

func (r *BoardReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var board feedbackv1alpha1.FeedbackBoard
	if err := kube.Get(ctx, req.NamespacedName, &board); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !board.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	var list feedbackv1alpha1.FeatureRequestList
	if err := kube.List(ctx, &list); err != nil {
		return ctrl.Result{}, err
	}
	stats, err := feedback.StatsByRequest(ctx, rows)
	if err != nil {
		_ = setBoardCondition(ctx, kube, &board, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read vote totals from database; retrying.")
		return ctrl.Result{}, err
	}

	bs := feedback.ComputeBoardStats(board.Name, list.Items, stats)
	ready := meta.FindStatusCondition(board.Status.Conditions, feedbackv1alpha1.ConditionReady)
	if board.Status.ObservedGeneration == board.Generation &&
		board.Status.RequestCount == bs.RequestCount &&
		board.Status.TotalVotes == bs.TotalVotes &&
		board.Status.TotalImpactCents == bs.TotalImpactCents &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	board.Status.RequestCount = bs.RequestCount
	board.Status.TotalVotes = bs.TotalVotes
	board.Status.TotalImpactCents = bs.TotalImpactCents
	board.Status.ObservedGeneration = board.Generation
	msg := fmt.Sprintf("%d requests, %d votes, $%.0f ARR impact.", bs.RequestCount, bs.TotalVotes, float64(bs.TotalImpactCents)/100.0)
	meta.SetStatusCondition(&board.Status.Conditions, metav1.Condition{
		Type:               feedbackv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            msg,
		ObservedGeneration: board.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &board)
}

func setBoardCondition(ctx context.Context, kube client.Client, board *feedbackv1alpha1.FeedbackBoard, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&board.Status.Conditions, metav1.Condition{
		Type:               feedbackv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: board.Generation,
	})
	return kube.Status().Update(ctx, board)
}

// SetupRequests registers the FeatureRequest reconciler.
func SetupRequests(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("feature-request").
			For(&feedbackv1alpha1.FeatureRequest{}).
			Complete(&RequestReconciler{manager: mgr, db: db})
	}
}

// RequestReconciler manages the data finalizer and syncs vote/comment/ARR
// status and priorityScore from Postgres.
type RequestReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

func (r *RequestReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var fr feedbackv1alpha1.FeatureRequest
	if err := kube.Get(ctx, req.NamespacedName, &fr); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !fr.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&fr, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := feedback.DeleteRequestData(ctx, rows, string(fr.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&fr, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &fr)
	}
	if controllerutil.AddFinalizer(&fr, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &fr)
	}

	st, err := feedback.StatsForRequest(ctx, rows, string(fr.UID))
	if err != nil {
		meta.SetStatusCondition(&fr.Status.Conditions, metav1.Condition{
			Type:               feedbackv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not read request votes and comments; retrying.",
			ObservedGeneration: fr.Generation,
		})
		_ = kube.Status().Update(ctx, &fr)
		return ctrl.Result{}, err
	}

	score := feedback.FormatPriorityScore(st.VoteCount, st.ImpactARRCents)
	ready := meta.FindStatusCondition(fr.Status.Conditions, feedbackv1alpha1.ConditionReady)
	if fr.Status.ObservedGeneration == fr.Generation &&
		fr.Status.VoteCount == st.VoteCount &&
		fr.Status.CommentCount == st.CommentCount &&
		fr.Status.ImpactARRCents == st.ImpactARRCents &&
		fr.Status.PriorityScore == score &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	fr.Status.VoteCount = st.VoteCount
	fr.Status.CommentCount = st.CommentCount
	fr.Status.ImpactARRCents = st.ImpactARRCents
	fr.Status.PriorityScore = score
	fr.Status.ObservedGeneration = fr.Generation
	meta.SetStatusCondition(&fr.Status.Conditions, metav1.Condition{
		Type:               feedbackv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d votes, %d comments, priority %s.", st.VoteCount, st.CommentCount, score),
		ObservedGeneration: fr.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &fr)
}

// SetupChangelog registers the ChangelogEntry reconciler.
func SetupChangelog() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("changelog-entry").
			For(&feedbackv1alpha1.ChangelogEntry{}).
			Complete(&ChangelogReconciler{manager: mgr})
	}
}

// ChangelogReconciler validates ChangelogEntry objects and maintains their Ready condition.
type ChangelogReconciler struct {
	manager mcmanager.Manager
}

func (r *ChangelogReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()

	var entry feedbackv1alpha1.ChangelogEntry
	if err := kube.Get(ctx, req.NamespacedName, &entry); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !entry.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	ready := meta.FindStatusCondition(entry.Status.Conditions, feedbackv1alpha1.ConditionReady)
	if entry.Status.ObservedGeneration == entry.Generation && ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	cat := feedback.NormalizeChangelogCategory(entry.Spec.Category)
	if err := feedback.ValidateChangelogCategory(cat); err != nil {
		meta.SetStatusCondition(&entry.Status.Conditions, metav1.Condition{
			Type:               feedbackv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "InvalidCategory",
			Message:            err.Error(),
			ObservedGeneration: entry.Generation,
		})
		return ctrl.Result{}, kube.Status().Update(ctx, &entry)
	}

	entry.Status.ObservedGeneration = entry.Generation
	meta.SetStatusCondition(&entry.Status.Conditions, metav1.Condition{
		Type:               feedbackv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Published",
		Message:            fmt.Sprintf("Changelog entry (%s) ready.", cat),
		ObservedGeneration: entry.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &entry)
}
