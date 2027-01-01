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

package gates

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	releasesv1alpha1 "github.com/railgrid/addon-samples/addons/release-gates/apis/v1alpha1"
)

func makeFreeze(name string, envs, services []string, starts, ends time.Time, reason string) releasesv1alpha1.FreezeWindow {
	return releasesv1alpha1.FreezeWindow{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: releasesv1alpha1.FreezeWindowSpec{
			Environments: envs,
			Services:     services,
			StartsAt:     metav1.NewTime(starts),
			EndsAt:       metav1.NewTime(ends),
			Reason:       reason,
		},
	}
}

func makeOverride(name, freezeRef, env, service, phase string, expires time.Time) releasesv1alpha1.DeployOverride {
	exp := metav1.NewTime(expires)
	return releasesv1alpha1.DeployOverride{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: releasesv1alpha1.DeployOverrideSpec{
			FreezeRef:   freezeRef,
			Environment: env,
			Service:     service,
		},
		Status: releasesv1alpha1.DeployOverrideStatus{
			Phase:     phase,
			ExpiresAt: &exp,
		},
	}
}

func TestFreezePhaseAtTransitions(t *testing.T) {
	start := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	fw := makeFreeze("q4-freeze", []string{"prod"}, nil, start, end, "peak traffic")

	// Before start -> Scheduled, exact requeue until startsAt
	phase, active, next, hasNext := FreezePhaseAt(start.Add(-15*time.Minute), &fw)
	if phase != releasesv1alpha1.FreezePhaseScheduled || active || !hasNext || next != 15*time.Minute {
		t.Fatalf("expected Scheduled/false/15m/true, got %q/%v/%v/%v", phase, active, next, hasNext)
	}

	// At start -> Active, exact requeue until endsAt
	phase, active, next, hasNext = FreezePhaseAt(start, &fw)
	if phase != releasesv1alpha1.FreezePhaseActive || !active || !hasNext || next != 2*time.Hour {
		t.Fatalf("expected Active/true/2h/true, got %q/%v/%v/%v", phase, active, next, hasNext)
	}

	// Midway -> Active, exact requeue remaining
	phase, active, next, hasNext = FreezePhaseAt(start.Add(90*time.Minute), &fw)
	if phase != releasesv1alpha1.FreezePhaseActive || !active || !hasNext || next != 30*time.Minute {
		t.Fatalf("expected Active/true/30m/true, got %q/%v/%v/%v", phase, active, next, hasNext)
	}

	// At end -> Ended, no requeue
	phase, active, next, hasNext = FreezePhaseAt(end, &fw)
	if phase != releasesv1alpha1.FreezePhaseEnded || active || hasNext || next != 0 {
		t.Fatalf("expected Ended/false/0/false, got %q/%v/%v/%v", phase, active, next, hasNext)
	}

	// Invalid window (endsAt <= startsAt)
	invalid := makeFreeze("bad", []string{"prod"}, nil, end, start, "")
	phase, active, _, hasNext = FreezePhaseAt(start, &invalid)
	if phase != "" || active || hasNext {
		t.Fatalf("expected invalid window to return empty/false/false, got %q/%v/%v", phase, active, hasNext)
	}
}

