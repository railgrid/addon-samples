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
	"database/sql"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/migrations"
	"github.com/railgrid/addon-samples/addons/uptime/uptime"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestPostgresCRUDAndIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)

	wsA := db.Workspace("team-alpha")
	wsB := db.Workspace("team-beta")

	// Insert checks with identical monitor_uid in both workspaces.
	sharedUID := "shared-mon-uid"
	sslDays := 42
	for i := 0; i < 4; i++ {
		status := uptime.CheckStatusUp
		code := 200
		if i == 3 {
			status = uptime.CheckStatusDown
			code = 502
		}
		if _, err := uptime.InsertCheck(ctx, wsA, uptime.Check{
			MonitorUID:       sharedUID,
			MonitorName:      "api-edge",
			Region:           "us-east-1",
			Status:           status,
			StatusCode:       code,
			LatencyMs:        40 + i*20,
			SSLDaysRemaining: &sslDays,
			CheckedAt:        now.Add(-time.Duration(4-i) * time.Minute),
		}); err != nil {
			t.Fatalf("insert wsA[%d]: %v", i, err)
		}
	}
	if _, err := uptime.InsertCheck(ctx, wsB, uptime.Check{
		MonitorUID:  sharedUID,
		MonitorName: "api-edge",
		Region:      "eu-central-1",
		Status:      uptime.CheckStatusUp,
		StatusCode:  200,
		LatencyMs:   15,
		CheckedAt:   now.Add(-time.Minute),
	}); err != nil {
		t.Fatalf("insert wsB: %v", err)
	}

	checksA, err := uptime.ListChecks(ctx, wsA, uptime.CheckFilter{MonitorUID: sharedUID, Limit: 10})
	if err != nil || len(checksA) != 4 {
		t.Fatalf("wsA checks = %d, err = %v", len(checksA), err)
	}
	checksB, err := uptime.ListChecks(ctx, wsB, uptime.CheckFilter{MonitorUID: sharedUID, Limit: 10})
	if err != nil || len(checksB) != 1 || checksB[0].Region != "eu-central-1" {
		t.Fatalf("wsB checks = %+v, err = %v", checksB, err)
	}

	// Literal LIKE wildcard escaping test (% and _ and \ must not act as wildcards).
	if _, err := uptime.InsertCheck(ctx, wsA, uptime.Check{
		MonitorUID:   sharedUID,
		MonitorName:  "api-edge",
		Region:       "us-east-1",
		Status:       uptime.CheckStatusDegraded,
		StatusCode:   500,
		LatencyMs:    320,
		ErrorMessage: `disk 100%_full \node-1`,
		CheckedAt:    now,
	}); err != nil {
		t.Fatalf("insert wildcard row: %v", err)
	}
	matched, err := uptime.ListChecks(ctx, wsA, uptime.CheckFilter{MonitorUID: sharedUID, Search: `100%_full \node`, Limit: 10})
	if err != nil || len(matched) != 1 {
		t.Fatalf("wildcard search matched = %d (want 1), err = %v", len(matched), err)
	}
	notAll, err := uptime.ListChecks(ctx, wsA, uptime.CheckFilter{MonitorUID: sharedUID, Search: `%`, Limit: 10})
	if err != nil || len(notAll) != 1 {
		t.Fatalf("literal %% search matched = %d (want 1), err = %v", len(notAll), err)
	}
	// Restore row count expectation by removing the extra wildcard row.
	if _, err := wsA.Exec(ctx, `DELETE FROM uptime_checks WHERE workspace = $1 AND error_message = $2`, `disk 100%_full \node-1`); err != nil {
		t.Fatalf("cleanup wildcard row: %v", err)
	}

	// Overview + SLA verification.
	monitors := []uptimev1alpha1.UptimeMonitor{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "api-edge", UID: types.UID(sharedUID)},
			Spec:       uptimev1alpha1.UptimeMonitorSpec{DisplayName: "API Edge", CheckType: uptimev1alpha1.CheckTypeHTTP, Target: "https://api.example.com", Region: "us-east-1"},
			Status:     uptimev1alpha1.UptimeMonitorStatus{State: uptimev1alpha1.MonitorStateDegraded, Uptime30d: "75.00%", P95LatencyMs: 100},
		},
	}
	overview, err := uptime.BuildOverview(ctx, wsA, monitors, nil, now)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.MonitorsTotal != 1 || overview.MonitorsDegraded != 1 || overview.FiringAlerts != 1 || len(overview.Monitors[0].RecentChecks) != 4 {
		t.Fatalf("unexpected overview: %+v", overview)
	}

	sla, err := uptime.BuildSLAReport(ctx, wsA, 30, now)
	if err != nil {
		t.Fatalf("sla: %v", err)
	}
	if sla.TotalChecks != 4 || sla.OverallUptime != "75.00%" || len(sla.Monitors) != 1 || sla.Monitors[0].DownChecks != 1 {
		t.Fatalf("unexpected sla: %+v", sla)
	}

	// Finalizer cleanup in wsA must not touch wsB even with identical monitor_uid.
	deleted, err := uptime.DeleteChecksByMonitor(ctx, wsA, sharedUID)
	if err != nil || deleted != 4 {
		t.Fatalf("delete wsA = %d, err = %v", deleted, err)
	}
	checksAAfter, err := uptime.ListChecks(ctx, wsA, uptime.CheckFilter{MonitorUID: sharedUID})
	if err != nil || len(checksAAfter) != 0 {
		t.Fatalf("wsA after delete = %d, err = %v", len(checksAAfter), err)
	}
	checksBAfter, err := uptime.ListChecks(ctx, wsB, uptime.CheckFilter{MonitorUID: sharedUID})
	if err != nil || len(checksBAfter) != 1 {
		t.Fatalf("wsB after wsA delete = %d, err = %v", len(checksBAfter), err)
	}
}

