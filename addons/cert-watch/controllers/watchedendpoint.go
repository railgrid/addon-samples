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

// Package controllers holds the cert-watch add-on's watch-driven reconcilers.
// They run over every workspace that bound the add-on, as the add-on.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	certsv1alpha1 "github.com/railgrid/addon-samples/addons/cert-watch/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/cert-watch/probe"
)

const errorBackoffDuration = 2 * time.Minute

// WatchedEndpointReconciler checks TLS endpoints on creation, spec updates,
// and scheduled requeues based on spec.checkIntervalMinutes.
type WatchedEndpointReconciler struct {
	manager mcmanager.Manager
	prober  probe.Prober
	now     func() time.Time
}

// SetupWatchedEndpoints registers the WatchedEndpoint reconciler on mgr.
func SetupWatchedEndpoints(mgr mcmanager.Manager) error {
	return SetupWatchedEndpointsWithProber(mgr, probe.NewMultiProber())
}

// SetupWatchedEndpointsWithProber registers the reconciler with a custom Prober.
func SetupWatchedEndpointsWithProber(mgr mcmanager.Manager, prober probe.Prober) error {
	return mcbuilder.ControllerManagedBy(mgr).
		Named("cert-watch-watchedendpoint").
		For(&certsv1alpha1.WatchedEndpoint{}).
		Complete(&WatchedEndpointReconciler{
			manager: mgr,
			prober:  prober,
			now:     time.Now,
		})
}

func (r *WatchedEndpointReconciler) currentTime() time.Time {
	if r.now != nil {
		return r.now().UTC()
	}
	return time.Now().UTC()
}

// CheckInterval returns the effective check interval duration for ep.
func CheckInterval(ep *certsv1alpha1.WatchedEndpoint) time.Duration {
	return time.Duration(ep.EffectiveCheckIntervalMinutes()) * time.Minute
}

// ShouldProbe reports whether ep should be probed right now and how long until the next check otherwise.
func ShouldProbe(ep *certsv1alpha1.WatchedEndpoint, now time.Time) (bool, time.Duration) {
	if ep.Status.LastCheckedAt == nil || ep.Status.ObservedGeneration != ep.Generation {
		return true, 0
	}
	interval := CheckInterval(ep)
	elapsed := now.Sub(ep.Status.LastCheckedAt.Time)
	if elapsed >= interval {
		return true, 0
	}
	return false, interval - elapsed
}

// NextRequeue returns the requeue duration after a probe completes.
// Unreachable probes back off faster than the regular interval.
func NextRequeue(ep *certsv1alpha1.WatchedEndpoint, res probe.Result) time.Duration {
	interval := CheckInterval(ep)
	if res.Health == certsv1alpha1.HealthUnreachable || res.Error != "" {
		if errorBackoffDuration < interval {
			return errorBackoffDuration
		}
	}
	return interval
}

