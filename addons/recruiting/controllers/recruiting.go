/*
Copyright 2026 The Railgrid Contributors.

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

// Package controllers holds the recruiting add-on's reconcilers.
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

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/recruiting/recruiting"
)

const (
	// JobOpeningFinalizer holds a JobOpening until its interview scorecards are deleted.
	JobOpeningFinalizer = "recruiting.samples.railgrid.ai/job-scorecards"
	// CandidateFinalizer holds a Candidate until its interview scorecards are deleted.
	CandidateFinalizer = "recruiting.samples.railgrid.ai/candidate-scorecards"
)

// JobOpeningReconciler keeps JobOpening status metrics current and cleans up
// related Postgres scorecards on deletion.
type JobOpeningReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupJobOpenings registers the JobOpening reconciler on mgr.
func SetupJobOpenings(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("jobopening").
			For(&recruitingv1alpha1.JobOpening{}).
			Watches(&recruitingv1alpha1.Candidate{}, mchandler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []reconcile.Request {
				c, ok := obj.(*recruitingv1alpha1.Candidate)
				if !ok || c.Spec.JobRef == "" {
					return nil
				}
				return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: c.Spec.JobRef}}}
			})).
			Complete(&JobOpeningReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes JobOpening status metrics and finalizer cleanup.
func (r *JobOpeningReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var job recruitingv1alpha1.JobOpening
	if err := kube.Get(ctx, req.NamespacedName, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !job.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&job, JobOpeningFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := recruiting.DeleteByJob(ctx, rows, job.Name); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&job, JobOpeningFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &job)
	}
	if controllerutil.AddFinalizer(&job, JobOpeningFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &job)
	}

	var candList recruitingv1alpha1.CandidateList
	if err := kube.List(ctx, &candList); err != nil {
		return ctrl.Result{}, err
	}
	now := time.Now().UTC()
	var total, active, hired, offers int32
	for i := range candList.Items {
		c := &candList.Items[i]
		if c.Spec.JobRef != job.Name {
			continue
		}
		total++
		stage := c.Spec.Stage
		if stage == "" {
			stage = recruiting.StageApplied
		}
		if !recruiting.IsTerminalStage(stage) {
			active++
		}
		if stage == recruiting.StageHired {
			hired++
		}
		if stage == recruiting.StageOffer {
			offers++
		}
	}

	scorecards, err := recruiting.CountByJob(ctx, rows, job.Name)
	if err != nil {
		_ = setJobCondition(ctx, kube, &job, metav1.ConditionFalse, "DatabaseUnavailable", "Scorecard counts could not be read; retrying.")
		return ctrl.Result{}, err
	}

	openedAt, ok := recruiting.ParseFlexibleDate(job.Spec.OpenedAt)
	if !ok {
		openedAt = job.CreationTimestamp.Time.UTC()
	}
	daysOpen := recruiting.DaysBetweenUTC(openedAt, now)

	ready := meta.FindStatusCondition(job.Status.Conditions, recruitingv1alpha1.ConditionReady)
	unchanged := job.Status.ObservedGeneration == job.Generation &&
		job.Status.CandidateCount == total &&
		job.Status.ActiveCandidateCount == active &&
		job.Status.HiredCount == hired &&
		job.Status.OfferCount == offers &&
		job.Status.ScorecardCount == scorecards &&
		job.Status.DaysOpen == daysOpen &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	job.Status.ObservedGeneration = job.Generation
	job.Status.CandidateCount = total
	job.Status.ActiveCandidateCount = active
	job.Status.HiredCount = hired
	job.Status.OfferCount = offers
	job.Status.ScorecardCount = scorecards
	job.Status.DaysOpen = daysOpen
	headcount := job.Spec.Headcount
	if headcount <= 0 {
		headcount = 1
	}
	msg := fmt.Sprintf("%d candidates (%d active), %d/%d headcount filled, %d scorecards.", total, active, hired, headcount, scorecards)
	meta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
		Type:               recruitingv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            msg,
		ObservedGeneration: job.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &job)
}

func setJobCondition(ctx context.Context, kube client.Client, job *recruitingv1alpha1.JobOpening, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
		Type:               recruitingv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: job.Generation,
	})
	return kube.Status().Update(ctx, job)
}

// CandidateReconciler keeps Candidate scorecard status metrics current and
// cleans up Postgres scorecards on deletion.
type CandidateReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupCandidates registers the Candidate reconciler on mgr.
func SetupCandidates(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("candidate").
			For(&recruitingv1alpha1.Candidate{}).
			Complete(&CandidateReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes Candidate scorecard stats and finalizer cleanup.
func (r *CandidateReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var cand recruitingv1alpha1.Candidate
	if err := kube.Get(ctx, req.NamespacedName, &cand); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !cand.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&cand, CandidateFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := recruiting.DeleteByCandidate(ctx, rows, string(cand.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&cand, CandidateFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &cand)
	}
	if controllerutil.AddFinalizer(&cand, CandidateFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &cand)
	}

	stats, err := recruiting.StatsForCandidate(ctx, rows, string(cand.UID))
	if err != nil {
		meta.SetStatusCondition(&cand.Status.Conditions, metav1.Condition{
			Type:               recruitingv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Interview scorecards could not be read; retrying.",
			ObservedGeneration: cand.Generation,
		})
		_ = kube.Status().Update(ctx, &cand)
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	appliedAt, ok := recruiting.ParseFlexibleDate(cand.Spec.AppliedAt)
	if !ok {
		appliedAt = cand.CreationTimestamp.Time.UTC()
	}
	stageAt, ok := recruiting.ParseFlexibleDate(cand.Spec.StageEnteredAt)
	if !ok {
		stageAt = appliedAt
	}
	avg := recruiting.AvgScoreHundredths(stats.ScoreSum, stats.Count)
	daysInPipeline := recruiting.DaysBetweenUTC(appliedAt, now)
	daysInStage := recruiting.DaysBetweenUTC(stageAt, now)

	ready := meta.FindStatusCondition(cand.Status.Conditions, recruitingv1alpha1.ConditionReady)
	unchanged := cand.Status.ObservedGeneration == cand.Generation &&
		cand.Status.ScorecardCount == stats.Count &&
		cand.Status.AvgScoreHundredths == avg &&
		cand.Status.StrongYesCount == stats.StrongYesCount &&
		cand.Status.NoHireCount == stats.NoHireCount &&
		cand.Status.DaysInPipeline == daysInPipeline &&
		cand.Status.DaysInStage == daysInStage &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	cand.Status.ObservedGeneration = cand.Generation
	cand.Status.ScorecardCount = stats.Count
	cand.Status.AvgScoreHundredths = avg
	cand.Status.StrongYesCount = stats.StrongYesCount
	cand.Status.NoHireCount = stats.NoHireCount
	cand.Status.DaysInPipeline = daysInPipeline
	cand.Status.DaysInStage = daysInStage
	msg := fmt.Sprintf("Stage %s, %d scorecards.", cand.Spec.Stage, stats.Count)
	if stats.Count > 0 {
		msg = fmt.Sprintf("Stage %s, %d scorecards (avg %s/4).", cand.Spec.Stage, stats.Count, recruiting.FormatScore(avg))
	}
	meta.SetStatusCondition(&cand.Status.Conditions, metav1.Condition{
		Type:               recruitingv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            msg,
		ObservedGeneration: cand.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &cand)
}
