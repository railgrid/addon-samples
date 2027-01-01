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

package wiki_test

import (
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/addon-samples/addons/wiki/migrations"
	"github.com/railgrid/addon-samples/addons/wiki/wiki"
)

func TestEstimateReadingMinutes(t *testing.T) {
	if got := wiki.EstimateReadingMinutes(""); got != 0 {
		t.Fatalf("empty text: got %d, want 0", got)
	}
	if got := wiki.EstimateReadingMinutes("   \n\t  "); got != 0 {
		t.Fatalf("whitespace text: got %d, want 0", got)
	}
	if got := wiki.EstimateReadingMinutes("short doc"); got != 1 {
		t.Fatalf("2 words: got %d, want 1", got)
	}
	words450 := strings.Repeat("word ", 450)
	if got := wiki.EstimateReadingMinutes(words450); got != 3 {
		t.Fatalf("450 words: got %d, want 3", got)
	}
}

func TestExtractLinks(t *testing.T) {
	md := `See [[getting-started]] and [[architecture-overview|Architecture]]. Also [[GETTING-STARTED]] again and [[ ]].`
	got := wiki.ExtractLinks(md)
	want := []string{"getting-started", "architecture-overview"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("ExtractLinks = %v, want %v", got, want)
	}
	if empty := wiki.ExtractLinks("plain text"); len(empty) != 0 {
		t.Fatalf("expected empty links, got %v", empty)
	}
}

func TestBuildTreeCycleSafe(t *testing.T) {
	pages := []wiki.TreeInput{
		{Name: "root", Title: "Root", SpaceRef: "eng"},
		{Name: "child", Title: "Child", SpaceRef: "eng", ParentPageRef: "root"},
		{Name: "grandchild", Title: "Grandchild", SpaceRef: "eng", ParentPageRef: "child"},
		{Name: "orphan", Title: "Orphan", SpaceRef: "eng", ParentPageRef: "missing-page"},
		{Name: "cyc-a", Title: "Cycle A", SpaceRef: "eng", ParentPageRef: "cyc-b"},
		{Name: "cyc-b", Title: "Cycle B", SpaceRef: "eng", ParentPageRef: "cyc-a"},
		{Name: "self", Title: "Self", SpaceRef: "eng", ParentPageRef: "self"},
	}
	roots := wiki.BuildTree(pages)
	if len(roots) != 5 {
		t.Fatalf("expected 5 root nodes (root, orphan, cyc-a, cyc-b, self), got %d", len(roots))
	}
	var rootNode *wiki.TreeNode
	for _, n := range roots {
		if n.Name == "root" {
			rootNode = n
		}
	}
	if rootNode == nil || len(rootNode.Children) != 1 || rootNode.Children[0].Name != "child" || len(rootNode.Children[0].Children) != 1 {
		t.Fatalf("unexpected tree hierarchy under root: %+v", rootNode)
	}
}

func TestDiffLines(t *testing.T) {
	diff := wiki.DiffLines(1, 2, "alpha\nbeta\ngamma", "alpha\nbeta-updated\ngamma\ndelta")
	if diff.FromVersion != 1 || diff.ToVersion != 2 {
		t.Fatalf("versions mismatch: %+v", diff)
	}
	if diff.Unchanged != 2 || diff.Removed != 1 || diff.Added != 2 {
		t.Fatalf("counts mismatch: %+v", diff)
	}
}

func TestSlugify(t *testing.T) {
	if got := wiki.Slugify("  Hello, World! v2.0  "); got != "hello-world-v2-0" {
		t.Fatalf("Slugify = %q", got)
	}
}

