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

package standups_test

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"

	standupsv1alpha1 "github.com/railgrid/addon-samples/addons/standups/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/standups/migrations"
	"github.com/railgrid/addon-samples/addons/standups/standups"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestExactIntegerMath(t *testing.T) {
	if got := standups.ParticipationBps(0, 10); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := standups.ParticipationBps(5, 0); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := standups.ParticipationBps(3, 4); got != 7500 {
		t.Fatalf("got %d, want 7500", got)
	}
	if got := standups.ParticipationBps(6, 7); got != 8571 {
		t.Fatalf("got %d, want 8571", got)
	}
	if got := standups.ParticipationBps(12, 10); got != 10000 {
		t.Fatalf("expected clamp to 10000, got %d", got)
	}

	if got := standups.AvgMoodScoreBps(0, 0); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := standups.AvgMoodScoreBps(21, 5); got != 420 {
		t.Fatalf("got %d, want 420", got)
	}
	if got := standups.AvgMoodScoreBps(14, 3); got != 467 {
		t.Fatalf("got %d, want 467", got)
	}

	if got := standups.FormatBpsPercent(8571); got != "85.7%" {
		t.Fatalf("got %q, want 85.7%%", got)
	}
	if got := standups.FormatMoodHundredths(420); got != "4.20" {
		t.Fatalf("got %q, want 4.20", got)
	}
	if got := standups.FormatMoodHundredths(0); got != "—" {
		t.Fatalf("got %q, want em dash", got)
	}
}

func TestComputeStreakAndIANATimezone(t *testing.T) {
	// Monday 2026-12-28T04:00:00Z is Sunday 2026-12-27 20:00 in America/Los_Angeles.
	instant := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
	laToday := standups.TodayInTZ(instant, "America/Los_Angeles")
	if laToday.Format(standups.DateLayout) != "2026-12-27" {
		t.Fatalf("LA date = %s, want 2026-12-27", laToday.Format(standups.DateLayout))
	}
	utcToday := standups.TodayInTZ(instant, "UTC")
	if utcToday.Format(standups.DateLayout) != "2026-12-28" {
		t.Fatalf("UTC date = %s, want 2026-12-28", utcToday.Format(standups.DateLayout))
	}

	monFri := []int32{1, 2, 3, 4, 5}
	// Mon 2026-12-28, Fri 2026-12-25, Thu 2026-12-24, Wed 2026-12-23 -> streak 4 across weekend.
	dates := map[string]bool{
		"2026-12-28": true,
		"2026-12-25": true,
		"2026-12-24": true,
		"2026-12-23": true,
		"2026-12-21": true, // gap on Tue 2026-12-22
	}
	monday := standups.DateOnly(2026, 12, 28)
	if got := standups.ComputeStreak(dates, monday, monFri); got != 4 {
		t.Fatalf("Monday streak = %d, want 4", got)
	}
	// Tuesday morning before submitting: grace-skips Tuesday, keeps streak of 4!
	tuesday := standups.DateOnly(2026, 12, 29)
	if got := standups.ComputeStreak(dates, tuesday, monFri); got != 4 {
		t.Fatalf("Tuesday unsubmitted streak = %d, want 4", got)
	}
	// Wednesday morning with Tuesday missed: streak broken -> 0.
	wednesday := standups.DateOnly(2026, 12, 30)
	if got := standups.ComputeStreak(dates, wednesday, monFri); got != 0 {
		t.Fatalf("Wednesday after missed Tuesday streak = %d, want 0", got)
	}
	// Custom schedule (Mon, Wed, Fri)
	mwf := []int32{1, 3, 5}
	mwfDates := map[string]bool{"2026-12-28": true, "2026-12-25": true, "2026-12-23": true}
	if got := standups.ComputeStreak(mwfDates, monday, mwf); got != 3 {
		t.Fatalf("MWF streak = %d, want 3", got)
	}
	// Weekend day with Friday submitted.
	saturday := standups.DateOnly(2026, 12, 26)
	if got := standups.ComputeStreak(map[string]bool{"2026-12-25": true, "2026-12-24": true}, saturday, monFri); got != 2 {
		t.Fatalf("Saturday streak = %d, want 2", got)
	}
}

