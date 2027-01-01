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

package changelog_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/railgrid/addon-samples/addons/changelog/changelog"
	"github.com/railgrid/addon-samples/addons/changelog/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestValidationAndHelpers(t *testing.T) {
	email, err := changelog.ValidateEmail("  Alice@Example.COM ")
	if err != nil || email != "alice@example.com" {
		t.Fatalf("ValidateEmail = %q, %v; want alice@example.com", email, err)
	}
	for _, bad := range []string{"", "not-an-email", "missing@domain", "@example.com", "a b@example.com"} {
		if _, err := changelog.ValidateEmail(bad); err == nil {
			t.Errorf("ValidateEmail(%q) succeeded, want error", bad)
		}
	}
	if _, err := changelog.ValidateEmoji("rocket"); err != nil {
		t.Fatalf("unexpected emoji error: %v", err)
	}
	if _, err := changelog.ValidateEmoji("poop"); err == nil {
		t.Fatal("expected error for unsupported emoji")
	}
	if got := changelog.NormalizeAreaRef("  "); got != changelog.AllAreas {
		t.Fatalf("NormalizeAreaRef empty = %q, want *", got)
	}
	if got := changelog.EngagementRate(0, 5); got != 0 {
		t.Fatalf("EngagementRate(0, 5) = %v, want 0", got)
	}
	if got := changelog.EngagementRate(8, 2); got != 25.0 {
		t.Fatalf("EngagementRate(8, 2) = %v, want 25.0", got)
	}
	if src, err := changelog.ValidateSource(""); err != nil || src != "console" {
		t.Fatalf("ValidateSource empty = %q, %v; want console", src, err)
	}
	if _, err := changelog.ValidateSource("email"); err == nil {
		t.Fatal("expected error for unsupported source")
	}

	agg := changelog.AggregateReactions([]changelog.ReactionRow{
		{Actor: "alice", Emoji: "rocket"},
		{Actor: "bob", Emoji: "rocket"},
		{Actor: "alice", Emoji: "heart"},
	}, "alice")
	if len(agg) != len(changelog.AllowedEmojis) {
		t.Fatalf("expected %d emoji slots, got %d", len(changelog.AllowedEmojis), len(agg))
	}
	if agg[0].Emoji != "rocket" || agg[0].Count != 2 || !agg[0].Reacted {
		t.Fatalf("unexpected rocket summary: %+v", agg[0])
	}
	if agg[1].Emoji != "heart" || agg[1].Count != 1 || !agg[1].Reacted {
		t.Fatalf("unexpected heart summary: %+v", agg[1])
	}
	if agg[2].Emoji != "celebrate" || agg[2].Count != 0 || agg[2].Reacted {
		t.Fatalf("unexpected celebrate summary: %+v", agg[2])
	}

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	series := changelog.BuildDailySeries(now, 14, map[string]int64{"2026-12-29": 7}, map[string]int64{"2026-12-28": 3})
	if len(series) != 14 {
		t.Fatalf("expected 14 points, got %d", len(series))
	}
	if series[13].Date != "2026-12-29" || series[13].Views != 7 {
		t.Fatalf("unexpected last point: %+v", series[13])
	}
	if series[12].Date != "2026-12-28" || series[12].Reactions != 3 {
		t.Fatalf("unexpected second-to-last point: %+v", series[12])
	}

	groups := changelog.GroupByMonth([]changelog.FeedGroupItem{
		{Name: "r-old", PublishedAt: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)},
		{Name: "r-new", PublishedAt: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)},
		{Name: "r-pin", PublishedAt: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Pinned: true},
	})
	if len(groups) != 3 || groups[0].Names[0] != "r-pin" || groups[1].Month != "2026-12" || groups[2].Month != "2026-11" {
		t.Fatalf("unexpected month groups: %+v", groups)
	}
}

func TestReactionsToggleDedupAndIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA, teamB := db.Workspace("team-a"), db.Workspace("team-b")

	// Add reaction in team-a.
	added, total, summaries, err := changelog.ToggleReaction(ctx, teamA, "uid-1", "v2-4-0", "alice", "rocket", "toggle")
	if err != nil || !added || total != 1 || summaries[0].Count != 1 || !summaries[0].Reacted {
		t.Fatalf("add reaction: added=%v total=%d summaries=%+v err=%v", added, total, summaries, err)
	}

	// Mode "add" is idempotent / deduplicated.
	added, total, _, err = changelog.ToggleReaction(ctx, teamA, "uid-1", "v2-4-0", "alice", "rocket", "add")
	if err != nil || added || total != 1 {
		t.Fatalf("dedup add reaction: added=%v total=%d err=%v", added, total, err)
	}

	// Second actor adds same emoji.
	added, total, summaries, err = changelog.ToggleReaction(ctx, teamA, "uid-1", "v2-4-0", "bob", "rocket", "toggle")
	if err != nil || !added || total != 2 || summaries[0].Count != 2 {
		t.Fatalf("bob reaction: added=%v total=%d summaries=%+v err=%v", added, total, summaries, err)
	}

	// Workspace team-b sees zero reactions on same UID.
	_, bTotal, err := changelog.ListReactionsForRelease(ctx, teamB, "uid-1", "alice")
	if err != nil || bTotal != 0 {
		t.Fatalf("cross-workspace leakage: bTotal=%d err=%v", bTotal, err)
	}

	// Toggle off alice's reaction.
	added, total, summaries, err = changelog.ToggleReaction(ctx, teamA, "uid-1", "v2-4-0", "alice", "rocket", "toggle")
	if err != nil || added || total != 1 || summaries[0].Reacted {
		t.Fatalf("toggle off: added=%v total=%d summaries=%+v err=%v", added, total, summaries, err)
	}
}

func TestSubscribersDedupAndAreaCounts(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA, teamB := db.Workspace("team-a"), db.Workspace("team-b")

	sub1, created, err := changelog.Subscribe(ctx, teamA, "Alice@Example.com", "platform", true)
	if err != nil || !created || sub1.Email != "alice@example.com" || sub1.ProductAreaRef != "platform" {
		t.Fatalf("subscribe 1: sub=%+v created=%v err=%v", sub1, created, err)
	}
	// Duplicate with different casing updates/reuses the existing row.
	sub2, created, err := changelog.Subscribe(ctx, teamA, "alice@example.com", "platform", true)
	if err != nil || created || sub2.ID != sub1.ID {
		t.Fatalf("subscribe dup: sub=%+v created=%v err=%v", sub2, created, err)
	}
	// Wildcard subscriber.
	if _, _, err := changelog.Subscribe(ctx, teamA, "bob@example.com", "", true); err != nil {
		t.Fatal(err)
	}
	// Inactive subscriber should not count as active.
	if _, _, err := changelog.Subscribe(ctx, teamA, "charlie@example.com", "platform", false); err != nil {
		t.Fatal(err)
	}
	// Same email in another workspace must be completely isolated.
	if _, _, err := changelog.Subscribe(ctx, teamB, "alice@example.com", "platform", true); err != nil {
		t.Fatal(err)
	}

	unique, wildcard, byArea, err := changelog.CountSubscribersByArea(ctx, teamA)
	if err != nil {
		t.Fatal(err)
	}
	if unique != 2 || wildcard != 1 || byArea["platform"] != 1 {
		t.Fatalf("counts: unique=%d wildcard=%d byArea=%v", unique, wildcard, byArea)
	}
	subs, err := changelog.ListSubscribers(ctx, teamA, "platform", true)
	if err != nil || len(subs) != 2 {
		t.Fatalf("platform active subs including wildcard: len=%d err=%v", len(subs), err)
	}
}