// ApplyProbeResult writes the probe result and CertValid/Ready conditions onto ep.Status.
func ApplyProbeResult(ep *certsv1alpha1.WatchedEndpoint, res probe.Result) {
	checkedAt := metav1.NewTime(res.CheckedAt.UTC())
	ep.Status.Health = res.Health
	ep.Status.Subject = res.Subject
	ep.Status.Issuer = res.Issuer
	if res.NotBefore != nil {
		t := metav1.NewTime(res.NotBefore.UTC())
		ep.Status.NotBefore = &t
	} else {
		ep.Status.NotBefore = nil
	}
	if res.NotAfter != nil {
		t := metav1.NewTime(res.NotAfter.UTC())
		ep.Status.NotAfter = &t
	} else {
		ep.Status.NotAfter = nil
	}
	ep.Status.DaysRemaining = res.DaysRemaining
	ep.Status.SANs = res.SANs
	ep.Status.HTTPStatus = res.HTTPStatus
	ep.Status.ResolvedIPs = res.ResolvedIPs
	ep.Status.LastCheckedAt = &checkedAt
	ep.Status.LastError = res.Error
	ep.Status.ObservedGeneration = ep.Generation

	var certValidStatus metav1.ConditionStatus
	var certValidReason, certValidMsg string
	var readyStatus metav1.ConditionStatus
	var readyReason, readyMsg string

	switch res.Health {
	case certsv1alpha1.HealthHealthy:
		certValidStatus = metav1.ConditionTrue
		certValidReason = "Valid"
		certValidMsg = fmt.Sprintf("Certificate is valid for %d days.", res.DaysRemaining)
		readyStatus = metav1.ConditionTrue
		readyReason = "Healthy"
		readyMsg = fmt.Sprintf("Endpoint %s:%d certificate is healthy (%d days remaining).", res.Host, res.Port, res.DaysRemaining)
	case certsv1alpha1.HealthWarning:
		certValidStatus = metav1.ConditionTrue
		certValidReason = "ExpiringSoon"
		certValidMsg = fmt.Sprintf("Certificate expires in %d days (warn threshold: %d days).", res.DaysRemaining, ep.EffectiveWarnDays())
		readyStatus = metav1.ConditionFalse
		readyReason = "ExpiringSoon"
		readyMsg = fmt.Sprintf("Certificate expires in %d days.", res.DaysRemaining)
	case certsv1alpha1.HealthCritical:
		if res.DaysRemaining <= 0 {
			certValidStatus = metav1.ConditionFalse
			certValidReason = "Expired"
			certValidMsg = fmt.Sprintf("Certificate expired (%d days remaining).", res.DaysRemaining)
			readyStatus = metav1.ConditionFalse
			readyReason = "Expired"
			readyMsg = certValidMsg
		} else {
			certValidStatus = metav1.ConditionTrue
			certValidReason = "ExpiringCritical"
			certValidMsg = fmt.Sprintf("Certificate expires in %d days (critical threshold: %d days).", res.DaysRemaining, ep.EffectiveCriticalDays())
			readyStatus = metav1.ConditionFalse
			readyReason = "CriticalExpiry"
			readyMsg = certValidMsg
		}
	default:
		certValidStatus = metav1.ConditionFalse
		certValidReason = "Unreachable"
		if res.Error != "" {
			certValidMsg = res.Error
		} else {
			certValidMsg = fmt.Sprintf("Endpoint %s:%d is unreachable.", res.Host, res.Port)
		}
		readyStatus = metav1.ConditionFalse
		readyReason = "Unreachable"
		readyMsg = certValidMsg
	}

	if res.Error != "" && res.Health != certsv1alpha1.HealthUnreachable {
		readyStatus = metav1.ConditionFalse
		readyReason = "ProbeError"
		readyMsg = res.Error
	}

	meta.SetStatusCondition(&ep.Status.Conditions, metav1.Condition{
		Type:               certsv1alpha1.ConditionCertValid,
		Status:             certValidStatus,
		Reason:             certValidReason,
		Message:            certValidMsg,
		ObservedGeneration: ep.Generation,
	})
	meta.SetStatusCondition(&ep.Status.Conditions, metav1.Condition{
		Type:               certsv1alpha1.ConditionReady,
		Status:             readyStatus,
		Reason:             readyReason,
		Message:            readyMsg,
		ObservedGeneration: ep.Generation,
	})
}

// Reconcile probes a WatchedEndpoint when never checked, when its spec changed,
// or when its check interval elapsed, then requeues without background loops.
func (r *WatchedEndpointReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	client := workspace.GetClient()

	var ep certsv1alpha1.WatchedEndpoint
	if err := client.Get(ctx, req.NamespacedName, &ep); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	now := r.currentTime()
	due, remaining := ShouldProbe(&ep, now)
	if !due {
		return ctrl.Result{RequeueAfter: remaining}, nil
	}

	res := r.prober.Probe(ctx, probe.RequestFromEndpoint(&ep, now))
	ApplyProbeResult(&ep, res)
	if err := client.Status().Update(ctx, &ep); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: NextRequeue(&ep, res)}, nil
}