func TestBlockerTimingAndMemberMetrics(t *testing.T) {
	submitted := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	now := submitted.Add(27*time.Hour + 30*time.Minute)
	if got := standups.BlockerAgeHours(submitted, now); got != 27 {
		t.Fatalf("age hours = %d, want 27", got)
	}
	resolved := submitted.Add(5 * time.Hour)
	if got := standups.BlockerResolutionHours(submitted, &resolved); got != 5 {
		t.Fatalf("resolution hours = %d, want 5", got)
	}
	if got := standups.BlockerResolutionHours(submitted, nil); got != 0 {
		t.Fatalf("nil resolution hours = %d, want 0", got)
	}

	members := []standupsv1alpha1.TeamMember{
		{Name: "Alice", Email: "alice@example.com", Role: "Staff Eng"},
		{Name: "Bob", Email: "bob@example.com", Role: "Backend Eng"},
	}
	today := standups.DateOnly(2026, 12, 29) // Tue
	entries := []standups.Entry{
		{AuthorName: "Alice", AuthorEmail: "alice@example.com", EntryDate: "2026-12-29", Mood: 5},
		{AuthorName: "Alice", AuthorEmail: "alice@example.com", EntryDate: "2026-12-28", Mood: 4, HasBlocker: true, BlockerStatus: standups.BlockerOpen},
		{AuthorName: "Bob", AuthorEmail: "bob@example.com", EntryDate: "2026-12-28", Mood: 3},
	}
	mm := standups.ComputeMemberMetrics(members, entries, today, []int32{1, 2, 3, 4, 5})
	if len(mm) != 2 || mm[0].Email != "alice@example.com" || mm[0].StreakDays != 2 || mm[0].AvgMoodScoreBps != 450 || !mm[0].SubmittedToday || mm[0].OpenBlockers != 1 {
		t.Fatalf("unexpected member metrics: %+v", mm)
	}
	tm := standups.ComputeTeamMetrics(members, entries, today, []int32{1, 2, 3, 4, 5})
	if tm.MemberCount != 2 || tm.EntriesToday != 1 || tm.OpenBlockerCount != 1 || tm.AvgMoodScoreBps != 400 {
		t.Fatalf("unexpected team metrics: %+v", tm)
	}
}

