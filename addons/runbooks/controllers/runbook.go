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

// Package controllers holds the runbooks add-on's reconcilers. They run over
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

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/runbooks/runbooks"
)

const (
	// RunbookFinalizer holds a Runbook until orphaned step rows are cleaned up.
	RunbookFinalizer = "runbooks.samples.railgrid.ai/runbook-cleanup"
	// ExecutionFinalizer holds a RunbookExecution until its Postgres step rows are deleted.
	ExecutionFinalizer = "runbooks.samples.railgrid.ai/step-runs"
)

// RunbookReconciler keeps Runbook.status rollups synchronized with its
// RunbookExecutions and handles cleanup on deletion.
type RunbookReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupRunbooks registers the Runbook reconciler on mgr.
func SetupRunbooks(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("runbook").
			For(&runbooksv1alpha1.Runbook{}).
			Watches(&runbooksv1alpha1.RunbookExecution{}, mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
				exec, ok := obj.(*runbooksv1alpha1.RunbookExecution)
				if !ok || exec.Spec.RunbookRef == "" {
					return nil
				}
				return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: exec.Spec.RunbookRef}}}
			})).
			Complete(&RunbookReconciler{manager: mgr, db: db})
	}
}

// Reconcile updates a Runbook's status rollup from its executions and cleans up
// Postgres step rows when deleted.
func (r *RunbookReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var rb runbooksv1alpha1.Runbook
	if err := kube.Get(ctx, req.NamespacedName, &rb); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !rb.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&rb, RunbookFinalizer) {
			return ctrl.Result{}, nil
		}
		// Only remove step rows for this runbook if no live execution still references them;
		// on workspace unbind kcp deletes both Runbooks and RunbookExecutions.
		var execList runbooksv1alpha1.RunbookExecutionList
		if err := kube.List(ctx, &execList); err != nil {
			return ctrl.Result{}, err
		}
		hasLive := false
		for i := range execList.Items {
			e := &execList.Items[i]
			if e.Spec.RunbookRef == rb.Name && e.DeletionTimestamp.IsZero() {
				hasLive = true
				break
			}
		}
		if !hasLive {
			if err := runbooks.DeleteByRunbookName(ctx, rows, rb.Name); err != nil {
				return ctrl.Result{}, err
			}
		}
		controllerutil.RemoveFinalizer(&rb, RunbookFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &rb)
	}

	if controllerutil.AddFinalizer(&rb, RunbookFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &rb)
	}

	var execList runbooksv1alpha1.RunbookExecutionList
	if err := kube.List(ctx, &execList); err != nil {
		return ctrl.Result{}, err
	}
	rollup := runbooks.ComputeRunbookRollup(&rb, execList.Items)

	ready := meta.FindStatusCondition(rb.Status.Conditions, runbooksv1alpha1.ConditionReady)
	unchanged := rb.Status.ObservedGeneration == rb.Generation &&
		rb.Status.StepCount == rollup.StepCount &&
		rb.Status.ExecutionCount == rollup.ExecutionCount &&
		rb.Status.SucceededCount == rollup.SucceededCount &&
		rb.Status.FailedCount == rollup.FailedCount &&
		rb.Status.SuccessRateBps == rollup.SuccessRateBps &&
		rb.Status.AvgDurationMinutes == rollup.AvgDurationMinutes &&
		sameTime(rb.Status.LastExecutedAt, rollup.LastExecutedAt) &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	rb.Status.StepCount = rollup.StepCount
	rb.Status.ExecutionCount = rollup.ExecutionCount
	rb.Status.SucceededCount = rollup.SucceededCount
	rb.Status.FailedCount = rollup.FailedCount
	rb.Status.SuccessRateBps = rollup.SuccessRateBps
	rb.Status.AvgDurationMinutes = rollup.AvgDurationMinutes
	rb.Status.LastExecutedAt = rollup.LastExecutedAt
	rb.Status.ObservedGeneration = rb.Generation
	meta.SetStatusCondition(&rb.Status.Conditions, metav1.Condition{
		Type:               runbooksv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d steps configured; %d executions recorded.", rollup.StepCount, rollup.ExecutionCount),
		ObservedGeneration: rb.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &rb)
}

// RunbookExecutionReconciler materializes ordered runbook_step_runs rows for
// each RunbookExecution, syncs its status from Postgres, and deletes its rows
// on deletion.
type RunbookExecutionReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupRunbookExecutions registers the RunbookExecution reconciler on mgr.
func SetupRunbookExecutions(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("runbookexecution").
			For(&runbooksv1alpha1.RunbookExecution{}).
			Complete(&RunbookExecutionReconciler{manager: mgr, db: db})
	}
}

