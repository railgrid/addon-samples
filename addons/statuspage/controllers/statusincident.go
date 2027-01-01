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

package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// IncidentUpdatesFinalizer holds a StatusIncident until its timeline updates
// are deleted from Postgres.
const IncidentUpdatesFinalizer = "statuspage.samples.railgrid.ai/updates"

// StatusIncidentReconciler reconciles StatusIncident status (updateCount,
// lastUpdateAt, durationMinutes) and handles finalizer cleanup.
type StatusIncidentReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupStatusIncidents registers the StatusIncident reconciler on mgr.
func SetupStatusIncidents(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("statusincident").
			For(&statusv1alpha1.StatusIncident{}).
			Complete(&StatusIncidentReconciler{manager: mgr, db: db})
	}
}

// Reconcile brings one StatusIncident's status and finalizer up to date.
func (r *StatusIncidentReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()
	wsDB := r.db.Workspace(string(req.ClusterName))

	var inc statusv1alpha1.StatusIncident
	if err := kube.Get(ctx, req.NamespacedName, &inc); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !inc.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&inc, IncidentUpdatesFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := statuspage.DeleteIncidentUpdates(ctx, wsDB, string(inc.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&inc, IncidentUpdatesFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &inc)
	}
	if controllerutil.AddFinalizer(&inc, IncidentUpdatesFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &inc)
	}

	if err := statuspage.ValidateIncidentImpact(statuspage.EffectiveIncidentImpact(inc.Spec.Impact)); err != nil {
		meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
			Type:               statusv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "InvalidImpact",
			Message:            err.Error(),
			ObservedGeneration: inc.Generation,
		})
		return ctrl.Result{}, kube.Status().Update(ctx, &inc)
	}
	if err := statuspage.ValidateIncidentStatus(statuspage.EffectiveIncidentStatus(inc.Spec.Status)); err != nil {
		meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
			Type:               statusv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "InvalidStatus",
			Message:            err.Error(),
			ObservedGeneration: inc.Generation,
		})
		return ctrl.Result{}, kube.Status().Update(ctx, &inc)
	}

	count, lastAt, err := statuspage.IncidentUpdateStats(ctx, wsDB, string(inc.UID))
	if err != nil {
		meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
			Type:               statusv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not read incident timeline updates; retrying.",
			ObservedGeneration: inc.Generation,
		})
		_ = kube.Status().Update(ctx, &inc)
		return ctrl.Result{}, err
	}

	var startedPtr, resolvedPtr *time.Time
	if inc.Spec.StartedAt != nil && !inc.Spec.StartedAt.IsZero() {
		t := inc.Spec.StartedAt.UTC()
		startedPtr = &t
	} else if !inc.CreationTimestamp.IsZero() {
		t := inc.CreationTimestamp.UTC()
		startedPtr = &t
	}
	if inc.Spec.ResolvedAt != nil && !inc.Spec.ResolvedAt.IsZero() {
		t := inc.Spec.ResolvedAt.UTC()
		resolvedPtr = &t
	}
	endRef := time.Time{}
	if lastAt != nil {
		endRef = *lastAt
	}
	duration := statuspage.DurationMinutes(startedPtr, resolvedPtr, endRef)

	var lastMeta *metav1.Time
	if lastAt != nil {
		t := metav1.NewTime(*lastAt)
		lastMeta = &t
	}

	sameLast := (inc.Status.LastUpdateAt == nil && lastMeta == nil) ||
		(inc.Status.LastUpdateAt != nil && lastMeta != nil && inc.Status.LastUpdateAt.Time.Equal(lastMeta.Time))
	ready := meta.FindStatusCondition(inc.Status.Conditions, statusv1alpha1.ConditionReady)
	unchanged := inc.Status.ObservedGeneration == inc.Generation &&
		inc.Status.UpdateCount == count &&
		inc.Status.DurationMinutes == duration &&
		sameLast &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	inc.Status.UpdateCount = count
	inc.Status.LastUpdateAt = lastMeta
	inc.Status.DurationMinutes = duration
	inc.Status.ObservedGeneration = inc.Generation
	meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
		Type:               statusv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("Incident %s (%d update(s)).", statuspage.EffectiveIncidentStatus(inc.Spec.Status), count),
		ObservedGeneration: inc.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &inc)
}
