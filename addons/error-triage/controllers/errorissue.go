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

// Package controllers holds the error-triage add-on's reconcilers.
package controllers

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/error-triage/triage"
)

// IssueFinalizer holds an ErrorIssue until its Postgres triage log rows are deleted.
const IssueFinalizer = "errors.samples.railgrid.ai/triage-log"

// ErrorIssueReconciler maintains ErrorIssue status and cleans up triage logs on delete.
type ErrorIssueReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupErrorIssues registers the ErrorIssue reconciler on mgr.
func SetupErrorIssues(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("errorissue").
			For(&errorsv1alpha1.ErrorIssue{}).
			Complete(&ErrorIssueReconciler{manager: mgr, db: db})
	}
}

func (r *ErrorIssueReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	client := workspace.GetClient()

	var issue errorsv1alpha1.ErrorIssue
	if err := client.Get(ctx, req.NamespacedName, &issue); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !issue.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&issue, IssueFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := triage.Delete(ctx, r.db.Workspace(string(req.ClusterName)), string(issue.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&issue, IssueFinalizer)
		return ctrl.Result{}, client.Update(ctx, &issue)
	}

	if controllerutil.AddFinalizer(&issue, IssueFinalizer) {
		return ctrl.Result{}, client.Update(ctx, &issue)
	}

	phase := triage.EffectivePhase(issue.Status)
	cond := metav1.Condition{
		Type:               errorsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             phase,
		Message:            "ErrorIssue is " + phase + ".",
		ObservedGeneration: issue.Generation,
	}

	current := meta.FindStatusCondition(issue.Status.Conditions, cond.Type)
	if issue.Status.Phase == phase &&
		issue.Status.ObservedGeneration == issue.Generation &&
		current != nil &&
		current.Status == cond.Status &&
		current.Reason == cond.Reason &&
		current.ObservedGeneration == issue.Generation {
		return ctrl.Result{}, nil
	}

	issue.Status.Phase = phase
	issue.Status.ObservedGeneration = issue.Generation
	meta.SetStatusCondition(&issue.Status.Conditions, cond)
	return ctrl.Result{}, client.Status().Update(ctx, &issue)
}