func TestEngagementRollupAndFinalizerCleanup(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA, teamB := db.Workspace("team-a"), db.Workspace("team-b")
	now := time.Now().UTC()

	for i := 0; i < 3; i++ {
		if _, err := changelog.RecordView(ctx, teamA, "uid-r1", "release-1", "viewer", "console", now.Add(-time.Duration(i)*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := changelog.RecordView(ctx, teamA, "uid-r2", "release-2", "viewer", "feed", now); err != nil {
		t.Fatal(err)
	}
	if _, err := changelog.RecordView(ctx, teamB, "uid-r1", "release-1", "other-viewer", "console", now); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := changelog.ToggleReaction(ctx, teamA, "uid-r1", "release-1", "alice", "celebrate", "add"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := changelog.ToggleReaction(ctx, teamB, "uid-r1", "release-1", "eve", "heart", "add"); err != nil {
		t.Fatal(err)
	}

	series, err := changelog.DailySeries(ctx, teamA, now, 14)
	if err != nil || len(series) != 14 {
		t.Fatalf("DailySeries: len=%d err=%v", len(series), err)
	}
	var sumViews, sumReactions int64
	for _, p := range series {
		sumViews += p.Views
		sumReactions += p.Reactions
	}
	if sumViews != 4 || sumReactions != 1 {
		t.Fatalf("series sums: views=%d reactions=%d; want 4, 1", sumViews, sumReactions)
	}

	top, err := changelog.TopReleases(ctx, teamA, "alice", 10)
	if err != nil || len(top) != 2 || top[0].ReleaseName != "release-1" || top[0].ViewCount != 3 || top[0].ReactionCount != 1 {
		t.Fatalf("TopReleases: %+v err=%v", top, err)
	}
	if top[0].EngagementRate != 33.3 {
		t.Fatalf("EngagementRate = %v, want 33.3", top[0].EngagementRate)
	}

	// Finalizer cleanup deletes only team-a's rows for uid-r1.
	if err := changelog.DeleteReleaseRows(ctx, teamA, "uid-r1"); err != nil {
		t.Fatal(err)
	}
	if cnt, err := changelog.CountViewsForRelease(ctx, teamA, "uid-r1"); err != nil || cnt != 0 {
		t.Fatalf("views after delete: %d err=%v", cnt, err)
	}
	if _, rcnt, err := changelog.ListReactionsForRelease(ctx, teamA, "uid-r1", "alice"); err != nil || rcnt != 0 {
		t.Fatalf("reactions after delete: %d err=%v", rcnt, err)
	}
	// team-b's rows for uid-r1 remain untouched.
	if cnt, err := changelog.CountViewsForRelease(ctx, teamB, "uid-r1"); err != nil || cnt != 1 {
		t.Fatalf("team-b views affected: %d err=%v", cnt, err)
	}
	if _, rcnt, err := changelog.ListReactionsForRelease(ctx, teamB, "uid-r1", "eve"); err != nil || rcnt != 1 {
		t.Fatalf("team-b reactions affected: %d err=%v", rcnt, err)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	url := databasetest.URLAs(t, "changelog_rls")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("database.Open as non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Seed rows for two workspaces using the SDK handle.
	if _, _, err := changelog.Subscribe(ctx, db.Workspace("ws-alpha"), "alpha@example.com", "core", true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := changelog.ToggleReaction(ctx, db.Workspace("ws-alpha"), "uid-a", "rel-a", "alice", "rocket", "add"); err != nil {
		t.Fatal(err)
	}
	if _, err := changelog.RecordView(ctx, db.Workspace("ws-alpha"), "uid-a", "rel-a", "alice", "console", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := changelog.Subscribe(ctx, db.Workspace("ws-beta"), "beta@example.com", "core", true); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	// Confirm the connecting role is neither superuser nor bypassrls.
	var bypasses bool
	if err := raw.QueryRowContext(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&bypasses); err != nil {
		t.Fatal(err)
	}
	if bypasses {
		t.Fatal("expected non-superuser role without BYPASSRLS")
	}

	tables := []string{"changelog_subscribers", "changelog_reactions", "changelog_views"}
	for _, tbl := range tables {
		var enabled, forced bool
		if err := raw.QueryRowContext(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relname = $1`, tbl).Scan(&enabled, &forced); err != nil {
			t.Fatalf("checking RLS flags on %s: %v", tbl, err)
		}
		if !enabled || !forced {
			t.Fatalf("table %s: relrowsecurity=%v relforcerowsecurity=%v; want true, true", tbl, enabled, forced)
		}

		var qual, withCheck sql.NullString
		if err := raw.QueryRowContext(ctx, `SELECT qual, with_check FROM pg_policies
			WHERE schemaname = current_schema() AND tablename = $1 AND policyname = 'railgrid_workspace'`, tbl).Scan(&qual, &withCheck); err != nil {
			t.Fatalf("checking pg_policies on %s: %v", tbl, err)
		}
		if !qual.Valid || !withCheck.Valid || !strings.Contains(withCheck.String, "railgrid.workspace") {
			t.Fatalf("table %s: policy missing WITH CHECK on railgrid.workspace (qual=%v with_check=%v)", tbl, qual, withCheck)
		}

		// Unscoped SELECT without railgrid.workspace returns 0 rows.
		var cnt int
		if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tbl).Scan(&cnt); err != nil {
			t.Fatalf("unscoped select on %s: %v", tbl, err)
		}
		if cnt != 0 {
			t.Fatalf("unscoped select on %s returned %d rows, want 0", tbl, cnt)
		}
	}

	// Cross-workspace INSERT under ws-alpha must be rejected by WITH CHECK.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-alpha', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO changelog_subscribers (workspace, id, email, product_area_ref, active)
		VALUES ('ws-beta', 'bad-id', 'eve@example.com', '*', true)`); err == nil {
		t.Fatal("expected cross-workspace INSERT to be rejected by RLS WITH CHECK")
	} else if !strings.Contains(strings.ToLower(err.Error()), "row-level security") {
		t.Fatalf("expected row-level security violation, got: %v", err)
	}
}