func TestEvaluateFreezeBlocksAndOverrideUnblocksAndExpires(t *testing.T) {
	base := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	fw := makeFreeze("holiday", []string{"prod"}, []string{"payments", "billing"}, base, base.Add(4*time.Hour), "holiday code freeze")

	// Before freeze -> allowed
	dec := Evaluate(base.Add(-time.Minute), "prod", "payments", []releasesv1alpha1.FreezeWindow{fw}, nil)
	if !dec.Allowed {
		t.Fatalf("expected allowed before freeze, got %+v", dec)
	}

	// During freeze, matching env & service -> blocked
	now := base.Add(30 * time.Minute)
	dec = Evaluate(now, "prod", "payments", []releasesv1alpha1.FreezeWindow{fw}, nil)
	if dec.Allowed || dec.BlockedByFreeze != "holiday" {
		t.Fatalf("expected blocked by holiday, got %+v", dec)
	}

	// During freeze, non-matching service -> allowed
	dec = Evaluate(now, "prod", "docs", []releasesv1alpha1.FreezeWindow{fw}, nil)
	if !dec.Allowed {
		t.Fatalf("expected allowed for unlisted service, got %+v", dec)
	}

	// During freeze, non-matching env -> allowed
	dec = Evaluate(now, "staging", "payments", []releasesv1alpha1.FreezeWindow{fw}, nil)
	if !dec.Allowed {
		t.Fatalf("expected allowed for staging, got %+v", dec)
	}

	// Pending override does not unblock
	pending := makeOverride("ovr-pending", "holiday", "prod", "payments", releasesv1alpha1.OverridePhasePending, now.Add(time.Hour))
	dec = Evaluate(now, "prod", "payments", []releasesv1alpha1.FreezeWindow{fw}, []releasesv1alpha1.DeployOverride{pending})
	if dec.Allowed {
		t.Fatalf("expected pending override not to unblock, got %+v", dec)
	}

	// Approved unexpired override unblocks
	approved := makeOverride("ovr-hotfix", "holiday", "prod", "payments", releasesv1alpha1.OverridePhaseApproved, now.Add(time.Hour))
	dec = Evaluate(now, "prod", "payments", []releasesv1alpha1.FreezeWindow{fw}, []releasesv1alpha1.DeployOverride{approved})
	if !dec.Allowed || dec.OverriddenBy != "ovr-hotfix" {
		t.Fatalf("expected allowed via ovr-hotfix, got %+v", dec)
	}

	// Once override TTL expires (now >= expiresAt), deploy is re-blocked
	dec = Evaluate(now.Add(time.Hour), "prod", "payments", []releasesv1alpha1.FreezeWindow{fw}, []releasesv1alpha1.DeployOverride{approved})
	if dec.Allowed || dec.BlockedByFreeze != "holiday" {
		t.Fatalf("expected re-blocked after override expiry, got %+v", dec)
	}

	// After freeze ends -> allowed
	dec = Evaluate(base.Add(4*time.Hour), "prod", "payments", []releasesv1alpha1.FreezeWindow{fw}, nil)
	if !dec.Allowed {
		t.Fatalf("expected allowed after freeze ends, got %+v", dec)
	}
}

func TestEvaluateAllServicesFreezeAndMultipleFreezes(t *testing.T) {
	base := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	fwAll := makeFreeze("a-global", []string{"prod"}, nil, base, base.Add(time.Hour), "")
	fwPayments := makeFreeze("b-payments", []string{"prod"}, []string{"payments"}, base, base.Add(time.Hour), "")
	ovrGlobal := makeOverride("ovr-global", "a-global", "prod", "", releasesv1alpha1.OverridePhaseApproved, base.Add(30*time.Minute))

	now := base.Add(10 * time.Minute)
	// Override only covers a-global; b-payments still blocks prod/payments
	dec := Evaluate(now, "prod", "payments", []releasesv1alpha1.FreezeWindow{fwAll, fwPayments}, []releasesv1alpha1.DeployOverride{ovrGlobal})
	if dec.Allowed || dec.BlockedByFreeze != "b-payments" {
		t.Fatalf("expected blocked by b-payments, got %+v", dec)
	}
	// prod/api is only covered by a-global, which IS overridden
	dec = Evaluate(now, "prod", "api", []releasesv1alpha1.FreezeWindow{fwAll, fwPayments}, []releasesv1alpha1.DeployOverride{ovrGlobal})
	if !dec.Allowed || dec.OverriddenBy != "ovr-global" {
		t.Fatalf("expected allowed for prod/api via ovr-global, got %+v", dec)
	}
}
