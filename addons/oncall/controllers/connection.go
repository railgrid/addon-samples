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

// Package controllers holds the oncall add-on's reconcilers. They run over
// every workspace that bound the add-on, as the add-on.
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
	"sigs.k8s.io/controller-runtime/pkg/client"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/providers"
)

const (
	defaultPollIntervalMinutes = 5
	defaultSecretNamespace     = "default"
)

// OnCallConnectionReconciler validates and polls each workspace's OnCallConnection
// using RequeueAfter (no goroutine loops or tickers).
type OnCallConnectionReconciler struct {
	manager mcmanager.Manager
}

// SetupOnCallConnections registers the OnCallConnection reconciler on mgr.
func SetupOnCallConnections() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("oncallconnection").
			For(&oncallv1alpha1.OnCallConnection{}).
			Complete(&OnCallConnectionReconciler{manager: mgr})
	}
}

// Reconcile validates the connection secret (when required), queries the provider
// for its current active incident count, updates status if changed, and schedules
// the next sync via RequeueAfter.
func (r *OnCallConnectionReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var conn oncallv1alpha1.OnCallConnection
	if err := kube.Get(ctx, req.NamespacedName, &conn); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	pollMinutes := conn.Spec.PollIntervalMinutes
	if pollMinutes < 1 {
		pollMinutes = defaultPollIntervalMinutes
	}
	requeue := time.Duration(pollMinutes) * time.Minute

	providerName := strings.TrimSpace(conn.Spec.Provider)
	if providerName == "" {
		providerName = oncallv1alpha1.ProviderMock
	}

	token := ""
	if providerName != oncallv1alpha1.ProviderMock || strings.TrimSpace(conn.Spec.SecretRef) != "" {
		secretName := strings.TrimSpace(conn.Spec.SecretRef)
		if secretName == "" {
			msg := fmt.Sprintf("spec.secretRef is required for provider %q", providerName)
			_ = r.updateConnectionStatus(ctx, kube, &conn, 0, nil, msg, false, "SecretRefMissing", msg)
			return ctrl.Result{RequeueAfter: requeue}, nil
		}
		tok, err := readProviderToken(ctx, kube, secretName)
		if err != nil {
			msg := err.Error()
			_ = r.updateConnectionStatus(ctx, kube, &conn, 0, nil, msg, false, "SecretUnavailable", msg)
			return ctrl.Result{RequeueAfter: requeue}, nil
		}
		token = tok
	}

	clientImpl, err := providers.New(providers.Options{
		Provider: providerName,
		Token:    token,
	})
	if err != nil {
		msg := err.Error()
		_ = r.updateConnectionStatus(ctx, kube, &conn, 0, nil, msg, false, "InvalidProvider", msg)
		return ctrl.Result{RequeueAfter: requeue}, nil
	}

	if err := clientImpl.Validate(ctx); err != nil {
		msg := err.Error()
		_ = r.updateConnectionStatus(ctx, kube, &conn, 0, nil, msg, false, "ValidationFailed", msg)
		return ctrl.Result{RequeueAfter: requeue}, nil
	}

	fetched, err := clientImpl.ListIncidents(ctx, conn.Spec.ServiceIDs)
	if err != nil {
		msg := err.Error()
		_ = r.updateConnectionStatus(ctx, kube, &conn, conn.Status.IncidentCount, conn.Status.LastSyncedAt, msg, false, "SyncFailed", msg)
		return ctrl.Result{RequeueAfter: requeue}, nil
	}

	now := metav1.NewTime(time.Now().UTC())
	msg := fmt.Sprintf("Connected to %s (%d active incidents reported).", providerName, len(fetched))
	if err := r.updateConnectionStatus(ctx, kube, &conn, int32(len(fetched)), &now, "", true, "Synced", msg); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: requeue}, nil
}

func (r *OnCallConnectionReconciler) updateConnectionStatus(
	ctx context.Context,
	kube client.Client,
	conn *oncallv1alpha1.OnCallConnection,
	incidentCount int32,
	syncedAt *metav1.Time,
	lastErr string,
	ok bool,
	reason, message string,
) error {
	before := conn.Status.DeepCopy()

	conn.Status.IncidentCount = incidentCount
	conn.Status.LastError = lastErr
	if syncedAt != nil {
		conn.Status.LastSyncedAt = syncedAt
	}
	if ok {
		conn.Status.ObservedGeneration = conn.Generation
	}

	condStatus := metav1.ConditionFalse
	if ok {
		condStatus = metav1.ConditionTrue
	}
	meta.SetStatusCondition(&conn.Status.Conditions, metav1.Condition{
		Type:               oncallv1alpha1.ConditionValidated,
		Status:             condStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: conn.Generation,
	})
	meta.SetStatusCondition(&conn.Status.Conditions, metav1.Condition{
		Type:               oncallv1alpha1.ConditionReady,
		Status:             condStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: conn.Generation,
	})

	if statusEqual(before, &conn.Status) {
		return nil
	}
	return kube.Status().Update(ctx, conn)
}

func statusEqual(a, b *oncallv1alpha1.OnCallConnectionStatus) bool {
	if a.IncidentCount != b.IncidentCount || a.LastError != b.LastError || a.ObservedGeneration != b.ObservedGeneration {
		return false
	}
	if (a.LastSyncedAt == nil) != (b.LastSyncedAt == nil) {
		return false
	}
	if a.LastSyncedAt != nil && !a.LastSyncedAt.Time.Equal(b.LastSyncedAt.Time) {
		return false
	}
	if len(a.Conditions) != len(b.Conditions) {
		return false
	}
	for _, ca := range a.Conditions {
		cb := meta.FindStatusCondition(b.Conditions, ca.Type)
		if cb == nil || cb.Status != ca.Status || cb.Reason != ca.Reason || cb.Message != ca.Message || cb.ObservedGeneration != ca.ObservedGeneration {
			return false
		}
	}
	return true
}

// readProviderToken reads the API token from default/<name>. It relies on the
// scoped secrets permission claim (railgrid.ai/owner=oncall) and never logs or
// returns the secret value in error messages.
func readProviderToken(ctx context.Context, kube client.Client, name string) (string, error) {
	var secret corev1.Secret
	err := kube.Get(ctx, types.NamespacedName{Namespace: defaultSecretNamespace, Name: name}, &secret)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return "", fmt.Errorf("secret %s/%s not found (label it %s=%s)", defaultSecretNamespace, name, oncallv1alpha1.SecretOwnerLabel, oncallv1alpha1.SecretOwnerValue)
		}
		if apierrors.IsForbidden(err) {
			return "", fmt.Errorf("secret %s/%s is not accessible (ensure label %s=%s)", defaultSecretNamespace, name, oncallv1alpha1.SecretOwnerLabel, oncallv1alpha1.SecretOwnerValue)
		}
		return "", fmt.Errorf("failed reading secret %s/%s", defaultSecretNamespace, name)
	}
	if val := strings.TrimSpace(string(secret.Data["token"])); val != "" {
		return val, nil
	}
	if val := strings.TrimSpace(string(secret.Data["apiKey"])); val != "" {
		return val, nil
	}
	return "", fmt.Errorf("secret %s/%s must contain key \"token\" or \"apiKey\"", defaultSecretNamespace, name)
}
