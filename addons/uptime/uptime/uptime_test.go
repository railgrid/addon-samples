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

package uptime_test

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/uptime"
)

func intPtr(v int) *int { return &v }

func TestPercentile(t *testing.T) {
	if got := uptime.Percentile(nil, 95); got != 0 {
		t.Fatalf("empty percentile = %d, want 0", got)
	}
	vals := []int{100, 10, 50, 20, 40, 30, 60, 70, 80, 90}
	if got := uptime.Percentile(vals, 50); got != 50 {
		t.Fatalf("p50 = %d, want 50", got)
	}
	if got := uptime.Percentile(vals, 95); got != 100 {
		t.Fatalf("p95 = %d, want 100", got)
	}
	if got := uptime.Percentile(vals, 0); got != 10 {
		t.Fatalf("p0 = %d, want 10", got)
	}
}

func TestValidateCheck(t *testing.T) {
	c := uptime.Check{
		MonitorUID:  "uid-1",
		MonitorName: "api-health",
		Status:      "UP",
		LatencyMs:   42,
	}
	if err := uptime.ValidateCheck(&c); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Status != "up" || c.Region != "global" || c.ID == "" || c.CheckedAt.IsZero() {
		t.Fatalf("unexpected normalized check: %+v", c)
	}
	if err := uptime.ValidateCheck(&uptime.Check{MonitorUID: "u", MonitorName: "m", Status: "bad"}); err == nil {
		t.Fatal("expected error for invalid status")
	}
	if err := uptime.ValidateCheck(&uptime.Check{MonitorUID: "u", MonitorName: "m", Status: "up", LatencyMs: -1}); err == nil {
		t.Fatal("expected error for negative latency")
	}
}

