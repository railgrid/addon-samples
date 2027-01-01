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

// Package controllers holds the webhook-router add-on's reconcilers. They run
// over every workspace that bound the add-on, as the add-on.
package controllers

import (
	"context"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	webhookv1alpha1 "github.com/railgrid/addon-samples/addons/webhook-router/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/webhook-router/deliveries"
)

// Finalizer holds a WebhookEndpoint until its delivery rows are deleted from
// Postgres. kcp deletes every WebhookEndpoint of a workspace that unbinds the
// add-on or is deleted, waiting for this finalizer.
const Finalizer = "webhooks.samples.railgrid.ai/deliveries"

// WebhookEndpointReconciler ensures every WebhookEndpoint carries the cleanup
// finalizer, deletes its Postgres delivery rows on deletion, and keeps its
// Ready condition synchronized with its spec.
type WebhookEndpointReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupWebhookEndpoints registers the WebhookEndpoint reconciler on mgr.
func SetupWebhookEndpoints(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("webhookendpoint").
			For(&webhookv1alpha1.WebhookEndpoint{}).
			Complete(&WebhookEndpointReconciler{manager: mgr, db: db})
	}
}

// Reconcile is purely watch-driven and idempotent: it never polls on a timer
// and writes status only when ObservedGeneration or the Ready condition changes.
func (r *WebhookEndpointReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var ep webhookv1alpha1.WebhookEndpoint
	if err := kube.Get(ctx, req.NamespacedName, &ep); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !ep.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&ep, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := deliveries.DeleteByEndpoint(ctx, ws, string(ep.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&ep, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &ep)
	}
	if controllerutil.AddFinalizer(&ep, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &ep)
	}

	wantStatus, wantReason, wantMessage := desiredReady(&ep)
	existing := meta.FindStatusCondition(ep.Status.Conditions, webhookv1alpha1.ConditionReady)
	if ep.Status.ObservedGeneration == ep.Generation &&
		existing != nil &&
		existing.Status == wantStatus &&
		existing.Reason == wantReason &&
		existing.Message == wantMessage &&
		existing.ObservedGeneration == ep.Generation {
		return ctrl.Result{}, nil
	}

	ep.Status.ObservedGeneration = ep.Generation
	meta.SetStatusCondition(&ep.Status.Conditions, metav1.Condition{
		Type:               webhookv1alpha1.ConditionReady,
		Status:             wantStatus,
		Reason:             wantReason,
		Message:            wantMessage,
		ObservedGeneration: ep.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &ep)
}

func desiredReady(ep *webhookv1alpha1.WebhookEndpoint) (metav1.ConditionStatus, string, string) {
	if !ep.Spec.IsEnabled() {
		return metav1.ConditionFalse, "Disabled", "Endpoint is disabled and rejects incoming deliveries."
	}
	if ep.Spec.EffectiveAlgorithm() == webhookv1alpha1.SignatureAlgorithmHMACSHA256 &&
		strings.TrimSpace(ep.Spec.SecretRef) == "" {
		return metav1.ConditionFalse, "MissingSecretRef", "Set spec.secretRef (labeled railgrid.ai/owner=webhook-router in default namespace) or change signatureAlgorithm to none."
	}
	if ep.Spec.EffectiveAlgorithm() == webhookv1alpha1.SignatureAlgorithmNone {
		return metav1.ConditionTrue, "Ready", "Accepting unsigned deliveries."
	}
	return metav1.ConditionTrue, "Ready", "Ready to verify HMAC-SHA256 signatures and record deliveries."
}

// Compile-time check that WebhookEndpointReconciler satisfies the client usage pattern.
var _ client.Client
