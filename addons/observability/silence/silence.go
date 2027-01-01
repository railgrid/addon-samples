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

// Package silence implements the SilenceRequest approval and TTL expiry state
// machine shared by verbs, reconcilers, and unit tests.
package silence

import (
	"fmt"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
)

const (
	// DefaultDurationMinutes is applied when spec.durationMinutes is unset.
	DefaultDurationMinutes = 30
	// MaxDurationMinutes caps how long a silence can stay Active.
	MaxDurationMinutes = 480
)

// EffectiveDuration returns the clamped silence duration in minutes.
func EffectiveDuration(minutes int32) time.Duration {
	if minutes <= 0 {
		minutes = DefaultDurationMinutes
	}
	if minutes > MaxDurationMinutes {
		minutes = MaxDurationMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// EffectivePhase returns the normalized current phase of a SilenceRequest.
func EffectivePhase(sr *obsv1alpha1.SilenceRequest) string {
	if sr == nil || sr.Status.Phase == "" {
		return obsv1alpha1.SilencePhasePendingApproval
	}
	return sr.Status.Phase
}

// Approve transitions a PendingApproval SilenceRequest to Active.
func Approve(sr *obsv1alpha1.SilenceRequest, approver, note string, now time.Time) error {
	phase := EffectivePhase(sr)
	if phase != obsv1alpha1.SilencePhasePendingApproval {
		return fmt.Errorf("silence request is in phase %s; only PendingApproval requests can be approved", phase)
	}
	if strings.TrimSpace(approver) == "" {
		approver = "operator"
	}
	nowUTC := now.UTC()
	expires := nowUTC.Add(EffectiveDuration(sr.Spec.DurationMinutes))
	approvedAt := metav1.NewTime(nowUTC)
	expiresAt := metav1.NewTime(expires)

	sr.Status.Phase = obsv1alpha1.SilencePhaseActive
	sr.Status.ApprovedBy = approver
	sr.Status.ApprovedAt = &approvedAt
	sr.Status.ExpiresAt = &expiresAt
	sr.Status.DecisionNote = strings.TrimSpace(note)
	sr.Status.ObservedGeneration = sr.Generation
	if sr.Status.ExternalSilenceID == "" {
		sr.Status.ExternalSilenceID = fmt.Sprintf("sil-%s-%d", sr.Name, nowUTC.Unix())
	}
	meta.SetStatusCondition(&sr.Status.Conditions, metav1.Condition{
		Type:               obsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Approved",
		Message:            fmt.Sprintf("Approved by %s until %s.", approver, expires.Format(time.RFC3339)),
		ObservedGeneration: sr.Generation,
	})
	return nil
}

// Reject transitions a PendingApproval SilenceRequest to Rejected.
func Reject(sr *obsv1alpha1.SilenceRequest, note string) error {
	phase := EffectivePhase(sr)
	if phase != obsv1alpha1.SilencePhasePendingApproval {
		return fmt.Errorf("silence request is in phase %s; only PendingApproval requests can be rejected", phase)
	}
	trimmed := strings.TrimSpace(note)
	if trimmed == "" {
		return fmt.Errorf("reject requires a non-empty note")
	}
	sr.Status.Phase = obsv1alpha1.SilencePhaseRejected
	sr.Status.DecisionNote = trimmed
	sr.Status.ObservedGeneration = sr.Generation
	meta.SetStatusCondition(&sr.Status.Conditions, metav1.Condition{
		Type:               obsv1alpha1.ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             "Rejected",
		Message:            trimmed,
		ObservedGeneration: sr.Generation,
	})
	return nil
}

// Revoke transitions an Active SilenceRequest to Revoked.
func Revoke(sr *obsv1alpha1.SilenceRequest, note string) error {
	phase := EffectivePhase(sr)
	if phase != obsv1alpha1.SilencePhaseActive {
		return fmt.Errorf("silence request is in phase %s; only Active silences can be revoked", phase)
	}
	trimmed := strings.TrimSpace(note)
	if trimmed == "" {
		trimmed = "Revoked by operator."
	}
	sr.Status.Phase = obsv1alpha1.SilencePhaseRevoked
	sr.Status.DecisionNote = trimmed
	sr.Status.ObservedGeneration = sr.Generation
	meta.SetStatusCondition(&sr.Status.Conditions, metav1.Condition{
		Type:               obsv1alpha1.ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             "Revoked",
		Message:            trimmed,
		ObservedGeneration: sr.Generation,
	})
	return nil
}

// EvaluateReconcile computes the next status mutation and optional TTL requeue
// duration for a SilenceRequest. It never writes to kcp itself.
func EvaluateReconcile(sr *obsv1alpha1.SilenceRequest, now time.Time) (changed bool, requeueAfter time.Duration) {
	nowUTC := now.UTC()
	phase := sr.Status.Phase
	if phase == "" {
		sr.Status.Phase = obsv1alpha1.SilencePhasePendingApproval
		sr.Status.ObservedGeneration = sr.Generation
		meta.SetStatusCondition(&sr.Status.Conditions, metav1.Condition{
			Type:               obsv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "AwaitingApproval",
			Message:            "Waiting for human operator approval.",
			ObservedGeneration: sr.Generation,
		})
		return true, 0
	}

	if phase == obsv1alpha1.SilencePhaseActive && sr.Status.ExpiresAt != nil {
		remaining := sr.Status.ExpiresAt.Time.UTC().Sub(nowUTC)
		if remaining <= 0 {
			sr.Status.Phase = obsv1alpha1.SilencePhaseExpired
			sr.Status.ObservedGeneration = sr.Generation
			meta.SetStatusCondition(&sr.Status.Conditions, metav1.Condition{
				Type:               obsv1alpha1.ConditionReady,
				Status:             metav1.ConditionFalse,
				Reason:             "Expired",
				Message:            fmt.Sprintf("Silence expired at %s.", sr.Status.ExpiresAt.Time.UTC().Format(time.RFC3339)),
				ObservedGeneration: sr.Generation,
			})
			return true, 0
		}
		if sr.Status.ObservedGeneration != sr.Generation {
			sr.Status.ObservedGeneration = sr.Generation
			return true, remaining
		}
		return false, remaining
	}

	if sr.Status.ObservedGeneration != sr.Generation {
		sr.Status.ObservedGeneration = sr.Generation
		return true, 0
	}
	return false, 0
}