func TestPostgresRLSNonSuperuser(t *testing.T) {
	dsn := databasetest.URLAs(t, "uptime_rls")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: dsn, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Verify pg_class has both relrowsecurity and relforcerowsecurity enabled.
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	var rlsEnabled, rlsForced bool
	if err := raw.QueryRowContext(ctx, `
		SELECT relrowsecurity, relforcerowsecurity
		FROM pg_class
		WHERE oid = 'uptime_checks'::regclass`).Scan(&rlsEnabled, &rlsForced); err != nil {
		t.Fatalf("query pg_class: %v", err)
	}
	if !rlsEnabled || !rlsForced {
		t.Fatalf("expected relrowsecurity=true and relforcerowsecurity=true, got %v / %v", rlsEnabled, rlsForced)
	}

	// Verify WITH CHECK policy prevents cross-tenant inserts even via raw SQL.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-one', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO uptime_checks (workspace, id, monitor_uid, monitor_name, region, status, status_code, latency_ms, checked_at)
		VALUES ('ws-two', 'cross-tenant-id', 'u1', 'm1', 'global', 'up', 200, 10, now())`); err == nil {
		_ = tx.Rollback()
		t.Fatal("expected RLS WITH CHECK to reject cross-workspace insert")
	}
	_ = tx.Rollback()

	// Seed rows via SDK in two workspaces and verify raw query with ws-one only sees ws-one.
	ws1, ws2 := db.Workspace("ws-one"), db.Workspace("ws-two")
	if _, err := uptime.InsertCheck(ctx, ws1, uptime.Check{MonitorUID: "u1", MonitorName: "m1", Status: uptime.CheckStatusUp, LatencyMs: 12}); err != nil {
		t.Fatal(err)
	}
	if _, err := uptime.InsertCheck(ctx, ws2, uptime.Check{MonitorUID: "u1", MonitorName: "m1", Status: uptime.CheckStatusUp, LatencyMs: 22}); err != nil {
		t.Fatal(err)
	}

	tx2, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback() }()
	if _, err := tx2.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-one', true)`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := tx2.QueryRowContext(ctx, `SELECT count(*) FROM uptime_checks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("RLS visible count for ws-one = %d, want 1", count)
	}

	// Without railgrid.workspace set, zero rows are visible.
	tx3, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx3.Rollback() }()
	if err := tx3.QueryRowContext(ctx, `SELECT count(*) FROM uptime_checks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("RLS visible count with unset workspace = %d, want 0", count)
	}
}
