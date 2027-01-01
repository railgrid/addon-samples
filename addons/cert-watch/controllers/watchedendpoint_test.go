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
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	certsv1alpha1 "github.com/railgrid/addon-samples/addons/cert-watch/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/cert-watch/probe"
)

func TestShouldProbeAndRequeue(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	ep := &certsv1alpha1.WatchedEndpoint{
		ObjectMeta: metav1.ObjectMeta{Name: "api", Generation: 1},
		Spec:       certsv1alpha1.WatchedEndpointSpec{Host: "api.example.com", CheckIntervalMinutes: 30},
	}

	if due, _ := ShouldProbe(ep, now); !due {
		t.Fatalf("expected unchecked endpoint to be due")
	}

	last := metav1.NewTime(now.Add(-10 * time.Minute))
	ep.Status.LastCheckedAt = &last
	ep.Status.ObservedGeneration = 1
	due, remaining := ShouldProbe(ep, now)
	if due {
		t.Fatalf("expected recently checked endpoint not to be due")
	}
	if remaining != 20*time.Minute {
		t.Fatalf("expected 20m remaining, got %v", remaining)
	}

	ep.Generation = 2
	if due, _ := ShouldProbe(ep, now); !due {
		t.Fatalf("expected new generation to trigger immediate probe")
	}

	ep.Generation = 1
	old := metav1.NewTime(now.Add(-31 * time.Minute))
	ep.Status.LastCheckedAt = &old
	if due, _ := ShouldProbe(ep, now); !due {
		t.Fatalf("expected elapsed interval to trigger probe")
	}

	if got := NextRequeue(ep, probe.Result{Health: certsv1alpha1.HealthHealthy}); got != 30*time.Minute {
		t.Fatalf("expected 30m requeue for healthy endpoint, got %v", got)
	}
	if got := NextRequeue(ep, probe.Result{Health: certsv1alpha1.HealthUnreachable, Error: "timeout"}); got != errorBackoffDuration {
		t.Fatalf("expected %v backoff for unreachable endpoint, got %v", errorBackoffDuration, got)
	}
}

func TestApplyProbeResultConditionsAndTransitions(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	nb := now.Add(-30 * 24 * time.Hour)
	na := now.Add(18 * 24 * time.Hour)

	ep := &certsv1alpha1.WatchedEndpoint{
		ObjectMeta: metav1.ObjectMeta{Name: "staging", Generation: 3},
		Spec: certsv1alpha1.WatchedEndpointSpec{
			Host:                     "staging.example.com",
			Port:                     443,
			WarnDaysBeforeExpiry:     30,
			CriticalDaysBeforeExpiry: 7,
		},
	}

	ApplyProbeResult(ep, probe.Result{
		Host:          "staging.example.com",
		Port:          443,
		Health:        certsv1alpha1.HealthWarning,
		Subject:       "staging.example.com",
		Issuer:        "Demo CA",
		NotBefore:     &nb,
		NotAfter:      &na,
		DaysRemaining: 18,
		SANs:          []string{"staging.example.com"},
		ResolvedIPs:   []string{"203.0.113.20"},
		HTTPStatus:    200,
		CheckedAt:     now,
	})

	if ep.Status.Health != certsv1alpha1.HealthWarning || ep.Status.DaysRemaining != 18 || ep.Status.ObservedGeneration != 3 {
		t.Fatalf("unexpected status after warning probe: %+v", ep.Status)
	}
	if cond := meta.FindStatusCondition(ep.Status.Conditions, certsv1alpha1.ConditionCertValid); cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected CertValid=True for warning cert, got %+v", cond)
	}
	if cond := meta.FindStatusCondition(ep.Status.Conditions, certsv1alpha1.ConditionReady); cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != "ExpiringSoon" {
		t.Fatalf("expected Ready=False/ExpiringSoon, got %+v", cond)
	}

	// Transition to expired critical cert.
	ApplyProbeResult(ep, probe.Result{
		Host:          "staging.example.com",
		Port:          443,
		Health:        certsv1alpha1.HealthCritical,
		DaysRemaining: -1,
		CheckedAt:     now,
	})
	if cond := meta.FindStatusCondition(ep.Status.Conditions, certsv1alpha1.ConditionCertValid); cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != "Expired" {
		t.Fatalf("expected CertValid=False/Expired, got %+v", cond)
	}
}
