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

package triage_test

import (
	"strings"
	"testing"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/error-triage/migrations"
	"github.com/railgrid/addon-samples/addons/error-triage/triage"
)

func TestStateMachine(t *testing.T) {
	now := time.Date(2026, 12, 28, 23, 55, 0, 0, time.UTC)

	// Start Unresolved.
	var status errorsv1alpha1.ErrorIssueStatus
	if got := triage.EffectivePhase(status); got != errorsv1alpha1.PhaseUnresolved {
		t.Fatalf("expected default Unresolved, got %q", got)
	}

	// Assign validates assignee.
	if _, _, err := triage.ApplyAssign(status, triage.AssignInput{Assignee: "   "}); err == nil {
		t.Fatal("expected error for empty assignee")
	}
	status, detail, err := triage.ApplyAssign(status, triage.AssignInput{Assignee: "alice", Note: "Looking into deadlock"})
	if err != nil {
		t.Fatalf("ApplyAssign failed: %v", err)
	}
	if status.Phase != errorsv1alpha1.PhaseTriaged || status.Assignee != "alice" || status.TriageNote != "Looking into deadlock" {
		t.Fatalf("unexpected status after assign: %+v", status)
	}
	if !strings.Contains(detail, "alice") {
		t.Fatalf("unexpected assign detail: %q", detail)
	}

	// Ignore requires a note.
	if _, _, err := triage.ApplyIgnore(status, triage.IgnoreInput{Note: ""}); err == nil {
		t.Fatal("expected error when ignoring without note")
	}
	status, detail, err = triage.ApplyIgnore(status, triage.IgnoreInput{Note: "Known transient staging alert"})
	if err != nil {
		t.Fatalf("ApplyIgnore failed: %v", err)
	}
	if status.Phase != errorsv1alpha1.PhaseIgnored || status.TriageNote != "Known transient staging alert" || status.ResolvedAt != nil {
		t.Fatalf("unexpected status after ignore: %+v", status)
	}
	if !strings.Contains(detail, "Known transient staging alert") {
		t.Fatalf("unexpected ignore detail: %q", detail)
	}

	// Reopen resets to Unresolved.
	status, detail, err = triage.ApplyReopen(status, triage.ReopenInput{Note: "Reproduced in prod"})
	if err != nil {
		t.Fatalf("ApplyReopen failed: %v", err)
	}
	if status.Phase != errorsv1alpha1.PhaseUnresolved || status.ResolvedBy != "" || status.ResolvedAt != nil {
		t.Fatalf("unexpected status after reopen: %+v", status)
	}
	if !strings.Contains(detail, "Reproduced in prod") {
		t.Fatalf("unexpected reopen detail: %q", detail)
	}

	// Resolve sets ResolvedBy, ResolvedAt, LinkedPR.
	status, detail, err = triage.ApplyResolve(status, "bob", now, triage.ResolveInput{
		Note:     "Added retry on 40P01",
		LinkedPR: "https://github.com/acme/billing/pull/412",
	})
	if err != nil {
		t.Fatalf("ApplyResolve failed: %v", err)
	}
	if status.Phase != errorsv1alpha1.PhaseResolved || status.ResolvedBy != "bob" || status.ResolvedAt == nil || !status.ResolvedAt.Time.Equal(now) {
		t.Fatalf("unexpected status after resolve: %+v", status)
	}
	if status.LinkedPR != "https://github.com/acme/billing/pull/412" {
		t.Fatalf("expected linkedPR, got %q", status.LinkedPR)
	}
	if !strings.Contains(detail, "pull/412") {
		t.Fatalf("unexpected resolve detail: %q", detail)
	}

	// Reopen after resolve clears ResolvedBy and ResolvedAt.
	status, _, err = triage.ApplyReopen(status, triage.ReopenInput{})
	if err != nil {
		t.Fatalf("ApplyReopen after resolve failed: %v", err)
	}
	if status.Phase != errorsv1alpha1.PhaseUnresolved || status.ResolvedBy != "" || status.ResolvedAt != nil {
		t.Fatalf("expected resolution fields cleared, got %+v", status)
	}
}

// Triage log tests run when RAILGRID_TEST_POSTGRES_URL is set and skip cleanly otherwise.
func TestTriageLogDatabase(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	team1, team2 := db.Workspace("team1"), db.Workspace("team2")
	t0 := time.Date(2026, 12, 28, 20, 0, 0, 0, time.UTC)

	if _, err := triage.Record(ctx, team1, "uid-1", triage.ActionAssign, "alice", "Assigned to alice", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := triage.Record(ctx, team1, "uid-1", triage.ActionResolve, "bob", "Fixed in PR #42", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := triage.Record(ctx, team2, "uid-1", triage.ActionIgnore, "carol", "Other workspace same uid", t0); err != nil {
		t.Fatal(err)
	}

	rows, err := triage.List(ctx, team1, "uid-1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Action != triage.ActionResolve || rows[1].Action != triage.ActionAssign {
		t.Fatalf("unexpected team1 triage log: %+v", rows)
	}

	if err := triage.Delete(ctx, team1, "uid-1"); err != nil {
		t.Fatal(err)
	}
	rows, err = triage.List(ctx, team1, "uid-1", 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("expected empty log after delete, got %+v (err=%v)", rows, err)
	}
	otherRows, err := triage.List(ctx, team2, "uid-1", 10)
	if err != nil || len(otherRows) != 1 {
		t.Fatalf("expected team2 log untouched, got %+v (err=%v)", otherRows, err)
	}
}
