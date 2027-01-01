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

// Package controllers holds the standups add-on's reconcilers. They run over
// every workspace that bound the add-on, as the add-on.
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
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	standupsv1alpha1 "github.com/railgrid/addon-samples/addons/standups/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/standups/standups"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// TeamFinalizer holds a StandupTeam until its Postgres entries are removed.
const TeamFinalizer = "standups.samples.railgrid.ai/team-entries"

// StandupTeamReconciler maintains team rollups and cleans up Postgres entries on delete.
type StandupTeamReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupStandupTeams registers the StandupTeam reconciler on mgr.
func SetupStandupTeams(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("standupteam").
			For(&standupsv1alpha1.StandupTeam{}).
			Watches(&standupsv1alpha1.CheckinPrompt{},
				mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
					prompt, ok := obj.(*standupsv1alpha1.CheckinPrompt)
					if !ok || prompt.Spec.TeamRef == "" {
						return nil
					}
					return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: prompt.Spec.TeamRef}}}
				}),
			).
			Complete(&StandupTeamReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes a StandupTeam's finalizer, cleanup, and status metrics.
func (r *StandupTeamReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var team standupsv1alpha1.StandupTeam
	if err := kube.Get(ctx, req.NamespacedName, &team); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !team.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&team, TeamFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := standups.DeleteByTeam(ctx, ws, string(team.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&team, TeamFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &team)
	}
	if controllerutil.AddFinalizer(&team, TeamFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &team)
	}

	var prompts standupsv1alpha1.CheckinPromptList
	if err := kube.List(ctx, &prompts); err != nil {
		return ctrl.Result{}, err
	}
	var promptCount int32
	for _, p := range prompts.Items {
		if p.Spec.TeamRef == team.Name && p.DeletionTimestamp.IsZero() {
			promptCount++
		}
	}

	now := time.Now().UTC()
	today := standups.TodayInTZ(now, team.Spec.Timezone)
	fromDate := today.AddDate(0, 0, -35).Format(standups.DateLayout)
	entries, err := standups.ListEntriesByTeam(ctx, ws, string(team.UID), fromDate, "", 2000, now)
	if err != nil {
		_ = updateTeamStatus(ctx, kube, &team, standups.TeamMetrics{MemberCount: int32(len(team.Spec.Members))}, promptCount, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read standup entries from the database; retrying.")
		return ctrl.Result{}, err
	}

	// Also fetch all active blockers older than 35 days so openBlockerCount stays exact.
	blockers, err := standups.ListBlockers(ctx, ws, standups.BlockerFilter{Status: "active", Team: team.Name, Limit: 500}, now)
	if err != nil {
		return ctrl.Result{}, err
	}

	m := standups.ComputeTeamMetrics(team.Spec.Members, entries, today, team.Spec.ScheduleDays)
	m.OpenBlockerCount = blockers.OpenCount + blockers.EscalatedCount

	message := fmt.Sprintf("%d members, %d prompts, %d entries today, %d active blockers.", m.MemberCount, promptCount, m.EntriesToday, m.OpenBlockerCount)
	if err := updateTeamStatus(ctx, kube, &team, m, promptCount, metav1.ConditionTrue, "Reconciled", message); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

func updateTeamStatus(ctx context.Context, kube client.Client, team *standupsv1alpha1.StandupTeam, m standups.TeamMetrics, promptCount int32, status metav1.ConditionStatus, reason, message string) error {
	before := team.Status.DeepCopy()
	if status == metav1.ConditionTrue {
		team.Status.MemberCount = m.MemberCount
		team.Status.PromptCount = promptCount
		team.Status.OpenBlockerCount = m.OpenBlockerCount
		team.Status.EntriesToday = m.EntriesToday
		team.Status.ParticipationBps7d = m.ParticipationBps7d
		team.Status.AvgMoodScoreBps = m.AvgMoodScoreBps
		team.Status.ObservedGeneration = team.Generation
	}
	meta.SetStatusCondition(&team.Status.Conditions, metav1.Condition{
		Type:               standupsv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: team.Generation,
	})
	if teamStatusEqual(before, &team.Status) {
		return nil
	}
	return kube.Status().Update(ctx, team)
}

func teamStatusEqual(a, b *standupsv1alpha1.StandupTeamStatus) bool {
	if a.MemberCount != b.MemberCount ||
		a.PromptCount != b.PromptCount ||
		a.OpenBlockerCount != b.OpenBlockerCount ||
		a.EntriesToday != b.EntriesToday ||
		a.ParticipationBps7d != b.ParticipationBps7d ||
		a.AvgMoodScoreBps != b.AvgMoodScoreBps ||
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
