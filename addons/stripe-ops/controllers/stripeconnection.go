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

// Package controllers holds the stripe-ops reconcilers. They run across every
// workspace that bound the add-on, reacting to watches without background loops.
package controllers

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	stripeopsv1alpha1 "github.com/railgrid/addon-samples/addons/stripe-ops/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/stripe-ops/stripeclient"
)

// StripeConnectionReconciler validates each StripeConnection (mock or live)
// and updates account metadata and Validated/Ready conditions.
type StripeConnectionReconciler struct {
	manager mcmanager.Manager
	// newLive lets tests inject an httptest-backed Stripe client factory.
	newLive func(apiKey string) (stripeclient.Client, error)
}

// SetupStripeConnections registers the StripeConnection reconciler on mgr.
func SetupStripeConnections() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("stripeconnection").
			For(&stripeopsv1alpha1.StripeConnection{}).
			Complete(&StripeConnectionReconciler{
				manager: mgr,
				newLive: func(apiKey string) (stripeclient.Client, error) {
					return stripeclient.NewLive(apiKey)
				},
			})
	}
}

// Reconcile validates one StripeConnection and writes status only when changed.
func (r *StripeConnectionReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	client := workspace.GetClient()

	var conn stripeopsv1alpha1.StripeConnection
	if err := client.Get(ctx, req.NamespacedName, &conn); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var (
		accountName string
		currency    string
		validated   metav1.Condition
		ready       metav1.Condition
		requeue     time.Duration
	)

	if conn.EffectiveMode() == stripeopsv1alpha1.ModeMock {
		info, _ := stripeclient.NewMock().Account(ctx)
		accountName = info.Name
		currency = info.Currency
		validated = metav1.Condition{
			Type:               stripeopsv1alpha1.ConditionValidated,
			Status:             metav1.ConditionTrue,
			Reason:             "MockMode",
			Message:            "Deterministic mock fixtures active; no Stripe credentials required.",
			ObservedGeneration: conn.Generation,
		}
		ready = metav1.Condition{
			Type:               stripeopsv1alpha1.ConditionReady,
			Status:             metav1.ConditionTrue,
			Reason:             "MockReady",
			Message:            "Ready for mock customer lookups and refund approvals.",
			ObservedGeneration: conn.Generation,
		}
	} else {
		secretName := strings.TrimSpace(conn.Spec.SecretRef)
		if secretName == "" {
			validated = metav1.Condition{
				Type:               stripeopsv1alpha1.ConditionValidated,
				Status:             metav1.ConditionFalse,
				Reason:             "MissingSecretRef",
				Message:            "spec.secretRef is required when mode is live.",
				ObservedGeneration: conn.Generation,
			}
			ready = metav1.Condition{
				Type:               stripeopsv1alpha1.ConditionReady,
				Status:             metav1.ConditionFalse,
				Reason:             "MissingSecretRef",
				Message:            "Provide spec.secretRef pointing to a Secret in namespace default labeled railgrid.ai/owner=stripe-ops.",
				ObservedGeneration: conn.Generation,
			}
		} else {
			var secret corev1.Secret
			err := client.Get(ctx, types.NamespacedName{Namespace: stripeopsv1alpha1.SecretNamespace, Name: secretName}, &secret)
			if err != nil {
				msg := fmt.Sprintf("Failed to read Secret %s/%s.", stripeopsv1alpha1.SecretNamespace, secretName)
				if apierrors.IsNotFound(err) {
					msg = fmt.Sprintf("Secret %s/%s not found (ensure label %s=%s).",
						stripeopsv1alpha1.SecretNamespace, secretName,
						stripeopsv1alpha1.SecretOwnerLabelKey, stripeopsv1alpha1.SecretOwnerLabelValue)
				}
				validated = metav1.Condition{
					Type:               stripeopsv1alpha1.ConditionValidated,
					Status:             metav1.ConditionFalse,
					Reason:             "SecretUnavailable",
					Message:            msg,
					ObservedGeneration: conn.Generation,
				}
				ready = metav1.Condition{
					Type:               stripeopsv1alpha1.ConditionReady,
					Status:             metav1.ConditionFalse,
					Reason:             "SecretUnavailable",
					Message:            msg,
					ObservedGeneration: conn.Generation,
				}
				requeue = 30 * time.Second
			} else if apiKey := strings.TrimSpace(string(secret.Data["apiKey"])); apiKey == "" {
				msg := fmt.Sprintf("Secret %s/%s is missing a non-empty apiKey field.", stripeopsv1alpha1.SecretNamespace, secretName)
				validated = metav1.Condition{
					Type:               stripeopsv1alpha1.ConditionValidated,
					Status:             metav1.ConditionFalse,
					Reason:             "MissingAPIKey",
					Message:            msg,
					ObservedGeneration: conn.Generation,
				}
				ready = metav1.Condition{
					Type:               stripeopsv1alpha1.ConditionReady,
					Status:             metav1.ConditionFalse,
					Reason:             "MissingAPIKey",
					Message:            msg,
					ObservedGeneration: conn.Generation,
				}
				requeue = 30 * time.Second
			} else {
				stripe, err := r.newLive(apiKey)
				if err == nil {
					var info stripeclient.AccountInfo
					info, err = stripe.Account(ctx)
					if err == nil {
						accountName = info.Name
						currency = info.Currency
					}
				}
				if err != nil {
					validated = metav1.Condition{
						Type:               stripeopsv1alpha1.ConditionValidated,
						Status:             metav1.ConditionFalse,
						Reason:             "ValidationFailed",
						Message:            err.Error(),
						ObservedGeneration: conn.Generation,
					}
					ready = metav1.Condition{
						Type:               stripeopsv1alpha1.ConditionReady,
						Status:             metav1.ConditionFalse,
						Reason:             "ValidationFailed",
						Message:            "Stripe API validation failed; check credentials and retry.",
						ObservedGeneration: conn.Generation,
					}
					requeue = 30 * time.Second
				} else {
					validated = metav1.Condition{
						Type:               stripeopsv1alpha1.ConditionValidated,
						Status:             metav1.ConditionTrue,
						Reason:             "LiveValidated",
						Message:            "Connected to Stripe REST API.",
						ObservedGeneration: conn.Generation,
					}
					ready = metav1.Condition{
						Type:               stripeopsv1alpha1.ConditionReady,
						Status:             metav1.ConditionTrue,
						Reason:             "LiveReady",
						Message:            "Ready for live customer lookups and refund approvals.",
						ObservedGeneration: conn.Generation,
					}
				}
			}
		}
	}

	curValidated := meta.FindStatusCondition(conn.Status.Conditions, stripeopsv1alpha1.ConditionValidated)
	curReady := meta.FindStatusCondition(conn.Status.Conditions, stripeopsv1alpha1.ConditionReady)
	if conn.Status.ObservedGeneration == conn.Generation &&
		conn.Status.AccountName == accountName &&
		conn.Status.Currency == currency &&
		conditionMatches(curValidated, validated) &&
		conditionMatches(curReady, ready) {
		return ctrl.Result{RequeueAfter: requeue}, nil
	}

	conn.Status.AccountName = accountName
	conn.Status.Currency = currency
	conn.Status.ObservedGeneration = conn.Generation
	meta.SetStatusCondition(&conn.Status.Conditions, validated)
	meta.SetStatusCondition(&conn.Status.Conditions, ready)
	if err := client.Status().Update(ctx, &conn); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: requeue}, nil
}

func conditionMatches(current *metav1.Condition, desired metav1.Condition) bool {
	return current != nil &&
		current.Status == desired.Status &&
		current.Reason == desired.Reason &&
		current.Message == desired.Message &&
		current.ObservedGeneration == desired.ObservedGeneration
}
