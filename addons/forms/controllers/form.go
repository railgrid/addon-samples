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

// Package controllers holds the forms add-on's watch-driven reconcilers.
package controllers

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	formsv1alpha1 "github.com/railgrid/addon-samples/addons/forms/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/forms/forms"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds a Form until all of its form_submissions rows are deleted.
const Finalizer = "forms.samples.railgrid.ai/submissions"

// FormReconciler validates Form specs, keeps submission stats synced into
// Form.status, and cleans up submission rows when a Form is deleted.
type FormReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupForms registers FormReconciler on the multicluster manager.
func SetupForms(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("form").
			For(&formsv1alpha1.Form{}).
			Complete(&FormReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes one Form's finalizer, validation condition, and
// rolled-up submission metrics. Watch-driven only: no background loops.
func (r *FormReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var form formsv1alpha1.Form
	if err := kube.Get(ctx, req.NamespacedName, &form); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !form.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&form, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := forms.DeleteByFormUID(ctx, ws, string(form.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&form, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &form)
	}

	if controllerutil.AddFinalizer(&form, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &form)
	}

	if err := forms.ValidateSpec(&form.Spec); err != nil {
		return ctrl.Result{}, setCondition(ctx, kube, &form, metav1.ConditionFalse, "InvalidSpec", err.Error())
	}

	stats, err := forms.Stats(ctx, ws, string(form.UID))
	if err != nil {
		_ = setCondition(ctx, kube, &form, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read submission metrics; retrying.")
		return ctrl.Result{}, err
	}

	completionRate := "0%"
	if stats.SubmissionCount > 0 {
		subs, err := forms.List(ctx, ws, forms.Filter{FormUID: string(form.UID), Limit: 1000})
		if err != nil {
			return ctrl.Result{}, err
		}
		completionRate = forms.CompletionRateString(form.Spec.Fields, subs)
	}

	var lastAt *metav1.Time
	if stats.LastSubmissionAt != nil {
		t := metav1.NewTime(stats.LastSubmissionAt.UTC())
		lastAt = &t
	}

	form.Status.SubmissionCount = stats.SubmissionCount
	form.Status.LastSubmissionAt = lastAt
	form.Status.CompletionRate = completionRate
	form.Status.ObservedGeneration = form.Generation
	msg := fmt.Sprintf("Form %s (%d fields, %d submissions).", forms.EffectiveStatus(form.Spec.Status), len(form.Spec.Fields), stats.SubmissionCount)
	return ctrl.Result{}, setCondition(ctx, kube, &form, metav1.ConditionTrue, "Synced", msg)
}

func setCondition(ctx context.Context, kube client.Client, form *formsv1alpha1.Form, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&form.Status.Conditions, metav1.Condition{
		Type:               formsv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: form.Generation,
	})
	return kube.Status().Update(ctx, form)
}
