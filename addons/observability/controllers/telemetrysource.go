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
	"strings"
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

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/monitors"
	"github.com/railgrid/addon-samples/addons/observability/providers"
)

// Finalizer holds a TelemetrySource until its derived monitor rows are deleted
// from Postgres.
const Finalizer = "observability.samples.railgrid.ai/monitors"

const errorRequeueDelay = 1 * time.Minute

// TelemetrySourceReconciler polls external telemetry providers into Postgres on
// RequeueAfter(pollIntervalMinutes) and cleans up rows on delete.
type TelemetrySourceReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupTelemetrySources registers the TelemetrySource reconciler on mgr.
func SetupTelemetrySources(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("telemetrysource").
			For(&obsv1alpha1.TelemetrySource{}).
			Complete(&TelemetrySourceReconciler{manager: mgr, db: db})
	}
}

func (r *TelemetrySourceReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var src obsv1alpha1.TelemetrySource
	if err := kube.Get(ctx, req.NamespacedName, &src); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !src.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&src, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := monitors.DeleteForSource(ctx, ws, string(src.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&src, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &src)
	}
	if controllerutil.AddFinalizer(&src, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &src)
	}

	interval := pollInterval(src.Spec.PollIntervalMinutes)
	providerKind := strings.ToLower(strings.TrimSpace(src.Spec.Provider))
	if providerKind == "" {
		providerKind = obsv1alpha1.ProviderMock
	}

	if err := validateSourceSpec(&src, providerKind); err != nil {
		_ = setSourceError(ctx, kube, &src, metav1.ConditionFalse, "InvalidSpec", err.Error(), false)
		return ctrl.Result{}, nil
	}
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               obsv1alpha1.ConditionValidated,
		Status:             metav1.ConditionTrue,
		Reason:             "Valid",
		Message:            fmt.Sprintf("Provider %s configuration is valid.", providerKind),
		ObservedGeneration: src.Generation,
	})

	creds, err := ReadCredentials(ctx, kube, src.Spec.SecretRef)
	if err != nil {
		_ = setSourceError(ctx, kube, &src, metav1.ConditionTrue, "SecretUnavailable", err.Error(), true)
		return ctrl.Result{RequeueAfter: errorRequeueDelay}, nil
	}

	prov, err := providers.New(providerKind, src.Spec.BaseURL, creds, nil)
	if err != nil {
		msg := providers.RedactSecrets(err.Error(), creds)
		_ = setSourceError(ctx, kube, &src, metav1.ConditionFalse, "InvalidProvider", msg, true)
		return ctrl.Result{RequeueAfter: errorRequeueDelay}, nil
	}

	fetched, err := prov.ListMonitors(ctx)
	if err != nil {
		msg := providers.RedactSecrets(err.Error(), creds)
		_ = setSourceError(ctx, kube, &src, metav1.ConditionTrue, "PollFailed", msg, true)
		return ctrl.Result{RequeueAfter: errorRequeueDelay}, nil
	}

	if err := monitors.ReplaceForSource(ctx, ws, string(src.UID), src.Name, fetched); err != nil {
		_ = setSourceError(ctx, kube, &src, metav1.ConditionTrue, "DatabaseUnavailable", "Could not persist synced monitors; retrying.", true)
		return ctrl.Result{RequeueAfter: errorRequeueDelay}, nil
	}

	firing := int32(0)
	for _, m := range fetched {
		if providers.NormalizeState(m.State) == providers.StateAlert {
			firing++
		}
	}
	now := metav1.NewTime(time.Now().UTC())
	src.Status.MonitorCount = int32(len(fetched))
	src.Status.FiringCount = firing
	src.Status.LastSyncedAt = &now
	src.Status.LastError = ""
	src.Status.ObservedGeneration = src.Generation
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               obsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            fmt.Sprintf("Synced %d monitors (%d firing) from %s.", len(fetched), firing, providerKind),
		ObservedGeneration: src.Generation,
	})
	if err := kube.Status().Update(ctx, &src); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: interval}, nil
}

func pollInterval(minutes int32) time.Duration {
	if minutes < 1 {
		minutes = 5
	}
	return time.Duration(minutes) * time.Minute
}

func validateSourceSpec(src *obsv1alpha1.TelemetrySource, providerKind string) error {
	switch providerKind {
	case obsv1alpha1.ProviderMock:
		return nil
	case obsv1alpha1.ProviderPrometheus:
		if strings.TrimSpace(src.Spec.BaseURL) == "" {
			return fmt.Errorf("prometheus provider requires spec.baseURL")
		}
		return nil
	case obsv1alpha1.ProviderDatadog:
		if strings.TrimSpace(src.Spec.SecretRef) == "" {
			return fmt.Errorf("datadog provider requires spec.secretRef")
		}
		return nil
	default:
		return fmt.Errorf("unsupported provider %q", providerKind)
	}
}

func setSourceError(ctx context.Context, kube client.Client, src *obsv1alpha1.TelemetrySource, validated metav1.ConditionStatus, reason, msg string, alreadyValidated bool) error {
	if !alreadyValidated {
		meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
			Type:               obsv1alpha1.ConditionValidated,
			Status:             validated,
			Reason:             reason,
			Message:            msg,
			ObservedGeneration: src.Generation,
		})
	}
	src.Status.LastError = msg
	src.Status.ObservedGeneration = src.Generation
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               obsv1alpha1.ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             reason,
		Message:            msg,
		ObservedGeneration: src.Generation,
	})
	return kube.Status().Update(ctx, src)
}
