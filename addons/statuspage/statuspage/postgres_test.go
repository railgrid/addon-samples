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
	"database/sql"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/addon-samples/addons/statuspage/migrations"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
)

func TestPostgresCRUDAndIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	// Identical UIDs across workspaces must stay strictly isolated.
	const sharedIncUID = "inc-uid-shared"
	const sharedCompUID = "comp-uid-shared"

	u1, err := statuspage.InsertUpdate(ctx, wsA, statuspage.IncidentUpdate{
		ID:           "upd-1",
		IncidentUID:  sharedIncUID,
		IncidentName: "api-outage",
		Status:       "investigating",
		Message:      "Investigating elevated 5xx responses.",
		Author:       "alice",
		CreatedAt:    base,
	})
	if err != nil {
		t.Fatalf("insert wsA u1: %v", err)
	}
	_, err = statuspage.InsertUpdate(ctx, wsA, statuspage.IncidentUpdate{
		ID:           "upd-2",
		IncidentUID:  sharedIncUID,
		IncidentName: "api-outage",
		Status:       "resolved",
		Message:      "Traffic stabilized after rollback.",
		Author:       "alice",
		CreatedAt:    base.Add(20 * time.Minute),
	})
	if err != nil {
		t.Fatalf("insert wsA u2: %v", err)
	}
	// Same ID and same UID in wsB must succeed and remain separate.
	if _, err := statuspage.InsertUpdate(ctx, wsB, statuspage.IncidentUpdate{
		ID:           "upd-1",
		IncidentUID:  sharedIncUID,
		IncidentName: "api-outage",
		Status:       "identified",
		Message:      "Beta workspace update.",
		Author:       "mallory",
		CreatedAt:    base.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("insert wsB u1: %v", err)
	}

	updatesA, err := statuspage.ListUpdates(ctx, wsA, sharedIncUID, "")
	if err != nil || len(updatesA) != 2 {
		t.Fatalf("wsA updates = %d (%v), want 2", len(updatesA), err)
	}
	if updatesA[0].ID != u1.ID || updatesA[1].Status != "resolved" {
		t.Fatalf("wsA updates order wrong: %+v", updatesA)
	}
	updatesB, err := statuspage.ListUpdates(ctx, wsB, sharedIncUID, "")
	if err != nil || len(updatesB) != 1 || updatesB[0].Author != "mallory" {
		t.Fatalf("wsB updates = %+v (%v)", updatesB, err)
	}

	cnt, last, err := statuspage.IncidentUpdateStats(ctx, wsA, sharedIncUID)
	if err != nil || cnt != 2 || last == nil || !last.Equal(base.Add(20*time.Minute)) {
		t.Fatalf("stats wsA = %d %v %v", cnt, last, err)
	}

	// Daily uptime upsert + cross-workspace isolation with identical UID.
	day := base.Format("2006-01-02")
	if _, err := statuspage.UpsertDailyUptime(ctx, wsA, statuspage.DailyUptime{
		ComponentUID:    sharedCompUID,
		ComponentName:   "core-api",
		Day:             day,
		UptimePct:       99.5,
		DowntimeMinutes: 7,
		IncidentsCount:  1,
	}); err != nil {
		t.Fatalf("upsert wsA uptime: %v", err)
	}
	if _, err := statuspage.UpsertDailyUptime(ctx, wsA, statuspage.DailyUptime{
		ComponentUID:    sharedCompUID,
		ComponentName:   "core-api",
		Day:             day,
		UptimePct:       99.2,
		DowntimeMinutes: 12,
		IncidentsCount:  2,
	}); err != nil {
		t.Fatalf("upsert wsA uptime replace: %v", err)
	}
	if _, err := statuspage.UpsertDailyUptime(ctx, wsB, statuspage.DailyUptime{
		ComponentUID:    sharedCompUID,
		ComponentName:   "core-api",
		Day:             day,
		UptimePct:       100,
		DowntimeMinutes: 0,
		IncidentsCount:  0,
	}); err != nil {
		t.Fatalf("upsert wsB uptime: %v", err)
	}

	uptimeA, err := statuspage.ListComponentUptime(ctx, wsA, sharedCompUID, "", 90, base)
	if err != nil || len(uptimeA) != 1 || uptimeA[0].DowntimeMinutes != 12 || uptimeA[0].UptimePct != 99.2 {
		t.Fatalf("wsA uptime = %+v (%v)", uptimeA, err)
	}
	uptimeMapA, err := statuspage.ListWorkspaceUptimeMap(ctx, wsA, 90, base)
	if err != nil || len(uptimeMapA[sharedCompUID]) != 1 {
		t.Fatalf("wsA uptimeMap = %+v (%v)", uptimeMapA, err)
	}

	// Finalizer cleanup in wsA must not touch wsB rows with identical UIDs.
	if err := statuspage.DeleteIncidentUpdates(ctx, wsA, sharedIncUID); err != nil {
		t.Fatalf("delete wsA updates: %v", err)
	}
	if err := statuspage.DeleteComponentUptime(ctx, wsA, sharedCompUID); err != nil {
		t.Fatalf("delete wsA uptime: %v", err)
	}
	if got, _ := statuspage.ListUpdates(ctx, wsA, sharedIncUID, ""); len(got) != 0 {
		t.Fatalf("wsA updates survived delete: %+v", got)
	}
	if got, _ := statuspage.ListUpdates(ctx, wsB, sharedIncUID, ""); len(got) != 1 {
		t.Fatalf("wsB updates lost after wsA delete: %+v", got)
	}
	if got, _ := statuspage.ListComponentUptime(ctx, wsA, sharedCompUID, "", 90, base); len(got) != 0 {
		t.Fatalf("wsA uptime survived delete: %+v", got)
	}
	if got, _ := statuspage.ListComponentUptime(ctx, wsB, sharedCompUID, "", 90, base); len(got) != 1 {
		t.Fatalf("wsB uptime lost after wsA delete: %+v", got)
	}
}

