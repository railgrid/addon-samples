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

package feedback_test

import (
	"database/sql"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/railgrid/addon-samples/addons/feedback-board/feedback"
	"github.com/railgrid/addon-samples/addons/feedback-board/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestFeedbackStorageCRUDAndIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA, teamB := db.Workspace("ws-alpha"), db.Workspace("ws-beta")

	const sharedUID = "uid-shared-123"
	baseTime := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// Deduplicated vote upsert: same voter updates ARR instead of duplicating.
	if err := feedback.UpsertVote(ctx, teamA, feedback.Vote{
		RequestUID:  sharedUID,
		RequestName: "saml-sso",
		VoterID:     "alice@acme.test",
		VoterEmail:  "alice@acme.test",
		AccountName: "Acme Corp",
		ARRCents:    5000000,
		CreatedAt:   baseTime,
	}); err != nil {
		t.Fatal(err)
	}
	if err := feedback.UpsertVote(ctx, teamA, feedback.Vote{
		RequestUID:  sharedUID,
		RequestName: "saml-sso",
		VoterID:     "alice@acme.test",
		VoterEmail:  "alice@acme.test",
		AccountName: "Acme Enterprise",
		ARRCents:    12000000,
		CreatedAt:   baseTime.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := feedback.UpsertVote(ctx, teamA, feedback.Vote{
		RequestUID:  sharedUID,
		RequestName: "saml-sso",
		VoterID:     "bob@globex.test",
		VoterEmail:  "bob@globex.test",
		AccountName: "Globex",
		ARRCents:    3000000,
		CreatedAt:   baseTime.Add(2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	// Identical UID in workspace B must remain isolated.
	if err := feedback.UpsertVote(ctx, teamB, feedback.Vote{
		RequestUID:  sharedUID,
		RequestName: "saml-sso",
		VoterID:     "eve@beta.test",
		AccountName: "Beta Co",
		ARRCents:    99000000,
		CreatedAt:   baseTime,
	}); err != nil {
		t.Fatal(err)
	}

	votesA, err := feedback.ListVotes(ctx, teamA, sharedUID, "")
	if err != nil || len(votesA) != 2 {
		t.Fatalf("expected 2 deduplicated votes in ws-alpha, got %d (%v)", len(votesA), err)
	}
	if votesA[0].AccountName != "Acme Enterprise" || votesA[0].ARRCents != 12000000 {
		t.Fatalf("expected highest-ARR updated vote first, got %+v", votesA[0])
	}

	// Negative ARR must be rejected by both validation and DB check constraint.
	if _, err := teamA.Exec(ctx, `INSERT INTO feedback_votes (workspace, request_uid, request_name, voter_id, arr_cents) VALUES ($1, $2, $3, $4, -5)`,
		sharedUID, "saml-sso", "bad"); err == nil {
		t.Fatal("expected Postgres CHECK constraint to reject negative arr_cents")
	}

	// Comment CRUD & ordering.
	c1, err := feedback.AddComment(ctx, teamA, feedback.Comment{
		RequestUID:  sharedUID,
		RequestName: "saml-sso",
		Author:      "Alice",
		IsOfficial:  false,
		Body:        "Critical for our Q1 security audit.",
		CreatedAt:   baseTime,
	})
	if err != nil || c1.ID == "" {
		t.Fatalf("AddComment c1 failed: %v", err)
	}
	if _, err := feedback.AddComment(ctx, teamA, feedback.Comment{
		RequestUID:  sharedUID,
		RequestName: "saml-sso",
		Author:      "Product Team",
		IsOfficial:  true,
		Body:        "Scheduled for Q1 2027.",
		CreatedAt:   baseTime.Add(5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	commentsA, err := feedback.ListComments(ctx, teamA, sharedUID, "")
	if err != nil || len(commentsA) != 2 || !commentsA[1].IsOfficial {
		t.Fatalf("unexpected comments in ws-alpha: %+v (%v)", commentsA, err)
	}

	// Stats check.
	stA, err := feedback.StatsForRequest(ctx, teamA, sharedUID)
	if err != nil || stA.VoteCount != 2 || stA.CommentCount != 2 || stA.ImpactARRCents != 15000000 {
		t.Fatalf("unexpected stats for ws-alpha: %+v (%v)", stA, err)
	}
	allA, err := feedback.StatsByRequest(ctx, teamA)
	if err != nil || allA[sharedUID].ImpactARRCents != 15000000 {
		t.Fatalf("unexpected StatsByRequest for ws-alpha: %+v (%v)", allA, err)
	}

	// Unvote removes only caller vote.
	removed, err := feedback.DeleteVote(ctx, teamA, sharedUID, "bob@globex.test")
	if err != nil || !removed {
		t.Fatalf("expected DeleteVote to remove bob's vote, removed=%v err=%v", removed, err)
	}
	removedAgain, err := feedback.DeleteVote(ctx, teamA, sharedUID, "bob@globex.test")
	if err != nil || removedAgain {
		t.Fatalf("expected second DeleteVote to return false, removed=%v err=%v", removedAgain, err)
	}

	// Finalizer cleanup deletes ws-alpha's data without affecting ws-beta.
	if err := feedback.DeleteRequestData(ctx, teamA, sharedUID); err != nil {
		t.Fatal(err)
	}
	stAAfter, err := feedback.StatsForRequest(ctx, teamA, sharedUID)
	if err != nil || stAAfter.VoteCount != 0 || stAAfter.CommentCount != 0 || stAAfter.ImpactARRCents != 0 {
		t.Fatalf("expected ws-alpha data deleted, got %+v (%v)", stAAfter, err)
	}
	votesB, err := feedback.ListVotes(ctx, teamB, sharedUID, "")
	if err != nil || len(votesB) != 1 || votesB[0].ARRCents != 99000000 {
		t.Fatalf("ws-beta must be untouched by ws-alpha finalizer cleanup: %+v (%v)", votesB, err)
	}
}

func TestNonSuperuserRLSIsolation(t *testing.T) {
	url := databasetest.URLAs(t, "addon_fb")
	db, err := database.Open(t.Context(), database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := t.Context()

	// Verify Postgres catalog flags: relrowsecurity=true, relforcerowsecurity=true, WITH CHECK policies.
	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()

	for _, table := range []string{"feedback_votes", "feedback_comments"} {
		var rls, forced bool
		if err := raw.QueryRowContext(ctx, `SELECT relrowsecurity, relforcerowsecurity
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relname = $1`, table).Scan(&rls, &forced); err != nil {
			t.Fatalf("checking RLS on %s: %v", table, err)
		}
		if !rls || !forced {
			t.Fatalf("table %s expected relrowsecurity=true & relforcerowsecurity=true, got rls=%v forced=%v", table, rls, forced)
		}
		var withCheckCount int
		if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM pg_policies
			WHERE schemaname = current_schema() AND tablename = $1 AND with_check IS NOT NULL`, table).Scan(&withCheckCount); err != nil {
			t.Fatalf("checking WITH CHECK policy on %s: %v", table, err)
		}
		if withCheckCount == 0 {
			t.Fatalf("table %s missing WITH CHECK RLS policy", table)
		}
	}

	teamA, teamB := db.Workspace("rls-a"), db.Workspace("rls-b")
	if err := feedback.UpsertVote(ctx, teamA, feedback.Vote{
		RequestUID: "uid-1", RequestName: "req-1", VoterID: "u-a", AccountName: "Alpha", ARRCents: 1000000,
	}); err != nil {
		t.Fatal(err)
	}
	if err := feedback.UpsertVote(ctx, teamB, feedback.Vote{
		RequestUID: "uid-1", RequestName: "req-1", VoterID: "u-b", AccountName: "Beta", ARRCents: 2000000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := feedback.AddComment(ctx, teamA, feedback.Comment{
		RequestUID: "uid-1", RequestName: "req-1", Author: "Alpha User", Body: "secret-alpha",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := feedback.AddComment(ctx, teamB, feedback.Comment{
		RequestUID: "uid-1", RequestName: "req-1", Author: "Beta User", Body: "secret-beta",
	}); err != nil {
		t.Fatal(err)
	}

	// Unscoped SELECT ($1 present but not used in predicate) must still be scoped by RLS.
	rows, err := teamA.Query(ctx, `SELECT account_name FROM feedback_votes WHERE $1::text IS NOT NULL`, )
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, name)
	}
	_ = rows.Close()
	if len(seen) != 1 || seen[0] != "Alpha" {
		t.Fatalf("RLS leaked rows on unscoped SELECT: %v", seen)
	}

	// Spoofed cross-workspace INSERT must fail WITH CHECK.
	if _, err := teamA.Exec(ctx, `INSERT INTO feedback_votes (workspace, request_uid, request_name, voter_id, arr_cents)
		SELECT 'rls-b', 'uid-spoof', 'req-spoof', $1::text, 100`); err == nil {
		t.Fatal("RLS WITH CHECK failed to block cross-workspace INSERT into feedback_votes")
	}
	if _, err := teamA.Exec(ctx, `INSERT INTO feedback_comments (workspace, request_uid, request_name, id, author, body)
		SELECT 'rls-b', 'uid-spoof', 'req-spoof', $1::text, 'evil', 'spoof'`); err == nil {
		t.Fatal("RLS WITH CHECK failed to block cross-workspace INSERT into feedback_comments")
	}

	// Unscoped UPDATE / DELETE must not touch teamB.
	if _, err := teamA.Exec(ctx, `UPDATE feedback_comments SET body = 'hacked' WHERE $1::text IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	commentsB, err := feedback.ListComments(ctx, teamB, "uid-1", "")
	if err != nil || len(commentsB) != 1 || commentsB[0].Body != "secret-beta" {
		t.Fatalf("teamB comment altered across workspaces: %+v (%v)", commentsB, err)
	}

	// Outside any workspace context, raw query sees 0 rows.
	var vCount, cCount int
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM feedback_votes`).Scan(&vCount); err != nil || vCount != 0 {
		t.Fatalf("raw query without workspace saw %d votes (%v)", vCount, err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM feedback_comments`).Scan(&cCount); err != nil || cCount != 0 {
		t.Fatalf("raw query without workspace saw %d comments (%v)", cCount, err)
	}
}
