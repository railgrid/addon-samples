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

// Package controllers holds the market-radar add-on's reconcilers. They run
// over every workspace that bound the add-on, as the add-on.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	radarv1alpha1 "github.com/railgrid/addon-samples/addons/market-radar/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/market-radar/radar"
)

// Finalizer holds a WatchSource until its radar_items rows are deleted from
// the database. kcp deletes every WatchSource when a workspace unbinds the
// add-on or is deleted, and waits for this finalizer.
const Finalizer = "radar.samples.railgrid.ai/radar-items"

const maxErrorBackoff = 5 * time.Minute

// WatchSourceReconciler polls due WatchSources using RequeueAfter (no
// goroutine loops or tickers), upserts discovered items into the
// workspace-scoped Postgres database, and writes status back to the object.
type WatchSourceReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
	fetcher *radar.Fetcher
	now     func() time.Time
}

// SetupWatchSources registers the WatchSource reconciler on mgr.
func SetupWatchSources(db *database.DB, fetcher *radar.Fetcher) func(mcmanager.Manager) error {
	if fetcher == nil {
		fetcher = radar.NewFetcher()
	}
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("watchsource").
			For(&radarv1alpha1.WatchSource{}).
			Complete(&WatchSourceReconciler{
				manager: mgr,
				db:      db,
				fetcher: fetcher,
				now:     time.Now,
			})
	}
}

// Reconcile brings one WatchSource's radar_items rows and status up to date.
func (r *WatchSourceReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var src radarv1alpha1.WatchSource
	if err := kube.Get(ctx, req.NamespacedName, &src); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !src.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&src, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := radar.DeleteBySource(ctx, rows, string(src.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&src, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &src)
	}
	if controllerutil.AddFinalizer(&src, Finalizer) {
		// Re-enter via the watch event triggered by adding the finalizer.
		return ctrl.Result{}, kube.Update(ctx, &src)
	}

	now := r.now().UTC()
	interval := radar.PollInterval(&src)
	ready := meta.FindStatusCondition(src.Status.Conditions, radarv1alpha1.ConditionReady)
	due := src.Status.LastPolledAt == nil ||
		src.Status.ObservedGeneration != src.Generation ||
		ready == nil ||
		now.Sub(src.Status.LastPolledAt.Time) >= interval

	if !due {
		remaining := interval - now.Sub(src.Status.LastPolledAt.Time)
		if remaining < time.Second {
			remaining = time.Second
		}
		return ctrl.Result{RequeueAfter: remaining}, nil
	}

	res, err := radar.PollSource(ctx, rows, r.fetcher, &src, now)
	if err != nil {
		backoff := maxErrorBackoff
		if interval < backoff {
			backoff = interval
		}
		src.Status.LastError = err.Error()
		src.Status.ObservedGeneration = src.Generation
		_ = setReadyStatus(ctx, kube, &src, metav1.ConditionFalse, "PollFailed", err.Error())
		return ctrl.Result{RequeueAfter: backoff}, nil
	}

	polledAt := metav1.NewTime(res.LastPolledAt)
	src.Status.LastPolledAt = &polledAt
	src.Status.LastItemCount = res.TotalItems
	src.Status.ContentHash = res.ContentHash
	src.Status.LastError = ""
	src.Status.ObservedGeneration = src.Generation
	message := fmt.Sprintf("Polled successfully: %d total items (%d new).", res.TotalItems, res.NewItems)
	if err := setReadyStatus(ctx, kube, &src, metav1.ConditionTrue, "Polled", message); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: interval}, nil
}

func setReadyStatus(
	ctx context.Context,
	kube client.Client,
	src *radarv1alpha1.WatchSource,
	status metav1.ConditionStatus,
	reason, message string,
) error {
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               radarv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: src.Generation,
	})
	return kube.Status().Update(ctx, src)
}
