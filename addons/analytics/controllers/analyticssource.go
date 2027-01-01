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

// Package controllers holds the analytics add-on's reconcilers.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	analyticsv1alpha1 "github.com/railgrid/addon-samples/addons/analytics/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/analytics/providers"
)

const (
	defaultPollInterval = 30 * time.Minute
	minPollInterval     = 5 * time.Minute
	errorBackoff        = 2 * time.Minute
)

// AnalyticsSourceReconciler validates and syncs AnalyticsSource objects via
// RequeueAfter (no goroutine loops or tickers).
type AnalyticsSourceReconciler struct {
	manager mcmanager.Manager
}

// SetupAnalyticsSources registers the AnalyticsSource reconciler on mgr.
func SetupAnalyticsSources() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("analyticssource").
			For(&analyticsv1alpha1.AnalyticsSource{}).
			Complete(&AnalyticsSourceReconciler{manager: mgr})
	}
}

// PollInterval returns the effective polling cadence for a source.
func PollInterval(src *analyticsv1alpha1.AnalyticsSource) time.Duration {
	mins := src.Spec.PollIntervalMinutes
	if mins <= 0 {
		return defaultPollInterval
	}
	d := time.Duration(mins) * time.Minute
	if d < minPollInterval {
		return minPollInterval
	}
	return d
}

// BuildProvider loads the optional secretRef and returns a configured Provider.
func BuildProvider(ctx context.Context, dyn dynamic.Interface, src *analyticsv1alpha1.AnalyticsSource) (providers.Provider, error) {
	apiKey := ""
	if src.Spec.SecretRef != "" {
		var err error
		apiKey, err = providers.ReadSecretKey(ctx, dyn, src.Spec.SecretRef)
		if err != nil {
			return nil, err
		}
	}
	return providers.New(providers.ClientConfig{
		Provider:  src.Spec.Provider,
		ProjectID: src.Spec.ProjectID,
		BaseURL:   src.Spec.BaseURL,
		APIKey:    apiKey,
	})
}

func (r *AnalyticsSourceReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	dyn, err := dynamic.NewForConfig(workspace.GetConfig())
	if err != nil {
		return ctrl.Result{}, err
	}

	var src analyticsv1alpha1.AnalyticsSource
	if err := kube.Get(ctx, req.NamespacedName, &src); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	interval := PollInterval(&src)
	validated := meta.FindStatusCondition(src.Status.Conditions, analyticsv1alpha1.ConditionValidated)
	ready := meta.FindStatusCondition(src.Status.Conditions, analyticsv1alpha1.ConditionReady)
	if src.Status.ObservedGeneration == src.Generation &&
		validated != nil && validated.Status == metav1.ConditionTrue &&
		ready != nil && ready.Status == metav1.ConditionTrue &&
		src.Status.LastSyncedAt != nil &&
		time.Since(src.Status.LastSyncedAt.Time) < interval {
		remaining := interval - time.Since(src.Status.LastSyncedAt.Time)
		if remaining < 5*time.Second {
			remaining = 5 * time.Second
		}
		return ctrl.Result{RequeueAfter: remaining}, nil
	}

	provider, err := BuildProvider(ctx, dyn, &src)
	if err != nil {
		msg := err.Error()
		_ = setSourceError(ctx, kube, &src, "ValidationFailed", msg)
		return ctrl.Result{RequeueAfter: min(interval, errorBackoff)}, nil
	}
	syncStatus, err := provider.Sync(ctx)
	if err != nil {
		msg := err.Error()
		_ = setSourceError(ctx, kube, &src, "SyncFailed", msg)
		return ctrl.Result{RequeueAfter: min(interval, errorBackoff)}, nil
	}

	now := metav1.NewTime(time.Now().UTC())
	src.Status.ObservedGeneration = src.Generation
	src.Status.TrackedEvents = syncStatus.TrackedEvents
	src.Status.LastSyncedAt = &now
	src.Status.LastError = ""
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               analyticsv1alpha1.ConditionValidated,
		Status:             metav1.ConditionTrue,
		Reason:             "Validated",
		Message:            fmt.Sprintf("Provider %q validated.", provider.Name()),
		ObservedGeneration: src.Generation,
	})
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               analyticsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            syncStatus.Message,
		ObservedGeneration: src.Generation,
	})
	if err := kube.Status().Update(ctx, &src); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: interval}, nil
}

func setSourceError(ctx context.Context, kube client.Client, src *analyticsv1alpha1.AnalyticsSource, reason, message string) error {
	src.Status.ObservedGeneration = src.Generation
	src.Status.LastError = message
	valStatus := metav1.ConditionTrue
	if reason == "ValidationFailed" {
		valStatus = metav1.ConditionFalse
	}
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               analyticsv1alpha1.ConditionValidated,
		Status:             valStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: src.Generation,
	})
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               analyticsv1alpha1.ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: src.Generation,
	})
	return kube.Status().Update(ctx, src)
}
