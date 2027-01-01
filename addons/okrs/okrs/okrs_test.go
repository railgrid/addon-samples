/*
Copyright 2026 The Railgrid Contrib Authors.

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

package okrs_test

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/migrations"
	"github.com/railgrid/addon-samples/addons/okrs/okrs"
)

func TestComputeProgressPct(t *testing.T) {
	tests := []struct {
		name       string
		metricType string
		start      int64
		target     int64
		current    int64
		want       int
	}{
		{"increasing halfway", okrv1alpha1.MetricTypeNumber, 0, 100, 50, 50},
		{"increasing below start", okrv1alpha1.MetricTypeNumber, 10, 100, 0, 0},
		{"increasing above target", okrv1alpha1.MetricTypeNumber, 0, 100, 140, 100},
		{"increasing currency large", okrv1alpha1.MetricTypeCurrencyCents, 0, 500_000_000, 325_000_000, 65},
		{"increasing rounding", okrv1alpha1.MetricTypeNumber, 0, 3, 2, 67},
		{"decreasing latency halfway", okrv1alpha1.MetricTypeNumber, 500, 100, 300, 50},
		{"decreasing latency target hit", okrv1alpha1.MetricTypeNumber, 500, 100, 100, 100},
		{"decreasing latency beaten", okrv1alpha1.MetricTypeNumber, 500, 100, 80, 100},
		{"decreasing latency regressed", okrv1alpha1.MetricTypeNumber, 500, 100, 650, 0},
		{"decreasing latency 75pct", okrv1alpha1.MetricTypeNumber, 400, 200, 250, 75},
		{"boolean incomplete", okrv1alpha1.MetricTypeBoolean, 0, 1, 0, 0},
		{"boolean complete", okrv1alpha1.MetricTypeBoolean, 0, 1, 1, 100},
		{"boolean reverse complete", okrv1alpha1.MetricTypeBoolean, 1, 0, 0, 100},
		{"equal start target hit", okrv1alpha1.MetricTypePercent, 100, 100, 100, 100},
		{"equal start target miss", okrv1alpha1.MetricTypePercent, 100, 100, 80, 0},
		{"extreme int64 currency no overflow", okrv1alpha1.MetricTypeCurrencyCents, 0, 1_000_000_000_000_000_000, 250_000_000_000_000_000, 25},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := okrs.ComputeProgressPct(tc.metricType, tc.start, tc.target, tc.current)
			if got != tc.want {
				t.Fatalf("ComputeProgressPct(%s, %d, %d, %d) = %d, want %d",
					tc.metricType, tc.start, tc.target, tc.current, got, tc.want)
			}
		})
	}
}

func TestRollupObjectiveProgressAndConfidence(t *testing.T) {
	if got := okrs.RollupObjectiveProgress(nil); got != 0 {
		t.Fatalf("empty rollup = %d, want 0", got)
	}
	krs := []okrs.WeightedKR{
		{ProgressPct: 100, Weight: 3, Confidence: okrv1alpha1.ConfidenceHigh},
		{ProgressPct: 20, Weight: 1, Confidence: okrv1alpha1.ConfidenceLow},
	}
	// (300 + 20) / 4 = 80
	if got := okrs.RollupObjectiveProgress(krs); got != 80 {
		t.Fatalf("weighted rollup = %d, want 80", got)
	}
	// (9 + 1) / 4 = 2.5 => high
	if got := okrs.RollupConfidence(krs); got != okrv1alpha1.ConfidenceHigh {
		t.Fatalf("weighted confidence = %s, want high", got)
	}
	// Zero weight defaults to 1.
	equal := []okrs.WeightedKR{
		{ProgressPct: 40, Weight: 0, Confidence: okrv1alpha1.ConfidenceMedium},
		{ProgressPct: 80, Weight: 0, Confidence: okrv1alpha1.ConfidenceLow},
	}
	if got := okrs.RollupObjectiveProgress(equal); got != 60 {
		t.Fatalf("default-weight rollup = %d, want 60", got)
	}
	if got := okrs.RollupConfidence(equal); got != okrv1alpha1.ConfidenceMedium {
		t.Fatalf("default-weight confidence = %s, want medium", got)
	}
}

func TestCycleElapsedAndDeriveStatus(t *testing.T) {
	if got := okrs.CycleElapsedPct("2027-01-01", "2027-03-31", time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)); got != 0 {
		t.Fatalf("before start = %d, want 0", got)
	}
	if got := okrs.CycleElapsedPct("2027-01-01", "2027-03-31", time.Date(2027, 4, 2, 0, 0, 0, 0, time.UTC)); got != 100 {
		t.Fatalf("after end = %d, want 100", got)
	}
	mid := okrs.CycleElapsedPct("2027-01-01", "2027-03-31", time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC))
	if mid < 48 || mid > 52 {
		t.Fatalf("midpoint elapsed = %d, want ~50", mid)
	}

	if s := okrs.DeriveStatus(100, 90); s != okrv1alpha1.KRStatusCompleted {
		t.Fatalf("100%% status = %s, want completed", s)
	}
	if s := okrs.DeriveStatus(45, 50); s != okrv1alpha1.KRStatusOnTrack {
		t.Fatalf("gap 5 status = %s, want on_track", s)
	}
	if s := okrs.DeriveStatus(32, 50); s != okrv1alpha1.KRStatusAtRisk {
		t.Fatalf("gap 18 status = %s, want at_risk", s)
	}
	if s := okrs.DeriveStatus(20, 50); s != okrv1alpha1.KRStatusBehind {
		t.Fatalf("gap 30 status = %s, want behind", s)
	}
	if s := okrs.DeriveStatus(0, 0); s != okrv1alpha1.KRStatusOnTrack {
		t.Fatalf("not started cycle status = %s, want on_track", s)
	}
}

func TestBuildAlignmentTreeCycleSafe(t *testing.T) {
	objs := []okrs.ObjectiveSummary{
		{Name: "obj-company", Title: "Win Enterprise", Level: "company", CycleRef: "q1-2027"},
		{Name: "obj-eng", Title: "Ship Platform", Level: "department", ParentObjectiveRef: "obj-company", CycleRef: "q1-2027"},
		{Name: "obj-team", Title: "Cut Latency", Level: "team", ParentObjectiveRef: "obj-eng", CycleRef: "q1-2027"},
		// Deliberate 2-node cycle and self-cycle: must not loop or drop nodes.
		{Name: "obj-cyc-a", Title: "Cycle A", Level: "team", ParentObjectiveRef: "obj-cyc-b", CycleRef: "q1-2027"},
		{Name: "obj-cyc-b", Title: "Cycle B", Level: "team", ParentObjectiveRef: "obj-cyc-a", CycleRef: "q1-2027"},
		{Name: "obj-self", Title: "Self Loop", Level: "team", ParentObjectiveRef: "obj-self", CycleRef: "q1-2027"},
	}
	krs := []okrs.KeyResultSummary{
		{Name: "kr-1", Title: "Reduce p99", ObjectiveRef: "obj-team", ProgressPct: 75},
		{Name: "kr-2", Title: "Close 20 deals", ObjectiveRef: "obj-company", ProgressPct: 40},
	}

	roots := okrs.BuildAlignmentTree(objs, krs)

	var seen int
	var walk func(nodes []*okrs.AlignmentNode)
	walk = func(nodes []*okrs.AlignmentNode) {
		for _, n := range nodes {
			seen++
			walk(n.Children)
		}
	}
	walk(roots)
	if seen != len(objs) {
		t.Fatalf("tree visited %d objectives, want %d", seen, len(objs))
	}
	if roots[0].Name != "obj-company" || len(roots[0].KeyResults) != 1 {
		t.Fatalf("expected company root with 1 KR, got %+v", roots[0])
	}
	if len(roots[0].Children) != 1 || roots[0].Children[0].Name != "obj-eng" {
		t.Fatalf("expected obj-eng under obj-company, got %+v", roots[0].Children)
	}
	if len(roots[0].Children[0].Children) != 1 || len(roots[0].Children[0].Children[0].KeyResults) != 1 {
		t.Fatalf("expected obj-team with 1 KR under obj-eng")
	}
	var cycleBreaks int
	for _, r := range roots {
		if r.CycleBreak {
			cycleBreaks++
		}
	}
	if cycleBreaks != 2 {
		t.Fatalf("expected 2 cycle breaks (one edge from cyc-a<->cyc-b, plus self), got %d", cycleBreaks)
	}
}

func TestCheckinsCRUDIsolationAndCleanup(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	t0 := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Microsecond)
	t1 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond)

	c1, err := okrs.RecordCheckin(ctx, wsA, okrs.Checkin{
		KRUID: "kr-uid-1", KRName: "kr-latency", ObjectiveUID: "obj-uid-1", ObjectiveName: "obj-eng",
		Author: "alice@example.com", PreviousValue: 500, NewValue: 350, ProgressPct: 38,
		Confidence: okrv1alpha1.ConfidenceMedium, Note: "Added read-through cache", CreatedAt: t0,
	})
	if err != nil {
		t.Fatalf("record c1: %v", err)
	}
	c2, err := okrs.RecordCheckin(ctx, wsA, okrs.Checkin{
		KRUID: "kr-uid-1", KRName: "kr-latency", ObjectiveUID: "obj-uid-1", ObjectiveName: "obj-eng",
		Author: "alice@example.com", PreviousValue: 350, NewValue: 200, ProgressPct: 75,
		Confidence: okrv1alpha1.ConfidenceHigh, Note: "Indexed hot query path", CreatedAt: t1,
	})
	if err != nil {
		t.Fatalf("record c2: %v", err)
	}
	if _, err := okrs.RecordCheckin(ctx, wsB, okrs.Checkin{
		KRUID: "kr-uid-1", KRName: "kr-latency", ObjectiveUID: "obj-uid-1", ObjectiveName: "obj-eng",
		Author: "mallory@example.com", PreviousValue: 0, NewValue: 99, ProgressPct: 99,
		Confidence: okrv1alpha1.ConfidenceHigh, Note: "Other workspace", CreatedAt: t1,
	}); err != nil {
		t.Fatalf("record other ws: %v", err)
	}

	// Isolation check.
	listA, err := okrs.ListCheckins(ctx, wsA, okrs.CheckinFilter{KRName: "kr-latency"})
	if err != nil || len(listA) != 2 {
		t.Fatalf("wsA list: %d rows, err=%v", len(listA), err)
	}
	if listA[0].ID != c2.ID || listA[1].ID != c1.ID {
		t.Fatalf("expected newest-first order, got %s then %s", listA[0].ID, listA[1].ID)
	}

	listB, err := okrs.ListCheckins(ctx, wsB, okrs.CheckinFilter{})
	if err != nil || len(listB) != 1 || listB[0].Author != "mallory@example.com" {
		t.Fatalf("wsB isolation failed: %+v, err=%v", listB, err)
	}

	// Stats check.
	cnt, lastAt, err := okrs.StatsForKeyResult(ctx, wsA, "kr-uid-1")
	if err != nil || cnt != 2 || lastAt == nil || !lastAt.Equal(t1) {
		t.Fatalf("StatsForKeyResult: count=%d lastAt=%v err=%v", cnt, lastAt, err)
	}
	objLast, err := okrs.StatsForObjective(ctx, wsA, "obj-uid-1")
	if err != nil || objLast == nil || !objLast.Equal(t1) {
		t.Fatalf("StatsForObjective: lastAt=%v err=%v", objLast, err)
	}
	recent, err := okrs.CountCheckinsSince(ctx, wsA, time.Now().UTC().Add(-24*time.Hour))
	if err != nil || recent != 1 {
		t.Fatalf("CountCheckinsSince: got %d, want 1, err=%v", recent, err)
	}

	// Finalizer cleanup deletes wsA rows only.
	if err := okrs.DeleteKeyResultRows(ctx, wsA, "kr-uid-1"); err != nil {
		t.Fatalf("DeleteKeyResultRows: %v", err)
	}
	if after, err := okrs.ListCheckins(ctx, wsA, okrs.CheckinFilter{}); err != nil || len(after) != 0 {
		t.Fatalf("expected 0 rows in wsA after delete, got %d err=%v", len(after), err)
	}
	if stillB, err := okrs.ListCheckins(ctx, wsB, okrs.CheckinFilter{}); err != nil || len(stillB) != 1 {
		t.Fatalf("expected wsB unaffected, got %d err=%v", len(stillB), err)
	}

	// Objective cleanup.
	if _, err := okrs.RecordCheckin(ctx, wsA, okrs.Checkin{
		KRUID: "kr-uid-2", KRName: "kr-2", ObjectiveUID: "obj-uid-2", ObjectiveName: "obj-2",
		Author: "bob@example.com", PreviousValue: 0, NewValue: 1, ProgressPct: 100,
		Confidence: okrv1alpha1.ConfidenceHigh, Note: "Done",
	}); err != nil {
		t.Fatalf("record obj-2: %v", err)
	}
	if err := okrs.DeleteObjectiveRows(ctx, wsA, "obj-uid-2"); err != nil {
		t.Fatalf("DeleteObjectiveRows: %v", err)
	}
	if after, err := okrs.ListCheckins(ctx, wsA, okrs.CheckinFilter{ObjectiveUID: "obj-uid-2"}); err != nil || len(after) != 0 {
		t.Fatalf("expected 0 rows for obj-uid-2 after delete, got %d err=%v", len(after), err)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	url := os.Getenv("RAILGRID_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("RAILGRID_TEST_POSTGRES_URL is not set")
	}
	ctx := t.Context()

	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	tag := hex.EncodeToString(suffix[:])
	schema := "okrs_rls_" + tag
	role := "okrs_app_" + tag

	admin, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()

	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE SCHEMA %s`, schema)); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS %s CASCADE`, schema))
		_, _ = admin.Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, role))
	})

	// Migrate via SDK inside isolated schema.
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	schemaURL := url + sep + "search_path=" + schema
	sdkDB, err := database.Open(ctx, database.Options{URL: schemaURL, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("sdk open & migrate: %v", err)
	}
	defer func() { _ = sdkDB.Close() }()

	// Seed a row in ws-alpha through SDK.
	if _, err := okrs.RecordCheckin(ctx, sdkDB.Workspace("ws-alpha"), okrs.Checkin{
		ID: "chk-seed-1", KRUID: "kr-1", KRName: "kr-1", ObjectiveUID: "obj-1", ObjectiveName: "obj-1",
		Author: "alice@example.com", PreviousValue: 0, NewValue: 50, ProgressPct: 50,
		Confidence: okrv1alpha1.ConfidenceMedium, Note: "seed",
	}); err != nil {
		t.Fatalf("seed row: %v", err)
	}

	// Verify relrowsecurity and relforcerowsecurity on okr_checkins.
	var rlsEnabled, rlsForced bool
	err = admin.QueryRowContext(ctx, `
		SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relname = 'okr_checkins'
	`, schema).Scan(&rlsEnabled, &rlsForced)
	if err != nil {
		t.Fatalf("query pg_class: %v", err)
	}
	if !rlsEnabled || !rlsForced {
		t.Fatalf("expected relrowsecurity=true and relforcerowsecurity=true, got %v / %v", rlsEnabled, rlsForced)
	}

	// Verify WITH CHECK policy exists referencing railgrid.workspace.
	var qual, withCheck sql.NullString
	err = admin.QueryRowContext(ctx, `
		SELECT qual, with_check
		FROM pg_policies
		WHERE schemaname = $1 AND tablename = 'okr_checkins' AND policyname = 'railgrid_workspace'
	`, schema).Scan(&qual, &withCheck)
	if err != nil {
		t.Fatalf("query pg_policies: %v", err)
	}
	if !strings.Contains(qual.String, "railgrid.workspace") || !strings.Contains(withCheck.String, "railgrid.workspace") {
		t.Fatalf("policy missing railgrid.workspace qual=%q with_check=%q", qual.String, withCheck.String)
	}

	// Create a non-superuser role with NO BYPASSRLS and grant access to schema/table.
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD 'secret' NOSUPERUSER NOBYPASSRLS`, role)); err != nil {
		t.Fatalf("create role: %v", err)
	}
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`GRANT USAGE ON SCHEMA %s TO %s`, schema, role)); err != nil {
		t.Fatalf("grant schema: %v", err)
	}
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %s TO %s`, schema, role)); err != nil {
		t.Fatalf("grant tables: %v", err)
	}

	// Connect using the same connection target but switch to the non-superuser role via SET ROLE.
	conn, err := admin.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`SET search_path TO %s`, schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`SET ROLE %s`, role)); err != nil {
		t.Fatal(err)
	}

	// 1. Unscoped SELECT must return 0 rows.
	var unscoped int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM okr_checkins`).Scan(&unscoped); err != nil {
		t.Fatalf("unscoped select: %v", err)
	}
	if unscoped != 0 {
		t.Fatalf("unscoped SELECT returned %d rows, want 0", unscoped)
	}

	// 2. Scoped to ws-beta: cross-workspace INSERT must be rejected by WITH CHECK.
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-beta', true)`); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	_, insertErr := tx.ExecContext(ctx, `
		INSERT INTO okr_checkins (workspace, id, kr_uid, kr_name, objective_uid, objective_name, author, previous_value, new_value, progress_pct, confidence)
		VALUES ('ws-alpha', 'chk-forged', 'kr-1', 'kr-1', 'obj-1', 'obj-1', 'evil', 0, 1, 1, 'low')
	`)
	_ = tx.Rollback()
	if insertErr == nil {
		t.Fatalf("expected cross-workspace INSERT to be rejected by RLS WITH CHECK")
	}

	// 3. Scoped to ws-alpha: sees seeded row and allows matching INSERT.
	tx2, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx2.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-alpha', true)`); err != nil {
		_ = tx2.Rollback()
		t.Fatal(err)
	}
	var scopedCount int
	if err := tx2.QueryRowContext(ctx, `SELECT count(*) FROM okr_checkins`).Scan(&scopedCount); err != nil {
		_ = tx2.Rollback()
		t.Fatalf("scoped select: %v", err)
	}
	if scopedCount != 1 {
		_ = tx2.Rollback()
		t.Fatalf("ws-alpha scoped SELECT = %d, want 1", scopedCount)
	}
	if _, err := tx2.ExecContext(ctx, `
		INSERT INTO okr_checkins (workspace, id, kr_uid, kr_name, objective_uid, objective_name, author, previous_value, new_value, progress_pct, confidence)
		VALUES ('ws-alpha', 'chk-valid', 'kr-1', 'kr-1', 'obj-1', 'obj-1', 'alice', 50, 75, 75, 'high')
	`); err != nil {
		_ = tx2.Rollback()
		t.Fatalf("valid ws-alpha insert failed: %v", err)
	}
	if err := tx2.Commit(); err != nil {
		t.Fatal(err)
	}
}