func TestCSVFormulaSanitizationAndMarkdownDigest(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	entries := []standups.Entry{
		{
			ID:            "e1",
			EntryDate:     "2026-12-29",
			TeamName:      "core",
			PromptName:    "daily",
			AuthorName:    "=cmd|' /C calc'!A0",
			AuthorEmail:   "alice@example.com",
			Mood:          4,
			Yesterday:     "+SUM(A1:A2)",
			Today:         "-10+20",
			HasBlocker:    true,
			BlockerStatus: standups.BlockerOpen,
			BlockerText:   "@HYPERLINK(\"http://evil\")",
			BlockerOwner:  "\tlead@example.com",
			SubmittedAt:   now,
			UpdatedAt:     now,
		},
	}
	raw, err := standups.FormatCSV(entries)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d csv rows, want 2", len(records))
	}
	row := records[1]
	for idx, wantPrefix := range map[int]string{
		4:  "'=cmd",
		7:  "'+SUM",
		8:  "'-10+20",
		11: "'\tlead@example.com",
		12: "'@HYPERLINK",
	} {
		if !strings.HasPrefix(row[idx], wantPrefix) {
			t.Fatalf("csv col %d = %q, want prefix %q", idx, row[idx], wantPrefix)
		}
	}

	md := standups.FormatMarkdownDigest("2026-12-23", "2026-12-29", []standups.DigestTeamSection{{
		TeamName:         "core",
		DisplayName:      "Core Platform",
		EntryCount:       1,
		OpenBlockerCount: 1,
		AvgMoodScoreBps:  400,
		ParticipationBps: 8000,
		Entries:          entries,
		ActiveBlockers:   entries,
	}})
	for _, want := range []string{"# Standup Digest (2026-12-23 to 2026-12-29)", "## Core Platform (`core`)", "80.0%", "4.00 / 5", "### Active Blockers"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv(databasetest.EnvURL))
	if baseURL == "" {
		t.Skip("RAILGRID_TEST_POSTGRES_URL is not set")
	}
	ctx := t.Context()

	admin, err := sql.Open("postgres", baseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()

	schema := fmt.Sprintf("standups_rls_%d", time.Now().UnixNano())
	role := fmt.Sprintf("standups_app_%d", time.Now().UnixNano())
	password := "rls_test_pass"

	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE SCHEMA %s`, schema)); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = admin.ExecContext(ctx, fmt.Sprintf(`DROP SCHEMA IF EXISTS %s CASCADE`, schema))
		_, _ = admin.ExecContext(ctx, fmt.Sprintf(`DROP ROLE IF EXISTS %s`, role))
	}()

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	migratedDB, err := database.Open(ctx, database.Options{
		URL:        u.String(),
		Migrations: migrations.Files(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = migratedDB.Close() }()

	// Verify pg_class has RLS enabled & forced and policy railgrid_workspace exists.
	var relRLS, relForce bool
	err = admin.QueryRowContext(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relname = 'standup_entries'`, schema).Scan(&relRLS, &relForce)
	if err != nil {
		t.Fatal(err)
	}
	if !relRLS || !relForce {
		t.Fatalf("standup_entries RLS flags: enabled=%v forced=%v, want true/true", relRLS, relForce)
	}
	var policyCount int
	err = admin.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_policy p
		JOIN pg_class c ON c.oid = p.polrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relname = 'standup_entries' AND p.polname = 'railgrid_workspace'`, schema).Scan(&policyCount)
	if err != nil || policyCount != 1 {
		t.Fatalf("railgrid_workspace policy count = %d, err = %v", policyCount, err)
	}

	// Seed rows into two workspaces.
	wsA := migratedDB.Workspace("ws-alpha")
	wsB := migratedDB.Workspace("ws-beta")
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := standups.UpsertEntry(ctx, wsA, standups.SubmitInput{
		TeamUID: "team-a", TeamName: "alpha", PromptUID: "p-a", PromptName: "daily",
		EntryDate: "2026-12-29", AuthorName: "Alice", AuthorEmail: "alice@alpha.dev",
		Yesterday: "Alpha work", Today: "Alpha next", Mood: 5, Now: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := standups.UpsertEntry(ctx, wsB, standups.SubmitInput{
		TeamUID: "team-b", TeamName: "beta", PromptUID: "p-b", PromptName: "daily",
		EntryDate: "2026-12-29", AuthorName: "Bob", AuthorEmail: "bob@beta.dev",
		Yesterday: "Beta secret", Today: "Beta next", Mood: 2, Now: now,
	}); err != nil {
		t.Fatal(err)
	}

	// Create a non-superuser role without BYPASSRLS.
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '%s'`, role, password)); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`GRANT USAGE ON SCHEMA %s TO %s`, schema, role)); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %s TO %s`, schema, role)); err != nil {
		t.Fatal(err)
	}

	roleURL := *u
	roleURL.User = url.UserPassword(role, password)
	nonSuper, err := sql.Open("postgres", roleURL.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = nonSuper.Close() }()

	// Without railgrid.workspace set, non-superuser sees 0 rows.
	var countNoSetting int
	if err := nonSuper.QueryRowContext(ctx, `SELECT COUNT(*) FROM standup_entries`).Scan(&countNoSetting); err != nil {
		t.Fatal(err)
	}
	if countNoSetting != 0 {
		t.Fatalf("expected 0 rows without workspace setting, got %d", countNoSetting)
	}

	// With railgrid.workspace='ws-alpha', non-superuser sees only ws-alpha rows.
	tx, err := nonSuper.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-alpha', true)`); err != nil {
		t.Fatal(err)
	}
	var countAlpha int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM standup_entries`).Scan(&countAlpha); err != nil {
		t.Fatal(err)
	}
	if countAlpha != 1 {
		t.Fatalf("expected 1 row in ws-alpha, got %d", countAlpha)
	}

	// Attempting to insert a ws-beta row while scoped to ws-alpha must fail WITH CHECK.
	_, err = tx.ExecContext(ctx, `INSERT INTO standup_entries
		(workspace, id, team_uid, team_name, prompt_uid, prompt_name, entry_date, author_name, author_email, mood)
		VALUES ('ws-beta', 'evil-id', 't', 't', 'p', 'p', '2026-12-29', 'Eve', 'eve@evil.dev', 1)`)
	if err == nil {
		t.Fatal("expected RLS WITH CHECK violation inserting cross-workspace row, got nil")
	}
}

func TestConcurrentUpsertIdempotency(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-race")

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	ids := make(chan string, workers)
	baseTime := time.Now().UTC().Truncate(time.Second)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			entry, err := standups.UpsertEntry(ctx, ws, standups.SubmitInput{
				TeamUID:     "team-uid-1",
				TeamName:    "platform",
				PromptUID:   "prompt-uid-1",
				PromptName:  "daily-checkin",
				EntryDate:   "2026-12-29",
				AuthorName:  "Alice",
				AuthorEmail: "Alice@Example.com",
				Yesterday:   fmt.Sprintf("iteration-%d", i),
				Today:       "Ship release",
				Answers:     map[string]string{"confidence": "high"},
				Mood:        int32((i % 5) + 1),
				Now:         baseTime.Add(time.Duration(i) * time.Millisecond),
			})
			if err != nil {
				errs <- err
				return
			}
			ids <- entry.ID
		}(i)
	}
	wg.Wait()
	close(errs)
	close(ids)

	for err := range errs {
		t.Fatalf("concurrent upsert failed: %v", err)
	}

	uniqueIDs := map[string]bool{}
	for id := range ids {
		uniqueIDs[id] = true
	}
	if len(uniqueIDs) != 1 {
		t.Fatalf("expected all concurrent upserts to converge on 1 ID, got %d (%v)", len(uniqueIDs), uniqueIDs)
	}

	rows, err := standups.ListEntriesByTeam(ctx, ws, "team-uid-1", "2026-12-29", "2026-12-29", 50, baseTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected exactly 1 row after %d concurrent upserts, got %d", workers, len(rows))
	}
	if rows[0].AuthorEmail != "alice@example.com" {
		t.Fatalf("expected normalized lowercase email, got %q", rows[0].AuthorEmail)
	}
}

func TestBlockerLifecycleAndCascadeDelete(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws1 := db.Workspace("ws-one")
	ws2 := db.Workspace("ws-two")
	t0 := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

	entry, err := standups.UpsertEntry(ctx, ws1, standups.SubmitInput{
		TeamUID: "t1", TeamName: "core", PromptUID: "p1", PromptName: "daily",
		EntryDate: "2026-12-28", AuthorName: "Carol", AuthorEmail: "carol@example.com",
		Yesterday: "Migrated DB", Today: "Deploy API", BlockerText: "Waiting on TLS cert", Mood: 3, Now: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !entry.HasBlocker || entry.BlockerStatus != standups.BlockerOpen {
		t.Fatalf("expected open blocker, got %+v", entry)
	}

	// Cross-workspace isolation.
	otherBlockers, err := standups.ListBlockers(ctx, ws2, standups.BlockerFilter{Status: "all"}, t0)
	if err != nil || len(otherBlockers.Items) != 0 {
		t.Fatalf("expected 0 blockers in ws2, got %d err=%v", len(otherBlockers.Items), err)
	}

	// Escalate blocker.
	esc, err := standups.EscalateBlocker(ctx, ws1, "t1", entry.ID, "lead@example.com", t0.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if esc.BlockerStatus != standups.BlockerEscalated || esc.BlockerOwner != "lead@example.com" || esc.BlockerEscalatedAt == nil {
		t.Fatalf("unexpected escalated entry: %+v", esc)
	}

	// Re-submitting same day with unchanged blocker text preserves escalated state and owner.
	resub, err := standups.UpsertEntry(ctx, ws1, standups.SubmitInput{
		TeamUID: "t1", TeamName: "core", PromptUID: "p1", PromptName: "daily",
		EntryDate: "2026-12-28", AuthorName: "Carol", AuthorEmail: "carol@example.com",
		Yesterday: "Migrated DB + verified", Today: "Deploy API", BlockerText: "Waiting on TLS cert", Mood: 4, Now: t0.Add(3 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resub.BlockerStatus != standups.BlockerEscalated || resub.BlockerOwner != "lead@example.com" || resub.Mood != 4 {
		t.Fatalf("re-submit should preserve escalation when blocker unchanged: %+v", resub)
	}

	// Resolve blocker.
	res, err := standups.ResolveBlocker(ctx, ws1, "t1", entry.ID, "Cert issued by infra team", t0.Add(6*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if res.BlockerStatus != standups.BlockerResolved || res.ResolutionHours != 6 || res.BlockerResolution != "Cert issued by infra team" {
		t.Fatalf("unexpected resolved entry: %+v", res)
	}

	// Escalating a resolved blocker must fail.
	if _, err := standups.EscalateBlocker(ctx, ws1, "t1", entry.ID, "other@example.com", t0.Add(7*time.Hour)); !errors.Is(err, standups.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState escalating resolved blocker, got %v", err)
	}

	// Entry without blocker cannot be escalated.
	noBlock, err := standups.UpsertEntry(ctx, ws1, standups.SubmitInput{
		TeamUID: "t1", TeamName: "core", PromptUID: "p2", PromptName: "retro",
		EntryDate: "2026-12-28", AuthorName: "Dave", AuthorEmail: "dave@example.com",
		Yesterday: "Tests", Today: "Docs", Mood: 5, Now: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := standups.EscalateBlocker(ctx, ws1, "t1", noBlock.ID, "lead@example.com", t0); !errors.Is(err, standups.ErrNoBlocker) {
		t.Fatalf("expected ErrNoBlocker, got %v", err)
	}

	// Filter checks.
	summary, err := standups.ListBlockers(ctx, ws1, standups.BlockerFilter{Status: "resolved"}, t0.Add(8*time.Hour))
	if err != nil || summary.ResolvedCount != 1 || summary.OpenCount != 0 || summary.EscalatedCount != 0 || len(summary.Items) != 1 {
		t.Fatalf("unexpected blocker summary: %+v err=%v", summary, err)
	}

	// DeleteByPrompt removes only p2 rows.
	if err := standups.DeleteByPrompt(ctx, ws1, "p2"); err != nil {
		t.Fatal(err)
	}
	rem, err := standups.ListEntriesByTeam(ctx, ws1, "t1", "", "", 50, t0)
	if err != nil || len(rem) != 1 || rem[0].PromptUID != "p1" {
		t.Fatalf("expected only p1 entry remaining, got %+v err=%v", rem, err)
	}

	// DeleteByTeam removes remaining p1 rows.
	if err := standups.DeleteByTeam(ctx, ws1, "t1"); err != nil {
		t.Fatal(err)
	}
	rem, err = standups.ListEntriesByTeam(ctx, ws1, "t1", "", "", 50, t0)
	if err != nil || len(rem) != 0 {
		t.Fatalf("expected 0 entries after DeleteByTeam, got %+v err=%v", rem, err)
	}
}