func TestDeriveMetrics(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	policy := &uptimev1alpha1.AlertPolicy{
		Spec: uptimev1alpha1.AlertPolicySpec{
			DisplayName:       "Strict",
			FailureThreshold:  2,
			RecoveryThreshold: 2,
			LatencyBudgetMs:   200,
			Severity:          uptimev1alpha1.AlertSeverityCritical,
		},
	}

	mon := &uptimev1alpha1.UptimeMonitor{
		ObjectMeta: metav1.ObjectMeta{Name: "api"},
		Spec:       uptimev1alpha1.UptimeMonitorSpec{DisplayName: "API", CheckType: uptimev1alpha1.CheckTypeHTTP, Target: "https://example.com"},
	}

	// Empty -> unknown
	empty := uptime.DeriveMetrics(mon, nil, policy, false, now)
	if empty.State != uptimev1alpha1.MonitorStateUnknown || empty.Uptime30d != "—" {
		t.Fatalf("empty = %+v", empty)
	}

	// Paused overrides checks
	pausedMon := mon.DeepCopy()
	pausedMon.Spec.Paused = true
	paused := uptime.DeriveMetrics(pausedMon, []uptime.Check{
		{Status: uptime.CheckStatusDown, LatencyMs: 50, CheckedAt: now.Add(-time.Minute)},
	}, policy, false, now)
	if paused.State != uptimev1alpha1.MonitorStatePaused {
		t.Fatalf("paused = %+v", paused)
	}

	// Two consecutive downs -> down
	down := uptime.DeriveMetrics(mon, []uptime.Check{
		{Status: uptime.CheckStatusUp, LatencyMs: 50, CheckedAt: now.Add(-3 * time.Minute), SSLDaysRemaining: intPtr(45)},
		{Status: uptime.CheckStatusDown, LatencyMs: 120, StatusCode: 503, CheckedAt: now.Add(-2 * time.Minute)},
		{Status: uptime.CheckStatusDown, LatencyMs: 130, StatusCode: 503, CheckedAt: now.Add(-1 * time.Minute)},
	}, policy, false, now)
	if down.State != uptimev1alpha1.MonitorStateDown || down.ConsecutiveFailures != 2 || down.SSLDaysRemaining == nil || *down.SSLDaysRemaining != 45 {
		t.Fatalf("down = %+v", down)
	}
	if down.Uptime24h != "33.33%" || down.Uptime30d != "33.33%" {
		t.Fatalf("uptime strings = %s / %s", down.Uptime24h, down.Uptime30d)
	}

	// Maintenance window suppresses down -> degraded
	maint := uptime.DeriveMetrics(mon, []uptime.Check{
		{Status: uptime.CheckStatusDown, LatencyMs: 120, CheckedAt: now.Add(-2 * time.Minute)},
		{Status: uptime.CheckStatusDown, LatencyMs: 130, CheckedAt: now.Add(-1 * time.Minute)},
	}, policy, true, now)
	if maint.State != uptimev1alpha1.MonitorStateDegraded {
		t.Fatalf("maintenance state = %s, want degraded", maint.State)
	}

	// Latency budget breach -> degraded
	slow := uptime.DeriveMetrics(mon, []uptime.Check{
		{Status: uptime.CheckStatusUp, LatencyMs: 250, CheckedAt: now.Add(-1 * time.Minute)},
	}, policy, false, now)
	if slow.State != uptimev1alpha1.MonitorStateDegraded {
		t.Fatalf("slow state = %s, want degraded", slow.State)
	}

	// Recovery threshold: 1 up after down -> degraded
	downMon := mon.DeepCopy()
	downMon.Status.State = uptimev1alpha1.MonitorStateDown
	recovering := uptime.DeriveMetrics(downMon, []uptime.Check{
		{Status: uptime.CheckStatusUp, LatencyMs: 40, CheckedAt: now.Add(-1 * time.Minute)},
	}, policy, false, now)
	if recovering.State != uptimev1alpha1.MonitorStateDegraded {
		t.Fatalf("recovering state = %s, want degraded", recovering.State)
	}

	// Fresh down check resets acknowledged
	ackMon := mon.DeepCopy()
	prev := metav1.NewTime(now.Add(-5 * time.Minute))
	ackMon.Status.LastCheckedAt = &prev
	ackMon.Status.Acknowledged = true
	reopened := uptime.DeriveMetrics(ackMon, []uptime.Check{
		{Status: uptime.CheckStatusDown, LatencyMs: 80, CheckedAt: now.Add(-1 * time.Minute)},
	}, policy, false, now)
	if reopened.Acknowledged {
		t.Fatal("expected acknowledged to reset on fresh down check")
	}
}

func TestMaintenanceWindowMatching(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	windows := []uptimev1alpha1.MaintenanceWindow{
		{
			Spec: uptimev1alpha1.MaintenanceWindowSpec{
				Status:      uptimev1alpha1.MaintenanceActive,
				MonitorRefs: []string{"db-tcp"},
				StartsAt:    metav1.NewTime(now.Add(-time.Hour)),
				EndsAt:      metav1.NewTime(now.Add(time.Hour)),
			},
		},
	}
	if !uptime.IsMonitorInMaintenance(windows, "db-tcp", now) {
		t.Fatal("expected db-tcp in maintenance")
	}
	if uptime.IsMonitorInMaintenance(windows, "api-http", now) {
		t.Fatal("expected api-http not in maintenance")
	}
	windows[0].Spec.MonitorRefs = nil
	if !uptime.IsMonitorInMaintenance(windows, "api-http", now) {
		t.Fatal("expected empty MonitorRefs to match all monitors")
	}
}

func TestEscapeLikePattern(t *testing.T) {
	got := uptime.EscapeLikePattern(`100%_done\now`)
	want := `100\%\_done\\now`
	if got != want {
		t.Fatalf("EscapeLikePattern = %q, want %q", got, want)
	}
}

func TestPercentileP99(t *testing.T) {
	vals := make([]int, 100)
	for i := range vals {
		vals[i] = i + 1
	}
	if got := uptime.Percentile(vals, 99); got != 99 {
		t.Fatalf("p99 = %d, want 99", got)
	}
}
