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

package statuspage_test

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
)

func TestValidation(t *testing.T) {
	for _, s := range []string{"operational", "degraded", "partial_outage", "major_outage", "maintenance"} {
		if err := statuspage.ValidateComponentStatus(s); err != nil {
			t.Errorf("ValidateComponentStatus(%q): %v", s, err)
		}
	}
	if err := statuspage.ValidateComponentStatus("broken"); err == nil {
		t.Fatal("expected error for invalid component status")
	}
	if err := statuspage.ValidateIncidentImpact("critical"); err != nil {
		t.Fatal(err)
	}
	if err := statuspage.ValidateIncidentImpact("catastrophic"); err == nil {
		t.Fatal("expected error for invalid impact")
	}
	if err := statuspage.ValidateIncidentStatus("monitoring"); err != nil {
		t.Fatal(err)
	}
	if err := statuspage.ValidateIncidentStatus("closed"); err == nil {
		t.Fatal("expected error for invalid incident status")
	}
	if err := statuspage.ValidateMaintenanceStatus("in_progress"); err != nil {
		t.Fatal(err)
	}
	if err := statuspage.ValidateMaintenanceStatus("paused"); err == nil {
		t.Fatal("expected error for invalid maintenance status")
	}
	if _, err := statuspage.ValidateUptimeSample("2026-12-01", 99.95, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := statuspage.ValidateUptimeSample("bad-date", 99.95, 0, 0); err == nil {
		t.Fatal("expected error for invalid date")
	}
	if _, err := statuspage.ValidateUptimeSample("2026-12-01", 101, 0, 0); err == nil {
		t.Fatal("expected error for >100 uptime")
	}
	if _, err := statuspage.ValidateUptimeSample("2026-12-01", 99, -5, 0); err == nil {
		t.Fatal("expected error for negative downtime")
	}
}

func TestRollupStatus(t *testing.T) {
	if got := statuspage.RollupStatus(nil); got != statusv1alpha1.ComponentOperational {
		t.Fatalf("empty rollup = %q", got)
	}
	if got := statuspage.RollupStatus([]string{"operational", "maintenance"}); got != "maintenance" {
		t.Fatalf("maintenance rollup = %q", got)
	}
	if got := statuspage.RollupStatus([]string{"operational", "degraded", "partial_outage"}); got != "partial_outage" {
		t.Fatalf("partial_outage rollup = %q", got)
	}
	if got := statuspage.RollupStatus([]string{"degraded", "major_outage", "maintenance"}); got != "major_outage" {
		t.Fatalf("major_outage rollup = %q", got)
	}
}

func TestComputeUptimeStats(t *testing.T) {
	ref := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	samples := []statuspage.DailyUptime{
		{Day: ref.AddDate(0, 0, -50).Format("2006-01-02"), UptimePct: 90.0},
		{Day: ref.AddDate(0, 0, -10).Format("2006-01-02"), UptimePct: 100.0},
		{Day: ref.AddDate(0, 0, -1).Format("2006-01-02"), UptimePct: 98.0},
	}
	stats := statuspage.ComputeUptimeStats(samples, ref)
	if stats.Uptime30d != "99.000%" {
		t.Fatalf("uptime30d = %q, want 99.000%%", stats.Uptime30d)
	}
	if stats.Uptime90d != "96.000%" {
		t.Fatalf("uptime90d = %q, want 96.000%%", stats.Uptime90d)
	}
}

func TestDurationMinutes(t *testing.T) {
	start := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	resolved := start.Add(47*time.Minute + 30*time.Second)
	if got := statuspage.DurationMinutes(&start, &resolved, start.Add(2*time.Hour)); got != 47 {
		t.Fatalf("resolved duration = %d, want 47", got)
	}
	if got := statuspage.DurationMinutes(&start, nil, start.Add(15*time.Minute)); got != 15 {
		t.Fatalf("active duration = %d, want 15", got)
	}
	if got := statuspage.DurationMinutes(nil, &resolved, resolved); got != 0 {
		t.Fatalf("nil start duration = %d, want 0", got)
	}
}

func TestBuildSummary(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	start := metav1.NewTime(now.Add(-30 * time.Minute))
	comps := []statusv1alpha1.ServiceComponent{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "api", UID: types.UID("uid-api")},
			Spec:       statusv1alpha1.ServiceComponentSpec{DisplayName: "Core API", Group: "API", Status: statusv1alpha1.ComponentDegraded, DisplayOrder: 1},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "web", UID: types.UID("uid-web")},
			Spec:       statusv1alpha1.ServiceComponentSpec{DisplayName: "Web Console", Group: "Frontend", Status: statusv1alpha1.ComponentOperational, DisplayOrder: 2},
		},
	}
	incs := []statusv1alpha1.StatusIncident{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "inc-1", UID: types.UID("uid-inc-1")},
			Spec: statusv1alpha1.StatusIncidentSpec{
				Title:              "Elevated API latency",
				Impact:             statusv1alpha1.ImpactMinor,
				Status:             statusv1alpha1.IncidentInvestigating,
				AffectedComponents: []string{"api"},
				StartedAt:          &start,
			},
		},
	}
	mws := []statusv1alpha1.MaintenanceWindow{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "mw-1", UID: types.UID("uid-mw-1")},
			Spec: statusv1alpha1.MaintenanceWindowSpec{
				Title:              "PG upgrade",
				ScheduledStart:     metav1.NewTime(now.Add(24 * time.Hour)),
				ScheduledEnd:       metav1.NewTime(now.Add(26 * time.Hour)),
				Status:             statusv1alpha1.MaintenanceScheduled,
				AffectedComponents: []string{"api"},
			},
		},
	}
	uptimeMap := map[string][]statuspage.DailyUptime{
		"uid-api": {{ComponentUID: "uid-api", ComponentName: "api", Day: now.Format("2006-01-02"), UptimePct: 99.5, DowntimeMinutes: 7, IncidentsCount: 1}},
	}
	sum := statuspage.BuildSummary(now, comps, incs, mws, uptimeMap)
	if sum.OverallStatus != statusv1alpha1.ComponentDegraded {
		t.Fatalf("overallStatus = %q, want degraded", sum.OverallStatus)
	}
	if sum.KPIs.TotalComponents != 2 || sum.KPIs.DegradedComponents != 1 || sum.KPIs.ActiveIncidents != 1 || sum.KPIs.UpcomingMaintenances != 1 {
		t.Fatalf("unexpected KPIs: %+v", sum.KPIs)
	}
	if len(sum.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(sum.Groups))
	}
	if sum.Groups[0].Components[0].ActiveIncidents != 1 {
		t.Fatalf("expected api activeIncidents=1, got %d", sum.Groups[0].Components[0].ActiveIncidents)
	}
}