func TestPostgresNonSuperuserRLSIsolation(t *testing.T) {
	url := databasetest.URLAs(t, "statuspage_rls_user")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open DB as non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if _, err := statuspage.InsertUpdate(ctx, db.Workspace("rls-a"), statuspage.IncidentUpdate{
		ID:           "rls-upd-1",
		IncidentUID:  "rls-inc-1",
		IncidentName: "rls-incident",
		Status:       "investigating",
		Message:      "Secret alpha update",
		Author:       "ops",
		CreatedAt:    now,
	}); err != nil {
		t.Fatalf("insert update in rls-a: %v", err)
	}
	if _, err := statuspage.UpsertDailyUptime(ctx, db.Workspace("rls-a"), statuspage.DailyUptime{
		ComponentUID:    "rls-comp-1",
		ComponentName:   "api",
		Day:             now.Format("2006-01-02"),
		UptimePct:       99.9,
		DowntimeMinutes: 1,
		IncidentsCount:  1,
	}); err != nil {
		t.Fatalf("upsert uptime in rls-a: %v", err)
	}

	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	// Confirm the role is NOT a superuser and RLS is enabled + forced on both tables.
	var isSuper bool
	if err := raw.QueryRowContext(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&isSuper); err != nil {
		t.Fatal(err)
	}
	if isSuper {
		t.Fatal("expected non-superuser role for RLS test")
	}
	for _, tbl := range []string{"statuspage_updates", "statuspage_daily_uptime"} {
		var enabled, forced bool
		if err := raw.QueryRowContext(ctx, `
			SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relname = $1`, tbl).Scan(&enabled, &forced); err != nil {
			t.Fatalf("check RLS flags on %s: %v", tbl, err)
		}
		if !enabled || !forced {
			t.Fatalf("%s RLS not enforced: enabled=%v forced=%v", tbl, enabled, forced)
		}
		// Without workspace setting, zero rows must be visible even without WHERE.
		var cnt int
		if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tbl).Scan(&cnt); err != nil {
			t.Fatalf("count %s with unset workspace: %v", tbl, err)
		}
		if cnt != 0 {
			t.Fatalf("RLS leak on %s: saw %d rows with unset workspace", tbl, cnt)
		}
	}

	// Wrong workspace session setting must see zero rows and fail cross-workspace INSERT.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'rls-b', true)`); err != nil {
		t.Fatal(err)
	}
	var updatesCnt, uptimeCnt int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM statuspage_updates`).Scan(&updatesCnt); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM statuspage_daily_uptime`).Scan(&uptimeCnt); err != nil {
		t.Fatal(err)
	}
	if updatesCnt != 0 || uptimeCnt != 0 {
		t.Fatalf("RLS leak for rls-b: updates=%d uptime=%d", updatesCnt, uptimeCnt)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO statuspage_updates (workspace, incident_uid, incident_name, id, status, message, author)
		VALUES ('rls-a', 'rls-inc-1', 'rls-incident', 'forged', 'resolved', 'forged write', 'eve')`); err == nil {
		t.Fatal("expected RLS WITH CHECK to reject cross-workspace INSERT")
	}
}
