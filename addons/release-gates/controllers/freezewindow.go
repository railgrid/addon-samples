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

// Package controllers holds the release-gates add-on's reconcilers. They run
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
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	releasesv1alpha1 "github.com/railgrid/addon-samples/addons/release-gates/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/release-gates/gates"
)

// FreezeWindowReconciler validates FreezeWindow bounds and maintains its
// Scheduled / Active / Ended status using exact RequeueAfter transitions.
type FreezeWindowReconciler struct {
	manager mcmanager.Manager
	Now     func() time.Time
}

func (r *FreezeWindowReconciler) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// SetupFreezeWindows registers the FreezeWindow reconciler on mgr.
func SetupFreezeWindows(mgr mcmanager.Manager) error {
	return mcbuilder.ControllerManagedBy(mgr).
		Named("release-gates-freezewindow").
		For(&releasesv1alpha1.FreezeWindow{}).
		Complete(&FreezeWindowReconciler{manager: mgr})
}

// Reconcile brings one FreezeWindow's status up to date and schedules an exact
// requeue for its next start or end transition.
func (r *FreezeWindowReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	client := workspace.GetClient()

	var fw releasesv1alpha1.FreezeWindow
	if err := client.Get(ctx, req.NamespacedName, &fw); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	now := r.now()
	var (
		desiredActive  bool
		desiredPhase   string
		desiredCond    metav1.Condition
		requeueAfter   time.Duration
		shouldRequeue  bool
	)

	if !fw.Spec.EndsAt.After(fw.Spec.StartsAt.Time) {
		desiredActive = false
		desiredPhase = ""
		desiredCond = metav1.Condition{
			Type:               releasesv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "InvalidWindow",
			Message:            "spec.endsAt must be after spec.startsAt",
			ObservedGeneration: fw.Generation,
		}
	} else {
		phase, active, next, hasNext := gates.FreezePhaseAt(now, &fw)
		desiredActive = active
		desiredPhase = phase
		requeueAfter = next
		shouldRequeue = hasNext

		var reason, message string
		switch phase {
		case releasesv1alpha1.FreezePhaseScheduled:
			reason = "WindowScheduled"
			message = fmt.Sprintf("Freeze window starts at %s", fw.Spec.StartsAt.UTC().Format(time.RFC3339))
		case releasesv1alpha1.FreezePhaseActive:
			reason = "WindowActive"
			message = fmt.Sprintf("Freeze window is active until %s", fw.Spec.EndsAt.UTC().Format(time.RFC3339))
		case releasesv1alpha1.FreezePhaseEnded:
			reason = "WindowEnded"
			message = fmt.Sprintf("Freeze window ended at %s", fw.Spec.EndsAt.UTC().Format(time.RFC3339))
		}
		desiredCond = metav1.Condition{
			Type:               releasesv1alpha1.ConditionReady,
			Status:             metav1.ConditionTrue,
			Reason:             reason,
			Message:            message,
			ObservedGeneration: fw.Generation,
		}
	}

	currentCond := meta.FindStatusCondition(fw.Status.Conditions, releasesv1alpha1.ConditionReady)
	unchanged := fw.Status.Active == desiredActive &&
		fw.Status.Phase == desiredPhase &&
		fw.Status.ObservedGeneration == fw.Generation &&
		conditionMatches(currentCond, desiredCond)

	if !unchanged {
		fw.Status.Active = desiredActive
		fw.Status.Phase = desiredPhase
		fw.Status.ObservedGeneration = fw.Generation
		meta.SetStatusCondition(&fw.Status.Conditions, desiredCond)
		if err := client.Status().Update(ctx, &fw); err != nil {
			return ctrl.Result{}, err
		}
	}

	if shouldRequeue {
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}
	return ctrl.Result{}, nil
}

func conditionMatches(existing *metav1.Condition, desired metav1.Condition) bool {
	if existing == nil {
		return false
	}
	return existing.Status == desired.Status &&
		existing.Reason == desired.Reason &&
		existing.Message == desired.Message &&
		existing.ObservedGeneration == desired.ObservedGeneration
}
