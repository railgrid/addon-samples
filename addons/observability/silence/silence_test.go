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

package silence_test

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/silence"
)

func TestSilenceStateMachineAndTTL(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sr := &obsv1alpha1.SilenceRequest{
		ObjectMeta: metav1.ObjectMeta{Name: "sil-1", Generation: 1},
		Spec: obsv1alpha1.SilenceRequestSpec{
			SourceRef:       "demo",
			MonitorID:       "mon-api-5xx",
			DurationMinutes: 45,
			Reason:          "deploy rollback",
		},
	}

	// Empty phase initializes to PendingApproval.
	changed, requeue := silence.EvaluateReconcile(sr, now)
	if !changed || requeue != 0 || sr.Status.Phase != obsv1alpha1.SilencePhasePendingApproval {
		t.Fatalf("expected PendingApproval init, got changed=%v requeue=%v phase=%s", changed, requeue, sr.Status.Phase)
	}

	// Cannot revoke while pending.
	if err := silence.Revoke(sr, "nope"); err == nil {
		t.Fatalf("expected revoking PendingApproval to fail")
	}

	// Approve transitions PendingApproval -> Active and sets expiresAt.
	if err := silence.Approve(sr, "alice", "approved for rollback", now); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if sr.Status.Phase != obsv1alpha1.SilencePhaseActive || sr.Status.ApprovedBy != "alice" || sr.Status.ExpiresAt == nil {
		t.Fatalf("unexpected status after approve: %+v", sr.Status)
	}
	if !sr.Status.ExpiresAt.Time.Equal(now.Add(45 * time.Minute)) {
		t.Fatalf("expected expiresAt %v, got %v", now.Add(45*time.Minute), sr.Status.ExpiresAt.Time)
	}

	// Double-approve fails.
	if err := silence.Approve(sr, "bob", "again", now); err == nil {
		t.Fatalf("expected approving Active silence to fail")
	}

	// Before expiry, reconciler returns remaining TTL.
	changed, requeue = silence.EvaluateReconcile(sr, now.Add(15*time.Minute))
	if changed || requeue != 30*time.Minute {
		t.Fatalf("expected requeue in 30m, got changed=%v requeue=%v", changed, requeue)
	}

	// After expiry, reconciler marks Expired.
	changed, requeue = silence.EvaluateReconcile(sr, now.Add(46*time.Minute))
	if !changed || requeue != 0 || sr.Status.Phase != obsv1alpha1.SilencePhaseExpired {
		t.Fatalf("expected Expired after TTL, got changed=%v requeue=%v phase=%s", changed, requeue, sr.Status.Phase)
	}
}

func TestRejectAndRevoke(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	srReject := &obsv1alpha1.SilenceRequest{
		ObjectMeta: metav1.ObjectMeta{Name: "sil-rej", Generation: 1},
		Spec:       obsv1alpha1.SilenceRequestSpec{SourceRef: "demo", MonitorID: "m1", Reason: "noisy"},
	}
	if err := silence.Reject(srReject, "  "); err == nil {
		t.Fatalf("expected empty reject note to fail")
	}
	if err := silence.Reject(srReject, "keep alert active during peak"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if srReject.Status.Phase != obsv1alpha1.SilencePhaseRejected {
		t.Fatalf("expected Rejected phase, got %s", srReject.Status.Phase)
	}

	srRevoke := &obsv1alpha1.SilenceRequest{
		ObjectMeta: metav1.ObjectMeta{Name: "sil-rev", Generation: 1},
		Spec:       obsv1alpha1.SilenceRequestSpec{SourceRef: "demo", MonitorID: "m2", Reason: "maint", DurationMinutes: 999},
	}
	if err := silence.Approve(srRevoke, "ops", "ok", now); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	// Duration clamped to 480 minutes max.
	if got := srRevoke.Status.ExpiresAt.Sub(now); got != 480*time.Minute {
		t.Fatalf("expected clamped 480m duration, got %v", got)
	}
	if err := silence.Revoke(srRevoke, "maintenance finished early"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if srRevoke.Status.Phase != obsv1alpha1.SilencePhaseRevoked {
		t.Fatalf("expected Revoked phase, got %s", srRevoke.Status.Phase)
	}
}
