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
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/onboarding"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// JourneyFinalizer holds an OnboardingJourney until its materialized task rows
// are deleted from Postgres.
const JourneyFinalizer = "onboarding.samples.railgrid.ai/tasks"

// JourneyReconciler materializes template tasks for an OnboardingJourney into
// Postgres and keeps its progress status in sync.
type JourneyReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupJourneys registers the OnboardingJourney reconciler on mgr.
func SetupJourneys(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("onboardingjourney").
			For(&onboardingv1alpha1.OnboardingJourney{}).
			Complete(&JourneyReconciler{manager: mgr, db: db})
	}
}

func (r *JourneyReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	ws, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := ws.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var journey onboardingv1alpha1.OnboardingJourney
	if err := kube.Get(ctx, req.NamespacedName, &journey); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !journey.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&journey, JourneyFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := onboarding.DeleteByJourney(ctx, rows, string(journey.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&journey, JourneyFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &journey)
	}
	if controllerutil.AddFinalizer(&journey, JourneyFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &journey)
	}

	today := onboarding.TodayUTC(time.Now())
	tasks, err := onboarding.ListByJourney(ctx, rows, string(journey.UID), today)
	if err != nil {
		_ = setJourneyCondition(ctx, kube, &journey, metav1.ConditionFalse, "DatabaseUnavailable", "Tasks could not be read from Postgres; retrying.")
		return ctrl.Result{}, err
	}
	// If tasks are not yet materialized (or journey was created directly via CR),
	// expand them idempotently from the referenced OnboardingPlan.
	if len(tasks) == 0 {
		var plan onboardingv1alpha1.OnboardingPlan
		if err := kube.Get(ctx, client.ObjectKey{Name: journey.Spec.PlanRef}, &plan); err != nil {
			reason := "PlanNotFound"
			msg := fmt.Sprintf("OnboardingPlan %q could not be loaded: %v", journey.Spec.PlanRef, err)
			if !apierrors.IsNotFound(err) {
				reason = "PlanReadError"
			}
			_ = setJourneyCondition(ctx, kube, &journey, metav1.ConditionFalse, reason, msg)
			if apierrors.IsNotFound(err) {
				return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
			}
			return ctrl.Result{}, err
		}
		materialized, err := onboarding.MaterializeTasks(&journey, &plan)
		if err != nil {
			_ = setJourneyCondition(ctx, kube, &journey, metav1.ConditionFalse, "InvalidSpec", err.Error())
			return ctrl.Result{}, nil
		}
		tasks, err = onboarding.Materialize(ctx, rows, string(journey.UID), journey.Name, plan.Name, materialized, today)
		if err != nil {
			_ = setJourneyCondition(ctx, kube, &journey, metav1.ConditionFalse, "DatabaseUnavailable", "Tasks could not be materialized to Postgres; retrying.")
			return ctrl.Result{}, err
		}
	}

	metrics := onboarding.SummarizeTasks(tasks, today)
	health := onboarding.JourneyHealth(metrics, journey.Spec.State)
	ready := meta.FindStatusCondition(journey.Status.Conditions, onboardingv1alpha1.ConditionReady)
	if journey.Status.ObservedGeneration == journey.Generation &&
		journey.Status.TotalTasks == metrics.TotalTasks &&
		journey.Status.CompletedTasks == metrics.CompletedTasks &&
		journey.Status.SkippedTasks == metrics.SkippedTasks &&
		journey.Status.PendingTasks == metrics.PendingTasks &&
		journey.Status.OverdueTasks == metrics.OverdueTasks &&
		journey.Status.RequiredRemaining == metrics.RequiredRemaining &&
		journey.Status.ProgressBps == metrics.ProgressBps &&
		journey.Status.Health == health &&
		journey.Status.WelcomeDocRef == journey.Spec.WelcomeDocRef &&
		journey.Status.SandboxInstanceRef == journey.Spec.SandboxInstanceRef &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	journey.Status.ObservedGeneration = journey.Generation
	journey.Status.TotalTasks = metrics.TotalTasks
	journey.Status.CompletedTasks = metrics.CompletedTasks
	journey.Status.SkippedTasks = metrics.SkippedTasks
	journey.Status.PendingTasks = metrics.PendingTasks
	journey.Status.OverdueTasks = metrics.OverdueTasks
	journey.Status.RequiredRemaining = metrics.RequiredRemaining
	journey.Status.ProgressBps = metrics.ProgressBps
	journey.Status.Health = health
	journey.Status.WelcomeDocRef = journey.Spec.WelcomeDocRef
	journey.Status.SandboxInstanceRef = journey.Spec.SandboxInstanceRef
	meta.SetStatusCondition(&journey.Status.Conditions, metav1.Condition{
		Type:               onboardingv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            fmt.Sprintf("%d/%d tasks done (%d overdue).", metrics.CompletedTasks+metrics.SkippedTasks, metrics.TotalTasks, metrics.OverdueTasks),
		ObservedGeneration: journey.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &journey)
}

func setJourneyCondition(ctx context.Context, kube client.Client, journey *onboardingv1alpha1.OnboardingJourney, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&journey.Status.Conditions, metav1.Condition{
		Type:               onboardingv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: journey.Generation,
	})
	return kube.Status().Update(ctx, journey)
}
