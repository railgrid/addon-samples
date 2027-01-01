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

package forms_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/railgrid/addon-samples/addons/forms/forms"
	"github.com/railgrid/addon-samples/addons/forms/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestPostgresCRUDAndCrossWorkspaceIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	t1 := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 21, 10, 30, 0, 0, time.UTC)

	// Identical form UID and identical submission ID across two workspaces must not collide.
	err := forms.Insert(ctx, wsA, forms.Submission{
		ID:              "shared-sub-id",
		FormUID:         "shared-form-uid",
		FormName:        "onboarding",
		SubmittedBy:     "alice@alpha.io",
		Answers:         map[string]any{"email": "alice@alpha.io", "score": float64(5), "notes": "Love \"fast\" setup — zero keys!"},
		Source:          "console",
		DurationSeconds: 55,
		SubmittedAt:     t1,
	})
	if err != nil {
		t.Fatalf("insert wsA sub1: %v", err)
	}
	err = forms.Insert(ctx, wsA, forms.Submission{
		ID:              "ws-alpha-sub-2",
		FormUID:         "shared-form-uid",
		FormName:        "onboarding",
		SubmittedBy:     "bob@alpha.io",
		Answers:         map[string]any{"email": "bob@alpha.io", "score": float64(4), "recommend": true},
		Source:          "mcp",
		DurationSeconds: 30,
		SubmittedAt:     t2,
	})
	if err != nil {
		t.Fatalf("insert wsA sub2: %v", err)
	}
	err = forms.Insert(ctx, wsB, forms.Submission{
		ID:              "shared-sub-id",
		FormUID:         "shared-form-uid",
		FormName:        "onboarding",
		SubmittedBy:     "mallory@beta.io",
		Answers:         map[string]any{"email": "mallory@beta.io", "score": float64(1)},
		Source:          "console",
		DurationSeconds: 12,
		SubmittedAt:     t1,
	})
	if err != nil {
		t.Fatalf("insert wsB sub1: %v", err)
	}

	// CHECK constraint rejects negative duration_seconds.
	if err := forms.Insert(ctx, wsA, forms.Submission{
		ID:              "bad-duration",
		FormUID:         "shared-form-uid",
		FormName:        "onboarding",
		SubmittedBy:     "bad@alpha.io",
		Answers:         map[string]any{},
		DurationSeconds: -5,
		SubmittedAt:     t2,
	}); err == nil {
		t.Fatal("expected CHECK constraint failure for negative duration_seconds")
	}

	// Verify JSONB round-trip & ordering (newest first).
	listA, err := forms.List(ctx, wsA, forms.Filter{FormUID: "shared-form-uid", Limit: 10})
	if err != nil {
		t.Fatalf("list wsA: %v", err)
	}
	if len(listA) != 2 || listA[0].ID != "ws-alpha-sub-2" || listA[1].ID != "shared-sub-id" {
		t.Fatalf("unexpected wsA ordering: %+v", listA)
	}
	if listA[1].Answers["notes"] != "Love \"fast\" setup — zero keys!" {
		t.Fatalf("JSONB unicode/quote mismatch: %+v", listA[1].Answers)
	}

	// Get in wsB must return wsB's row for the identical ID.
	gotB, err := forms.Get(ctx, wsB, "shared-sub-id")
	if err != nil {
		t.Fatalf("get wsB: %v", err)
	}
	if gotB.SubmittedBy != "mallory@beta.io" {
		t.Fatalf("workspace leak on Get: got %q", gotB.SubmittedBy)
	}

	// Stats & AllStats are scoped to each workspace.
	statsA, err := forms.Stats(ctx, wsA, "shared-form-uid")
	if err != nil || statsA.SubmissionCount != 2 || statsA.LastSubmissionAt == nil || !statsA.LastSubmissionAt.Equal(t2) {
		t.Fatalf("stats wsA unexpected: %+v, err=%v", statsA, err)
	}
	allB, err := forms.AllStats(ctx, wsB)
	if err != nil || allB["shared-form-uid"].SubmissionCount != 1 {
		t.Fatalf("allStats wsB unexpected: %+v, err=%v", allB, err)
	}

	// CountSince.
	recent, err := forms.CountSince(ctx, wsA, t2.Add(-time.Minute))
	if err != nil || recent != 1 {
		t.Fatalf("countSince wsA=%d, err=%v, want 1", recent, err)
	}

	// DeleteByID removes only one row in wsA.
	deleted, err := forms.DeleteByID(ctx, wsA, "shared-form-uid", "ws-alpha-sub-2")
	if err != nil || !deleted {
		t.Fatalf("deleteByID wsA: deleted=%v err=%v", deleted, err)
	}
	if _, err := forms.Get(ctx, wsA, "ws-alpha-sub-2"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected ErrNoRows after delete, got %v", err)
	}

	// Finalizer cleanup deletes wsA rows for shared-form-uid without touching wsB.
	if err := forms.DeleteByFormUID(ctx, wsA, "shared-form-uid"); err != nil {
		t.Fatalf("deleteByFormUID wsA: %v", err)
	}
	afterA, err := forms.List(ctx, wsA, forms.Filter{})
	if err != nil || len(afterA) != 0 {
		t.Fatalf("expected 0 rows in wsA after finalizer cleanup, got %d (err=%v)", len(afterA), err)
	}
	afterB, err := forms.List(ctx, wsB, forms.Filter{})
	if err != nil || len(afterB) != 1 || afterB[0].SubmittedBy != "mallory@beta.io" {
		t.Fatalf("wsB was affected by wsA finalizer cleanup: %+v (err=%v)", afterB, err)
	}
}