func TestCreateRevisionConcurrentIncrement(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team1")

	const writers = 8
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := wiki.CreateRevision(ctx, ws, wiki.CreateRevisionInput{
				PageUID:      "uid-concurrent",
				PageName:     "runbook",
				SpaceRef:     "ops",
				Title:        "Incident Runbook",
				BodyMarkdown: strings.Repeat("step ", n+1),
				Summary:      "Concurrent revision test",
				ChangeNote:   "parallel edit",
				Editor:       "alice",
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent CreateRevision failed: %v", err)
		}
	}

	revs, err := wiki.ListRevisions(ctx, ws, "uid-concurrent", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != writers {
		t.Fatalf("expected %d revisions, got %d", writers, len(revs))
	}
	// Verify strictly contiguous versions from writers down to 1.
	for i, r := range revs {
		wantVer := writers - i
		if r.Version != wantVer {
			t.Fatalf("revision[%d].Version = %d, want %d", i, r.Version, wantVer)
		}
	}
}

func TestRevertCreatesNewRevision(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team1")

	v1, err := wiki.CreateRevision(ctx, ws, wiki.CreateRevisionInput{
		PageUID:      "uid-guide",
		PageName:     "guide",
		SpaceRef:     "eng",
		Title:        "Deploy Guide v1",
		BodyMarkdown: "line one\noriginal content",
		Summary:      "Original summary",
		ChangeNote:   "Initial draft",
		Editor:       "alice",
	})
	if err != nil || v1.Version != 1 {
		t.Fatalf("v1 = %+v, err = %v", v1, err)
	}
	v2, err := wiki.CreateRevision(ctx, ws, wiki.CreateRevisionInput{
		PageUID:      "uid-guide",
		PageName:     "guide",
		SpaceRef:     "eng",
		Title:        "Deploy Guide v2",
		BodyMarkdown: "line one\nbad edit",
		Summary:      "Modified summary",
		ChangeNote:   "Updated steps",
		Editor:       "bob",
	})
	if err != nil || v2.Version != 2 {
		t.Fatalf("v2 = %+v, err = %v", v2, err)
	}

	// Revert to v1: MUST append v3 without deleting v1 or v2.
	v3, err := wiki.RevertToRevision(ctx, ws, "uid-guide", "guide", "eng", 1, "carol")
	if err != nil {
		t.Fatal(err)
	}
	if v3.Version != 3 || v3.Title != v1.Title || v3.BodyMarkdown != v1.BodyMarkdown || v3.Summary != v1.Summary {
		t.Fatalf("unexpected reverted revision v3: %+v", v3)
	}
	if !strings.Contains(v3.ChangeNote, "v1") {
		t.Fatalf("expected change note to mention v1, got %q", v3.ChangeNote)
	}

	revs, err := wiki.ListRevisions(ctx, ws, "uid-guide", 20)
	if err != nil || len(revs) != 3 {
		t.Fatalf("expected 3 immutable revisions, got %d (err=%v)", len(revs), err)
	}

	// Diff between v2 and v3 should show the restored content.
	diff := wiki.DiffLines(v2.Version, v3.Version, v2.BodyMarkdown, v3.BodyMarkdown)
	if diff.Added != 1 || diff.Removed != 1 {
		t.Fatalf("unexpected diff v2->v3: %+v", diff)
	}

	// Missing version returns ErrNotFound.
	if _, err := wiki.RevertToRevision(ctx, ws, "uid-guide", "guide", "eng", 99, "carol"); !errors.Is(err, wiki.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for v99, got %v", err)
	}
}

func TestSearchPagesFullTextAndLatestOnly(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team1")

	// Page A: highly relevant to "postgres replication" in eng space.
	if _, err := wiki.CreateRevision(ctx, ws, wiki.CreateRevisionInput{
		PageUID:      "uid-a",
		PageName:     "pg-ha",
		SpaceRef:     "eng",
		Title:        "PostgreSQL Replication Architecture",
		BodyMarkdown: "Streaming postgres replication and postgres replication failover procedures for production clusters.",
		Summary:      "HA postgres replication guide",
		Editor:       "alice",
	}); err != nil {
		t.Fatal(err)
	}
	// Page B: mentions deprecated keyword only in v1, replaced in v2.
	if _, err := wiki.CreateRevision(ctx, ws, wiki.CreateRevisionInput{
		PageUID:      "uid-b",
		PageName:     "legacy-ops",
		SpaceRef:     "ops",
		Title:        "Legacy Runbook",
		BodyMarkdown: "Old obsidianvault secret procedure.",
		Editor:       "bob",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := wiki.CreateRevision(ctx, ws, wiki.CreateRevisionInput{
		PageUID:      "uid-b",
		PageName:     "legacy-ops",
		SpaceRef:     "ops",
		Title:        "Modern Runbook",
		BodyMarkdown: "Postgres replication quick check for on-call engineers.",
		Editor:       "bob",
	}); err != nil {
		t.Fatal(err)
	}

	hits, err := wiki.SearchPages(ctx, ws, "postgres replication", "", 25)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected 2 hits, got %d: %+v", len(hits), hits)
	}
	if hits[0].PageName != "pg-ha" {
		t.Fatalf("expected pg-ha ranked first, got %s (ranks: %f vs %f)", hits[0].PageName, hits[0].Rank, hits[1].Rank)
	}
	if !strings.Contains(hits[0].Snippet, "<mark>") {
		t.Fatalf("expected ts_headline <mark> snippet, got %q", hits[0].Snippet)
	}

	// Space filter narrows results.
	opsHits, err := wiki.SearchPages(ctx, ws, "postgres replication", "ops", 25)
	if err != nil || len(opsHits) != 1 || opsHits[0].PageName != "legacy-ops" {
		t.Fatalf("expected only legacy-ops in ops space, got %+v (err=%v)", opsHits, err)
	}

	// Superseded text from v1 must NOT match search against latest revision.
	staleHits, err := wiki.SearchPages(ctx, ws, "obsidianvault", "", 25)
	if err != nil || len(staleHits) != 0 {
		t.Fatalf("expected 0 hits for superseded v1 text, got %+v (err=%v)", staleHits, err)
	}
}

func TestWorkspaceIsolationAndDeletePageRows(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA, teamB := db.Workspace("teama"), db.Workspace("teamb")

	if _, err := wiki.CreateRevision(ctx, teamA, wiki.CreateRevisionInput{
		PageUID: "uid-shared", PageName: "handbook", SpaceRef: "people",
		Title: "Team A Handbook", BodyMarkdown: "Onboarding policy for alpha squad.", Editor: "alice",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := wiki.CreateRevision(ctx, teamB, wiki.CreateRevisionInput{
		PageUID: "uid-shared", PageName: "handbook", SpaceRef: "people",
		Title: "Team B Handbook", BodyMarkdown: "Onboarding policy for beta squad.", Editor: "mallory",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := wiki.RecordView(ctx, teamA, "uid-shared", "handbook", "alice", "console"); err != nil {
		t.Fatal(err)
	}
	if _, err := wiki.RecordView(ctx, teamA, "uid-shared", "handbook", "bob", "search"); err != nil {
		t.Fatal(err)
	}
	if _, err := wiki.RecordView(ctx, teamB, "uid-shared", "handbook", "mallory", "mcp"); err != nil {
		t.Fatal(err)
	}

	// Team A stats and search cannot see Team B.
	statsA, err := wiki.GetPageStats(ctx, teamA, "uid-shared")
	if err != nil || statsA.RevisionCount != 1 || statsA.ViewCount != 2 {
		t.Fatalf("unexpected teamA stats: %+v (err=%v)", statsA, err)
	}
	wsStatsA, err := wiki.GetWorkspaceStats(ctx, teamA, 10)
	if err != nil || wsStatsA.TotalRevisions != 1 || wsStatsA.TotalViews != 2 {
		t.Fatalf("unexpected teamA workspace stats: %+v (err=%v)", wsStatsA, err)
	}
	hitsA, err := wiki.SearchPages(ctx, teamA, "beta", "", 10)
	if err != nil || len(hitsA) != 0 {
		t.Fatalf("teamA leaked teamB search hit: %+v (err=%v)", hitsA, err)
	}

	// Finalizer cleanup deletes Team A's rows without affecting Team B.
	if err := wiki.DeletePageRows(ctx, teamA, "uid-shared"); err != nil {
		t.Fatal(err)
	}
	statsAAfter, err := wiki.GetPageStats(ctx, teamA, "uid-shared")
	if err != nil || statsAAfter.RevisionCount != 0 || statsAAfter.ViewCount != 0 {
		t.Fatalf("expected teamA rows deleted, got %+v (err=%v)", statsAAfter, err)
	}
	statsB, err := wiki.GetPageStats(ctx, teamB, "uid-shared")
	if err != nil || statsB.RevisionCount != 1 || statsB.ViewCount != 1 {
		t.Fatalf("teamB rows should remain intact, got %+v (err=%v)", statsB, err)
	}
}

func TestForcedRLS(t *testing.T) {
	url := databasetest.URLAs(t, "wiki_rls")
	ctx := t.Context()

	// Open with the non-superuser role through sdk/database so migrations apply
	// and forced RLS policies are installed on the owned schema.
	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("database.Open as non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	wsA := db.Workspace("wsalpha")
	wsB := db.Workspace("wsbeta")
	if _, err := wiki.CreateRevision(ctx, wsA, wiki.CreateRevisionInput{
		PageUID: "uid-1", PageName: "secret", SpaceRef: "sec",
		Title: "Alpha Secret", BodyMarkdown: "Top secret alpha doc.", Editor: "alice",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := wiki.RecordView(ctx, wsA, "uid-1", "secret", "alice", "console"); err != nil {
		t.Fatal(err)
	}

	// Connect raw sql.DB as the same non-superuser role to inspect catalog and RLS enforcement.
	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()

	var isSuper, bypassRLS bool
	if err := raw.QueryRowContext(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&isSuper, &bypassRLS); err != nil {
		t.Fatal(err)
	}
	if isSuper || bypassRLS {
		t.Fatalf("expected non-superuser role without bypassrls, got super=%v bypass=%v", isSuper, bypassRLS)
	}

	for _, table := range []string{"wiki_revisions", "wiki_page_views"} {
		var rlsEnabled, rlsForced bool
		if err := raw.QueryRowContext(ctx, `SELECT relrowsecurity, relforcerowsecurity FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = current_schema() AND c.relname = $1`, table).Scan(&rlsEnabled, &rlsForced); err != nil {
			t.Fatalf("checking pg_class for %s: %v", table, err)
		}
		if !rlsEnabled || !rlsForced {
			t.Fatalf("table %s: relrowsecurity=%v relforcerowsecurity=%v, want both true", table, rlsEnabled, rlsForced)
		}
		var withCheck sql.NullString
		if err := raw.QueryRowContext(ctx, `SELECT with_check FROM pg_policies WHERE schemaname = current_schema() AND tablename = $1 LIMIT 1`, table).Scan(&withCheck); err != nil {
			t.Fatalf("checking pg_policies for %s: %v", table, err)
		}
		if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
			t.Fatalf("table %s missing WITH CHECK policy clause", table)
		}

		// Unscoped SELECT without railgrid.workspace setting returns 0 rows.
		var count int
		if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&count); err != nil {
			t.Fatalf("unscoped select on %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("unscoped SELECT on %s returned %d rows, want 0", table, count)
		}
	}

	// Cross-workspace INSERT rejected by WITH CHECK policy when setting railgrid.workspace = 'wsbeta'.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'wsbeta', true)`); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO wiki_revisions (workspace, id, page_uid, page_name, version, title) VALUES ('wsalpha', 'cross-id', 'uid-x', 'x', 1, 'bad')`); err == nil {
		_ = tx.Rollback()
		t.Fatal("expected cross-workspace INSERT to be rejected by RLS WITH CHECK policy")
	}
	_ = tx.Rollback()

	// Scoped read via wsB sees 0 rows of wsA; wsA sees 1 row.
	if revs, err := wiki.ListRevisions(ctx, wsB, "uid-1", 10); err != nil || len(revs) != 0 {
		t.Fatalf("wsB saw wsA revisions: %+v (err=%v)", revs, err)
	}
	if revs, err := wiki.ListRevisions(ctx, wsA, "uid-1", 10); err != nil || len(revs) != 1 {
		t.Fatalf("wsA expected 1 revision, got %+v (err=%v)", revs, err)
	}
}