// Reconcile ensures a RunbookExecution has its ordered steps in Postgres,
// updates status progress counters, and deletes step rows on removal.
func (r *RunbookExecutionReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var exec runbooksv1alpha1.RunbookExecution
	if err := kube.Get(ctx, req.NamespacedName, &exec); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !exec.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&exec, ExecutionFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := runbooks.DeleteByExecutionUID(ctx, rows, string(exec.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&exec, ExecutionFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &exec)
	}

	if controllerutil.AddFinalizer(&exec, ExecutionFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &exec)
	}

	steps, err := runbooks.ListStepsByExecutionUID(ctx, rows, string(exec.UID))
	if err != nil {
		_ = setExecutionCondition(ctx, kube, &exec, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read step runs from database; retrying.")
		return ctrl.Result{}, err
	}
	if len(steps) == 0 && exec.Spec.RunbookRef != "" {
		var rb runbooksv1alpha1.Runbook
		if err := kube.Get(ctx, types.NamespacedName{Name: exec.Spec.RunbookRef}, &rb); err != nil {
			if apierrors.IsNotFound(err) {
				_ = setExecutionCondition(ctx, kube, &exec, metav1.ConditionFalse, "RunbookNotFound", fmt.Sprintf("Parent runbook %q was not found.", exec.Spec.RunbookRef))
				return ctrl.Result{}, nil
			}
			return ctrl.Result{}, err
		}
		steps, err = runbooks.MaterializeSteps(ctx, rows, string(exec.UID), exec.Name, rb.Name, rb.Spec.Steps)
		if err != nil {
			_ = setExecutionCondition(ctx, kube, &exec, metav1.ConditionFalse, "DatabaseUnavailable", "Could not materialize step runs into database; retrying.")
			return ctrl.Result{}, err
		}
	}

	prog := runbooks.ComputeProgress(steps)
	dur := exec.Status.DurationSeconds
	if exec.Spec.StartedAt != nil && exec.Spec.FinishedAt != nil {
		dur = runbooks.StepDurationSeconds(&exec.Spec.StartedAt.Time, &exec.Spec.FinishedAt.Time)
	} else if exec.Spec.StartedAt != nil && !runbooks.IsTerminalExecutionState(exec.Spec.State) {
		dur = runbooks.ElapsedSeconds(&exec.Spec.StartedAt.Time, nil, time.Now().UTC())
	}

	ready := meta.FindStatusCondition(exec.Status.Conditions, runbooksv1alpha1.ConditionReady)
	unchanged := exec.Status.ObservedGeneration == exec.Generation &&
		exec.Status.TotalSteps == prog.TotalSteps &&
		exec.Status.CompletedSteps == prog.CompletedSteps &&
		exec.Status.SkippedSteps == prog.SkippedSteps &&
		exec.Status.FailedSteps == prog.FailedSteps &&
		exec.Status.PendingSteps == prog.PendingSteps &&
		exec.Status.ProgressBps == prog.ProgressBps &&
		(runbooks.IsTerminalExecutionState(exec.Spec.State) && exec.Status.DurationSeconds == dur || !runbooks.IsTerminalExecutionState(exec.Spec.State)) &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	exec.Status.TotalSteps = prog.TotalSteps
	exec.Status.CompletedSteps = prog.CompletedSteps
	exec.Status.SkippedSteps = prog.SkippedSteps
	exec.Status.FailedSteps = prog.FailedSteps
	exec.Status.PendingSteps = prog.PendingSteps
	exec.Status.ProgressBps = prog.ProgressBps
	exec.Status.DurationSeconds = dur
	exec.Status.ObservedGeneration = exec.Generation
	meta.SetStatusCondition(&exec.Status.Conditions, metav1.Condition{
		Type:               runbooksv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            fmt.Sprintf("%d of %d steps completed (%s).", prog.CompletedSteps+prog.SkippedSteps+prog.FailedSteps, prog.TotalSteps, runbooks.FormatBpsPercent(prog.ProgressBps)),
		ObservedGeneration: exec.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &exec)
}

func setExecutionCondition(ctx context.Context, kube client.Client, exec *runbooksv1alpha1.RunbookExecution, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&exec.Status.Conditions, metav1.Condition{
		Type:               runbooksv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: exec.Generation,
	})
	return kube.Status().Update(ctx, exec)
}

func sameTime(a, b *metav1.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Time.Equal(b.Time)
}
