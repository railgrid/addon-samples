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

package golinks_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	golinksv1alpha1 "github.com/railgrid/addon-samples/addons/go-links/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/go-links/golinks"
	"github.com/railgrid/addon-samples/addons/go-links/migrations"
)

func TestNormalizeSlug(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"handbook", "handbook", false},
		{"go/Handbook", "handbook", false},
		{" /On_Call Docs ", "on-call-docs", false},
		{"q4--roadmap-", "q4-roadmap", false},
		{"a", "a", false},
		{"", "", true},
		{"go/", "", true},
		{"-leading", "", true},
		{"bad!slug", "", true},
		{strings.Repeat("a", golinks.MaxSlugLength+1), "", true},
	}
	for _, tc := range cases {
		got, err := golinks.NormalizeSlug(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeSlug(%q) = %q, want error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeSlug(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeSlug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsSlugUnique(t *testing.T) {
	existing := []golinksv1alpha1.ShortLink{
		{ObjectMeta: metav1.ObjectMeta{Name: "link-a"}, Spec: golinksv1alpha1.ShortLinkSpec{Slug: "handbook"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "link-b"}, Spec: golinksv1alpha1.ShortLinkSpec{Slug: "runbook"}},
	}
	if ok, conflict := golinks.IsSlugUnique(existing, "go/HANDBOOK", ""); ok || conflict != "link-a" {
		t.Fatalf("expected conflict with link-a, got ok=%v conflict=%q", ok, conflict)
	}
	if ok, conflict := golinks.IsSlugUnique(existing, "handbook", "link-a"); !ok || conflict != "" {
		t.Fatalf("expected unique when excluding self, got ok=%v conflict=%q", ok, conflict)
	}
	if ok, conflict := golinks.IsSlugUnique(existing, "roadmap", ""); !ok || conflict != "" {
		t.Fatalf("expected roadmap to be unique, got ok=%v conflict=%q", ok, conflict)
	}
}

func TestValidateTargetURL(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"https://docs.example.com/handbook", "https://docs.example.com/handbook"},
		{"http://intranet.local:8080/status?tab=all", "http://intranet.local:8080/status?tab=all"},
		{"  HTTPS://example.org/path  ", "https://example.org/path"},
	}
	for _, tc := range valid {
		got, err := golinks.ValidateTargetURL(tc.in)
		if err != nil {
			t.Errorf("ValidateTargetURL(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ValidateTargetURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"javascript:alert(1)",
		"JAVASCRIPT:alert(document.cookie)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"file:///etc/passwd",
		"ftp://files.example.com/secret",
		"/relative/path",
		"example.com/no-scheme",
		"https://",
		"https://example.com/\r\nInjected: header",
	}
	for _, raw := range invalid {
		if got, err := golinks.ValidateTargetURL(raw); err == nil {
			t.Errorf("ValidateTargetURL(%q) = %q, want rejection", raw, got)
		}
	}
}

func TestIsExpired(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if expired, _ := golinks.IsExpired("", now); expired {
		t.Fatal("empty expiresAt must not be expired")
	}
	if expired, _ := golinks.IsExpired("2026-12-28T12:00:00Z", now); !expired {
		t.Fatal("past RFC3339 timestamp must be expired")
	}
	if expired, _ := golinks.IsExpired("2026-12-30T12:00:00Z", now); expired {
		t.Fatal("future RFC3339 timestamp must not be expired")
	}
	if expired, _ := golinks.IsExpired("2026-12-29", now); expired {
		t.Fatal("today's date should expire at end of day UTC")
	}
	if expired, _ := golinks.IsExpired("2026-12-28", now); !expired {
		t.Fatal("yesterday's date must be expired")
	}
}

func TestClassifyUserAgent(t *testing.T) {
	if got := golinks.ClassifyUserAgent("curl/8.7.1"); got != "cli" {
		t.Fatalf("curl UA = %q, want cli", got)
	}
	if got := golinks.ClassifyUserAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Mobile/15E148"); got != "mobile" {
		t.Fatalf("iphone UA = %q, want mobile", got)
	}
	if got := golinks.ClassifyUserAgent("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/131.0"); got != "desktop" {
		t.Fatalf("desktop UA = %q, want desktop", got)
	}
	if got := golinks.ClassifyUserAgent("Slackbot-LinkExpanding 1.0"); got != "bot" {
		t.Fatalf("bot UA = %q, want bot", got)
	}
	if got := golinks.ClassifyUserAgent(""); got != "unknown" {
		t.Fatalf("empty UA = %q, want unknown", got)
	}
}

func TestClickCRUDAndCrossWorkspaceIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA := db.Workspace("team-alpha")
	teamB := db.Workspace("team-beta")
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	// Record clicks in team-alpha.
	rec1, stats1, err := golinks.RecordClick(ctx, teamA, golinks.ClickInput{
		LinkUID:   "uid-handbook",
		LinkName:  "handbook",
		Slug:      "handbook",
		Actor:     "alice@example.com",
		Referrer:  "https://slack.com/archives/C123",
		Source:    "console",
		UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/131.0",
		ClickedAt: now.Add(-2 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("RecordClick 1: %v", err)
	}
	if rec1.Referrer != "slack.com" || rec1.UserAgentGroup != "desktop" || stats1.ClickCount != 1 || stats1.UniqueActors != 1 {
		t.Fatalf("unexpected first click/stats: rec=%+v stats=%+v", rec1, stats1)
	}

	_, stats2, err := golinks.RecordClick(ctx, teamA, golinks.ClickInput{
		LinkUID:   "uid-handbook",
		LinkName:  "handbook",
		Slug:      "handbook",
		Actor:     "bob@example.com",
		Referrer:  "",
		Source:    "mcp",
		UserAgent: "curl/8.7.1",
		ClickedAt: now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("RecordClick 2: %v", err)
	}
	if stats2.ClickCount != 2 || stats2.UniqueActors != 2 {
		t.Fatalf("unexpected second stats: %+v", stats2)
	}

	_, _, err = golinks.RecordClick(ctx, teamA, golinks.ClickInput{
		LinkUID:   "uid-runbook",
		LinkName:  "runbook",
		Slug:      "runbook",
		Actor:     "alice@example.com",
		Referrer:  "github.com",
		Source:    "redirect",
		UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0) Mobile/15E148",
		ClickedAt: now.Add(-10 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("RecordClick 3: %v", err)
	}

	// Record click in team-beta (must never leak into team-alpha).
	if _, _, err := golinks.RecordClick(ctx, teamB, golinks.ClickInput{
		LinkUID:   "uid-handbook",
		LinkName:  "handbook",
		Slug:      "handbook",
		Actor:     "eve@evil.example",
		Referrer:  "evil.example",
		Source:    "api",
		ClickedAt: now.Add(-1 * time.Hour),
	}); err != nil {
		t.Fatalf("RecordClick teamB: %v", err)
	}

	total, clicks7d, actors, err := golinks.GetWorkspaceTotals(ctx, teamA, now)
	if err != nil {
		t.Fatalf("GetWorkspaceTotals: %v", err)
	}
	if total != 3 || clicks7d != 2 || actors != 2 {
		t.Fatalf("teamA totals = (%d, %d, %d), want (3, 2, 2)", total, clicks7d, actors)
	}

	byLink, err := golinks.GetWorkspaceStatsByLink(ctx, teamA)
	if err != nil {
		t.Fatalf("GetWorkspaceStatsByLink: %v", err)
	}
	if byLink["uid-handbook"].ClickCount != 2 || byLink["uid-runbook"].ClickCount != 1 {
		t.Fatalf("unexpected stats by link: %+v", byLink)
	}

	analytics, err := golinks.GetAnalytics(ctx, teamA, "", "", 14, now)
	if err != nil {
		t.Fatalf("GetAnalytics workspace: %v", err)
	}
	if len(analytics.DailySeries) != 14 {
		t.Fatalf("daily series length = %d, want 14", len(analytics.DailySeries))
	}
	if analytics.TotalClicks != 3 || analytics.UniqueActors != 2 {
		t.Fatalf("analytics totals = (%d, %d), want (3, 2)", analytics.TotalClicks, analytics.UniqueActors)
	}
	if len(analytics.TopLinks) != 2 || analytics.TopLinks[0].Slug != "handbook" || analytics.TopLinks[0].Clicks != 2 {
		t.Fatalf("unexpected top links: %+v", analytics.TopLinks)
	}
	if len(analytics.Referrers) != 3 {
		t.Fatalf("unexpected referrers: %+v", analytics.Referrers)
	}
	if len(analytics.Sources) != 3 {
		t.Fatalf("unexpected sources: %+v", analytics.Sources)
	}
	if len(analytics.RecentClicks) != 3 {
		t.Fatalf("unexpected recent clicks count: %d", len(analytics.RecentClicks))
	}

	// Single-link analytics.
	linkAnalytics, err := golinks.GetAnalytics(ctx, teamA, "uid-handbook", "handbook", 14, now)
	if err != nil {
		t.Fatalf("GetAnalytics single link: %v", err)
	}
	if linkAnalytics.TotalClicks != 2 || linkAnalytics.UniqueActors != 2 || linkAnalytics.LinkName != "handbook" {
		t.Fatalf("unexpected single-link analytics: %+v", linkAnalytics)
	}

	// Finalizer cleanup deletes only teamA's uid-handbook rows, leaving teamA's
	// other links and teamB's rows untouched.
	if err := golinks.DeleteLinkRows(ctx, teamA, "uid-handbook"); err != nil {
		t.Fatalf("DeleteLinkRows: %v", err)
	}
	after, err := golinks.GetLinkStats(ctx, teamA, "uid-handbook")
	if err != nil {
		t.Fatalf("GetLinkStats after delete: %v", err)
	}
	if after.ClickCount != 0 {
		t.Fatalf("expected 0 clicks after finalizer delete, got %d", after.ClickCount)
	}
	betaStats, err := golinks.GetLinkStats(ctx, teamB, "uid-handbook")
	if err != nil {
		t.Fatalf("GetLinkStats teamB: %v", err)
	}
	if betaStats.ClickCount != 1 {
		t.Fatalf("teamB clicks affected by teamA delete: got %d, want 1", betaStats.ClickCount)
	}
}

func TestRowLevelSecurityNonSuperuser(t *testing.T) {
	connURL := databasetest.URLAs(t, "golinks_app")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: connURL, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("opening database as non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Seed rows through workspace-scoped handles.
	if _, _, err := golinks.RecordClick(ctx, db.Workspace("ws-one"), golinks.ClickInput{
		LinkUID:  "uid-1",
		LinkName: "docs",
		Slug:     "docs",
		Actor:    "alice",
		Source:   "console",
	}); err != nil {
		t.Fatalf("RecordClick ws-one: %v", err)
	}
	if _, _, err := golinks.RecordClick(ctx, db.Workspace("ws-two"), golinks.ClickInput{
		LinkUID:  "uid-2",
		LinkName: "metrics",
		Slug:     "metrics",
		Actor:    "bob",
		Source:   "api",
	}); err != nil {
		t.Fatalf("RecordClick ws-two: %v", err)
	}

	raw, err := sql.Open("postgres", connURL)
	if err != nil {
		t.Fatalf("opening raw non-superuser conn: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	// Verify table has RLS enabled AND forced.
	var rlsEnabled, rlsForced bool
	if err := raw.QueryRowContext(ctx, `
		SELECT relrowsecurity, relforcerowsecurity
		FROM pg_class
		WHERE oid = 'golink_clicks'::regclass`).Scan(&rlsEnabled, &rlsForced); err != nil {
		t.Fatalf("checking pg_class RLS flags: %v", err)
	}
	if !rlsEnabled || !rlsForced {
		t.Fatalf("golink_clicks RLS flags: relrowsecurity=%v relforcerowsecurity=%v, want both true", rlsEnabled, rlsForced)
	}

	// Verify WITH CHECK policy exists on golink_clicks.
	var withCheck sql.NullString
	if err := raw.QueryRowContext(ctx, `
		SELECT with_check
		FROM pg_policies
		WHERE tablename = 'golink_clicks' AND schemaname = current_schema()
		LIMIT 1`).Scan(&withCheck); err != nil {
		t.Fatalf("checking pg_policies WITH CHECK: %v", err)
	}
	if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
		t.Fatalf("expected non-empty WITH CHECK policy on golink_clicks, got %+v", withCheck)
	}

	// Unscoped SELECT without railgrid.workspace setting must return 0 rows.
	var unscopedCount int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM golink_clicks`).Scan(&unscopedCount); err != nil {
		t.Fatalf("unscoped SELECT failed: %v", err)
	}
	if unscopedCount != 0 {
		t.Fatalf("unscoped SELECT returned %d rows, want 0", unscopedCount)
	}

	// Cross-workspace INSERT while scoped to ws-one must be rejected by WITH CHECK.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-one', true)`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("set_config: %v", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO golink_clicks (workspace, id, link_uid, link_name, slug, source, user_agent_group)
		VALUES ('ws-two', 'clk_cross', 'uid-x', 'x', 'x', 'api', 'unknown')`)
	_ = tx.Rollback()
	if err == nil {
		t.Fatal("cross-workspace INSERT succeeded, want RLS WITH CHECK rejection")
	}

	// Scoped SELECT for ws-one must see only ws-one's row.
	wsOneStats, err := golinks.GetLinkStats(ctx, db.Workspace("ws-one"), "uid-1")
	if err != nil || wsOneStats.ClickCount != 1 {
		t.Fatalf("ws-one GetLinkStats(uid-1) = %+v, %v", wsOneStats, err)
	}
	crossRead, err := golinks.GetLinkStats(ctx, db.Workspace("ws-one"), "uid-2")
	if err != nil || crossRead.ClickCount != 0 {
		t.Fatalf("ws-one GetLinkStats(uid-2) = %+v, %v, want 0", crossRead, err)
	}
}
