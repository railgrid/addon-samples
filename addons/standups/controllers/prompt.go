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
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	standupsv1alpha1 "github.com/railgrid/addon-samples/addons/standups/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/standups/standups"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// PromptFinalizer holds a CheckinPrompt until its Postgres entries are removed.
const PromptFinalizer = "standups.samples.railgrid.ai/prompt-entries"

// CheckinPromptReconciler maintains prompt metrics and cleans up Postgres entries on delete.
type CheckinPromptReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupCheckinPrompts registers the CheckinPrompt reconciler on mgr.
func SetupCheckinPrompts(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("checkinprompt").
			For(&standupsv1alpha1.CheckinPrompt{}).
			Complete(&CheckinPromptReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes a CheckinPrompt's finalizer, cleanup, and status metrics.
func (r *CheckinPromptReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var prompt standupsv1alpha1.CheckinPrompt
	if err := kube.Get(ctx, req.NamespacedName, &prompt); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !prompt.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&prompt, PromptFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := standups.DeleteByPrompt(ctx, ws, string(prompt.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&prompt, PromptFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &prompt)
	}
	if controllerutil.AddFinalizer(&prompt, PromptFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &prompt)
	}

	var team standupsv1alpha1.StandupTeam
	if err := kube.Get(ctx, types.NamespacedName{Name: prompt.Spec.TeamRef}, &team); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, updatePromptStatus(ctx, kube, &prompt, standups.PromptMetrics{}, metav1.ConditionFalse, "TeamNotFound", fmt.Sprintf("Referenced StandupTeam %q does not exist.", prompt.Spec.TeamRef))
		}
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	entries, err := standups.ListEntriesByPrompt(ctx, ws, string(prompt.UID), 5000, now)
	if err != nil {
		_ = updatePromptStatus(ctx, kube, &prompt, standups.PromptMetrics{}, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read prompt entries from the database; retrying.")
		return ctrl.Result{}, err
	}

	today := standups.TodayInTZ(now, team.Spec.Timezone)
	m := standups.ComputePromptMetrics(int32(len(team.Spec.Members)), entries, today, team.Spec.ScheduleDays)
	message := fmt.Sprintf("%d entries recorded for team %s.", m.EntryCount, team.Name)
	return ctrl.Result{}, updatePromptStatus(ctx, kube, &prompt, m, metav1.ConditionTrue, "Reconciled", message)
}

func updatePromptStatus(ctx context.Context, kube client.Client, prompt *standupsv1alpha1.CheckinPrompt, m standups.PromptMetrics, status metav1.ConditionStatus, reason, message string) error {
	before := prompt.Status.DeepCopy()
	if status == metav1.ConditionTrue {
		prompt.Status.EntryCount = m.EntryCount
		prompt.Status.LastEntryDate = m.LastEntryDate
		prompt.Status.ParticipationBps30d = m.ParticipationBps30d
		prompt.Status.ObservedGeneration = prompt.Generation
	}
	meta.SetStatusCondition(&prompt.Status.Conditions, metav1.Condition{
		Type:               standupsv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: prompt.Generation,
	})
	if promptStatusEqual(before, &prompt.Status) {
		return nil
	}
	return kube.Status().Update(ctx, prompt)
}

func promptStatusEqual(a, b *standupsv1alpha1.CheckinPromptStatus) bool {
	if a.EntryCount != b.EntryCount ||
		a.LastEntryDate != b.LastEntryDate ||
		a.ParticipationBps30d != b.ParticipationBps30d ||
		a.ObservedGeneration != b.ObservedGeneration {
		return false
	}
	ac := meta.FindStatusCondition(a.Conditions, standupsv1alpha1.ConditionReady)
	bc := meta.FindStatusCondition(b.Conditions, standupsv1alpha1.ConditionReady)
	if (ac == nil) != (bc == nil) {
		return false
	}
	if ac == nil {
		return true
	}
	return ac.Status == bc.Status && ac.Reason == bc.Reason && ac.Message == bc.Message && ac.ObservedGeneration == bc.ObservedGeneration
}