func TestPostgresNonSuperuserRLSIsolation(t *testing.T) {
	url := databasetest.URLAs(t, "addon_forms_rls")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open db as non-superuser: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Verify Postgres table flags: relrowsecurity=true AND relforcerowsecurity=true.
	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatalf("open raw sql: %v", err)
	}
	defer func() { _ = raw.Close() }()

	var rls, forceRLS bool
	if err := raw.QueryRowContext(ctx, `
		SELECT relrowsecurity, relforcerowsecurity
		FROM pg_class
		WHERE oid = to_regclass('form_submissions')`).Scan(&rls, &forceRLS); err != nil {
		t.Fatalf("inspect pg_class: %v", err)
	}
	if !rls || !forceRLS {
		t.Fatalf("expected relrowsecurity=true and relforcerowsecurity=true, got rls=%v force=%v", rls, forceRLS)
	}

	// Verify policy includes WITH CHECK expression.
	var withCheck sql.NullString
	if err := raw.QueryRowContext(ctx, `
		SELECT with_check
		FROM pg_policies
		WHERE tablename = 'form_submissions' AND schemaname = current_schema()
		LIMIT 1`).Scan(&withCheck); err != nil {
		t.Fatalf("inspect pg_policies: %v", err)
	}
	if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
		t.Fatalf("expected non-empty WITH CHECK policy, got %+v", withCheck)
	}

	// Seed rows in two workspaces with identical UIDs and IDs.
	for _, ws := range []string{"team-a", "team-b"} {
		if err := forms.Insert(ctx, db.Workspace(ws), forms.Submission{
			ID:              "same-id",
			FormUID:         "same-uid",
			FormName:        "security-intake",
			SubmittedBy:     "user@" + ws + ".io",
			Answers:         map[string]any{"owner": ws},
			Source:          "console",
			DurationSeconds: 20,
			SubmittedAt:     time.Now().UTC(),
		}); err != nil {
			t.Fatalf("seed %s: %v", ws, err)
		}
	}

	// Unscoped SELECT through team-a must only see team-a's row.
	rows, err := db.Workspace("team-a").Query(ctx, `SELECT submitted_by FROM form_submissions WHERE $1::text IS NOT NULL`)
	if err != nil {
		t.Fatalf("unscoped select: %v", err)
	}
	var seen []string
	for rows.Next() {
		var who string
		if err := rows.Scan(&who); err != nil {
			t.Fatalf("scan: %v", err)
		}
		seen = append(seen, who)
	}
	_ = rows.Close()
	if strings.Join(seen, ",") != "user@team-a.io" {
		t.Fatalf("RLS leak on SELECT: saw %v", seen)
	}

	// Cross-workspace INSERT must be rejected by WITH CHECK.
	if _, err := db.Workspace("team-a").Exec(ctx, `
		INSERT INTO form_submissions (workspace, id, form_uid, form_name, submitted_by, answers, source, duration_seconds, submitted_at)
		SELECT 'team-b', 'forged', 'same-uid', 'security-intake', $1::text, '{}'::jsonb, 'console', 1, now()`); err == nil {
		t.Fatal("expected RLS WITH CHECK to reject cross-workspace INSERT")
	}

	// Unscoped UPDATE through team-a must not modify team-b's row.
	if _, err := db.Workspace("team-a").Exec(ctx, `
		UPDATE form_submissions SET submitted_by = 'tampered' WHERE $1::text IS NOT NULL`); err != nil {
		t.Fatalf("unscoped update: %v", err)
	}
	gotB, err := forms.Get(ctx, db.Workspace("team-b"), "same-id")
	if err != nil || gotB.SubmittedBy != "user@team-b.io" {
		t.Fatalf("RLS leak on UPDATE: gotB=%+v err=%v", gotB, err)
	}

	// Without a workspace session variable, zero rows are visible.
	var count int
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM form_submissions`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected 0 rows visible without workspace setting, got %d (err=%v)", count, err)
	}
}
