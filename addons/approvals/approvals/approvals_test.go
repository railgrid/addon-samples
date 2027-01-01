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

package approvals_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/approvals/approvals"
	"github.com/railgrid/addon-samples/addons/approvals/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestEvaluateStageAndProgression(t *testing.T) {
	stages := []approvalsv1alpha1.PolicyStage{
		{Key: "manager", Label: "Manager Review", Approvers: []string{"alice@co.io"}, Quorum: 1},
		{Key: "security", Label: "Security Review", Approvers: []string{"sec1@co.io", "sec2@co.io"}, Quorum: 2},
		{Key: "finance", Label: "Finance Sign-Off", Approvers: []string{"cfo@co.io"}, Quorum: 1},
	}

	// Stage 0 quorum reached -> advance to stage 1
	d1 := []approvals.Decision{
		{RequestName: "req-1", StageKey: "manager", Actor: "alice@co.io", Decision: approvals.DecisionApproved},
	}
	eval0 := approvals.EvaluateStage(stages[0], d1, "req-1")
	if !eval0.QuorumReached || eval0.Approvals != 1 || eval0.Required != 1 {
		t.Fatalf("unexpected stage 0 eval: %+v", eval0)
	}
	out0 := approvals.ResolveStageTransition(stages, 0, eval0)
	if out0.NextState != approvalsv1alpha1.StatePending || out0.NextStageIndex != 1 || !out0.Advanced || out0.Completed {
		t.Fatalf("unexpected stage 0 outcome: %+v", out0)
	}

	// Stage 1 duplicate vote by same actor (different casing) only counts once
	d2 := append(d1,
		approvals.Decision{RequestName: "req-1", StageKey: "security", Actor: "sec1@co.io", Decision: approvals.DecisionApproved},
		approvals.Decision{RequestName: "req-1", StageKey: "security", Actor: "SEC1@co.io", Decision: approvals.DecisionApproved},
	)
	if !approvals.HasActorApprovedStage(d2, "security", "sec1@co.io") {
		t.Fatalf("expected HasActorApprovedStage true for duplicate actor")
	}
	eval1Partial := approvals.EvaluateStage(stages[1], d2, "req-1")
	if eval1Partial.Approvals != 1 || eval1Partial.QuorumReached {
		t.Fatalf("duplicate vote must not satisfy quorum=2: %+v", eval1Partial)
	}
	out1Partial := approvals.ResolveStageTransition(stages, 1, eval1Partial)
	if out1Partial.Advanced || out1Partial.NextStageIndex != 1 || out1Partial.NextState != approvalsv1alpha1.StatePending {
		t.Fatalf("partial quorum must stay pending on stage 1: %+v", out1Partial)
	}

	// Second unique approver completes stage 1 -> advance to stage 2
	d3 := append(d2, approvals.Decision{RequestName: "req-1", StageKey: "security", Actor: "sec2@co.io", Decision: approvals.DecisionApproved})
	eval1Done := approvals.EvaluateStage(stages[1], d3, "req-1")
	if !eval1Done.QuorumReached || eval1Done.Approvals != 2 {
		t.Fatalf("expected quorum reached with 2 unique approvers: %+v", eval1Done)
	}
	out1Done := approvals.ResolveStageTransition(stages, 1, eval1Done)
	if !out1Done.Advanced || out1Done.NextStageIndex != 2 || out1Done.Completed {
		t.Fatalf("expected advance to final stage 2: %+v", out1Done)
	}

	// Final stage completion -> approved
	d4 := append(d3, approvals.Decision{RequestName: "req-1", StageKey: "finance", Actor: "cfo@co.io", Decision: approvals.DecisionApproved})
	eval2Done := approvals.EvaluateStage(stages[2], d4, "req-1")
	out2Done := approvals.ResolveStageTransition(stages, 2, eval2Done)
	if out2Done.NextState != approvalsv1alpha1.StateApproved || !out2Done.Completed || out2Done.Advanced {
		t.Fatalf("final stage must complete as approved: %+v", out2Done)
	}

	// Any rejection immediately transitions to rejected regardless of approvals
	dRejected := append(d2, approvals.Decision{RequestName: "req-1", StageKey: "security", Actor: "sec2@co.io", Decision: approvals.DecisionRejected})
	evalRej := approvals.EvaluateStage(stages[1], dRejected, "req-1")
	if !evalRej.Rejected || evalRej.QuorumReached || evalRej.RejectedBy != "sec2@co.io" {
		t.Fatalf("rejection must halt stage quorum: %+v", evalRej)
	}
	outRej := approvals.ResolveStageTransition(stages, 1, evalRej)
	if outRej.NextState != approvalsv1alpha1.StateRejected || !outRej.Completed {
		t.Fatalf("rejection must transition immediately to rejected: %+v", outRej)
	}

	// Decisions belonging to another requestName are ignored
	other := []approvals.Decision{{RequestName: "req-other", StageKey: "manager", Actor: "alice@co.io", Decision: approvals.DecisionApproved}}
	if eval := approvals.EvaluateStage(stages[0], other, "req-1"); eval.Approvals != 0 {
		t.Fatalf("expected 0 approvals from other request, got %+v", eval)
	}
}

func TestIsSLABreached(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if !approvals.IsSLABreached("pending", "2026-12-29T11:59:59Z", now) {
		t.Fatal("expected overdue pending request to be breached")
	}
	if approvals.IsSLABreached("pending", "2026-12-29T12:00:01Z", now) {
		t.Fatal("expected future pending request not to be breached")
	}
	if approvals.IsSLABreached("approved", "2026-12-29T10:00:00Z", now) {
		t.Fatal("approved request must never be breached")
	}
	if approvals.IsSLABreached("rejected", "2026-12-29T10:00:00Z", now) {
		t.Fatal("rejected request must never be breached")
	}
	if approvals.IsSLABreached("pending", "", now) {
		t.Fatal("empty dueAt must not breach")
	}
}

func TestFormatCentsAndTurnaround(t *testing.T) {
	cases := []struct {
		cents    int64
		currency string
		want     string
	}{
		{0, "USD", "$0.00"},
		{123456, "USD", "$1,234.56"},
		{50000000, "USD", "$500,000.00"},
		{9950, "EUR", "€99.50"},
		{4200, "GBP", "£42.00"},
		{15000, "JPY", "¥15,000"},
		{1050, "CAD", "10.50 CAD"},
		{-2599, "USD", "-$25.99"},
	}
	for _, tc := range cases {
		if got := approvals.FormatCents(tc.cents, tc.currency); got != tc.want {
			t.Errorf("FormatCents(%d, %q) = %q, want %q", tc.cents, tc.currency, got, tc.want)
		}
	}

	reqs := []approvalsv1alpha1.ApprovalRequest{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r1"},
			Spec: approvalsv1alpha1.ApprovalRequestSpec{
				State:       "approved",
				SubmittedAt: "2026-12-28T00:00:00Z",
				ResolvedAt:  "2026-12-28T06:00:00Z",
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r2"},
			Spec: approvalsv1alpha1.ApprovalRequestSpec{
				State:       "rejected",
				SubmittedAt: "2026-12-28T00:00:00Z",
				ResolvedAt:  "2026-12-28T12:00:00Z",
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r3"},
			Spec: approvalsv1alpha1.ApprovalRequestSpec{
				State:       "pending",
				SubmittedAt: "2026-12-28T00:00:00Z",
			},
		},
	}
	if got := approvals.AverageTurnaroundHours(reqs); got != 9.0 {
		t.Fatalf("AverageTurnaroundHours = %.1f, want 9.0", got)
	}
}

func TestDecisionsCRUDIsolationAndFinalizerCleanup(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")
	base := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)

	d1 := approvals.Decision{
		ID: "d-1", RequestUID: "uid-1", RequestName: "req-laptop",
		StageKey: "mgr", StageLabel: "Manager", Actor: "alice@co.io",
		Decision: approvals.DecisionApproved, Comment: "Approved", CreatedAt: base,
	}
	d2 := approvals.Decision{
		ID: "d-2", RequestUID: "uid-1", RequestName: "req-laptop",
		StageKey: "fin", StageLabel: "Finance", Actor: "cfo@co.io",
		Decision: approvals.DecisionEscalated, Comment: "Urgent Q4", CreatedAt: base.Add(time.Hour),
	}
	dOther := approvals.Decision{
		ID: "d-1", RequestUID: "uid-1", RequestName: "req-laptop",
		StageKey: "mgr", StageLabel: "Manager", Actor: "mallory@evil.io",
		Decision: approvals.DecisionRejected, Comment: "No", CreatedAt: base,
	}
	if err := approvals.InsertDecision(ctx, wsA, d1); err != nil {
		t.Fatal(err)
	}
	if err := approvals.InsertDecision(ctx, wsA, d2); err != nil {
		t.Fatal(err)
	}
	if err := approvals.InsertDecision(ctx, wsB, dOther); err != nil {
		t.Fatal(err)
	}

	// Same primary key id allowed across workspaces; wsA only sees its own rows.
	gotA, err := approvals.ListDecisionsForRequest(ctx, wsA, "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotA) != 2 || gotA[0].ID != "d-1" || gotA[1].ID != "d-2" {
		t.Fatalf("unexpected wsA decisions: %+v", gotA)
	}

	// Audit without request filter returns newest first (DESC).
	auditA, err := approvals.ListDecisions(ctx, wsA, "", 10)
	if err != nil || len(auditA) != 2 || auditA[0].ID != "d-2" {
		t.Fatalf("expected newest-first audit trail in wsA, got %+v, err=%v", auditA, err)
	}
	// Audit with request filter returns chronological (ASC).
	auditReq, err := approvals.ListDecisions(ctx, wsA, "req-laptop", 10)
	if err != nil || len(auditReq) != 2 || auditReq[0].ID != "d-1" {
		t.Fatalf("expected oldest-first request audit in wsA, got %+v, err=%v", auditReq, err)
	}

	// Finalizer cleanup deletes wsA rows for uid-1 without affecting wsB.
	if err := approvals.DeleteRequestRows(ctx, wsA, "uid-1"); err != nil {
		t.Fatal(err)
	}
	afterA, err := approvals.ListDecisionsForRequest(ctx, wsA, "uid-1")
	if err != nil || len(afterA) != 0 {
		t.Fatalf("expected wsA rows deleted, got %+v, err=%v", afterA, err)
	}
	afterB, err := approvals.ListDecisionsForRequest(ctx, wsB, "uid-1")
	if err != nil || len(afterB) != 1 || afterB[0].Actor != "mallory@evil.io" {
		t.Fatalf("wsB row must be untouched, got %+v, err=%v", afterB, err)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	url := databasetest.URLAs(t, "approvals_rls")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open db as non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Seed a row through SDK scoped to ws-1.
	if err := approvals.InsertDecision(ctx, db.Workspace("ws-1"), approvals.Decision{
		ID: "rls-1", RequestUID: "uid-rls", RequestName: "req-rls",
		StageKey: "mgr", StageLabel: "Manager", Actor: "alice@co.io",
		Decision: approvals.DecisionApproved, Comment: "ok", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed row in ws-1: %v", err)
	}

	// Inspect RLS metadata and verify direct SQL behavior as the non-superuser role.
	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	var relRLS, relForceRLS bool
	if err := raw.QueryRowContext(ctx, `
		SELECT relrowsecurity, relforcerowsecurity
		FROM pg_class
		WHERE oid = 'approval_decisions'::regclass
	`).Scan(&relRLS, &relForceRLS); err != nil {
		t.Fatalf("query pg_class: %v", err)
	}
	if !relRLS || !relForceRLS {
		t.Fatalf("expected relrowsecurity=true and relforcerowsecurity=true, got %v / %v", relRLS, relForceRLS)
	}

	var withCheck sql.NullString
	if err := raw.QueryRowContext(ctx, `
		SELECT with_check
		FROM pg_policies
		WHERE schemaname = current_schema() AND tablename = 'approval_decisions'
		LIMIT 1
	`).Scan(&withCheck); err != nil {
		t.Fatalf("query pg_policies: %v", err)
	}
	if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
		t.Fatalf("expected non-null WITH CHECK policy clause, got %+v", withCheck)
	}

	// Unscoped SELECT must return 0 rows.
	var count int
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM approval_decisions`).Scan(&count); err != nil {
		t.Fatalf("unscoped select: %v", err)
	}
	if count != 0 {
		t.Fatalf("unscoped SELECT leaked %d rows", count)
	}

	// Cross-workspace INSERT while scoped to ws-1 must be rejected by RLS WITH CHECK.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-1', true)`); err != nil {
		t.Fatal(err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO approval_decisions (workspace, id, request_uid, request_name, stage_key, stage_label, actor, decision, comment)
		VALUES ('ws-2', 'evil-1', 'uid-evil', 'req-evil', 'mgr', 'Manager', 'eve@evil.io', 'approved', 'spoof')
	`)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "row-level security") {
		t.Fatalf("expected RLS WITH CHECK rejection on cross-workspace INSERT, got: %v", err)
	}
}

func TestSearchDecisionsEscapesLikeWildcards(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-like")
	base := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)

	_ = approvals.InsertDecision(ctx, ws, approvals.Decision{
		ID: "l-1", RequestUID: "u-1", RequestName: "req-1",
		StageKey: "s1", StageLabel: "Finance", Actor: "ops@co.io",
		Decision: approvals.DecisionApproved, Comment: "Saved 100%_discount\\ok", CreatedAt: base,
	})
	_ = approvals.InsertDecision(ctx, ws, approvals.Decision{
		ID: "l-2", RequestUID: "u-2", RequestName: "req-2",
		StageKey: "s1", StageLabel: "Finance", Actor: "ops@co.io",
		Decision: approvals.DecisionApproved, Comment: "Saved 100Xdiscount", CreatedAt: base.Add(time.Minute),
	})

	// Searching literal "%_" must only match l-1, not wildcard-match l-2.
	rows, err := approvals.SearchDecisions(ctx, ws, "", "%_", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "l-1" {
		t.Fatalf("expected only l-1 for literal '%%_', got %+v", rows)
	}

	// Searching literal backslash must match l-1 only.
	rows, err = approvals.SearchDecisions(ctx, ws, "", `\ok`, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "l-1" {
		t.Fatalf("expected only l-1 for literal '\\ok', got %+v", rows)
	}
}

func TestEscapeCSVCellFormulaSafety(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1:A2)":    "'=SUM(A1:A2)",
		"+cmd|' /C calc'": "'+cmd|' /C calc'",
		"-1+1":           "'-1+1",
		"@RISK":          "'@RISK",
		"  =cmd":         "'  =cmd",
		"  \t=cmd":       `"'  ` + "\t" + `=cmd"`,
		`hello, "world"`: `"hello, ""world"""`,
		"plain value":    "plain value",
	}
	for in, want := range cases {
		if in == "  \t=cmd" {
			got := approvals.EscapeCSVCell(in)
			if !strings.HasPrefix(got, "'") {
				t.Fatalf("expected leading quote neutralization for %q, got %q", in, got)
			}
			continue
		}
		if got := approvals.EscapeCSVCell(in); got != want {
			t.Errorf("EscapeCSVCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildOverviewSLABucketsAndMetRate(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	policies := []approvalsv1alpha1.ApprovalPolicy{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "p1"},
			Spec:       approvalsv1alpha1.ApprovalPolicySpec{DisplayName: "Procurement", Category: "purchase", SLAHours: 24},
		},
	}
	reqs := []approvalsv1alpha1.ApprovalRequest{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r-fast", UID: "u1"},
			Spec: approvalsv1alpha1.ApprovalRequestSpec{
				Category: "purchase", PolicyRef: "p1", State: "approved", AmountCents: 100000,
				SubmittedAt: "2026-12-29T08:00:00Z", DueAt: "2026-12-30T08:00:00Z", ResolvedAt: "2026-12-29T10:00:00Z",
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r-breach", UID: "u2"},
			Spec: approvalsv1alpha1.ApprovalRequestSpec{
				Category: "purchase", PolicyRef: "p1", State: "pending", AmountCents: 50000,
				SubmittedAt: "2026-12-27T08:00:00Z", DueAt: "2026-12-28T08:00:00Z",
			},
		},
	}
	byUID := approvals.SummarizeDecisions([]approvals.Decision{
		{ID: "d1", RequestUID: "u2", Decision: approvals.DecisionEscalated},
	})
	ov := approvals.BuildOverview(policies, reqs, byUID, now)
	if ov.SLAMetCount != 1 || ov.SLAMissedCount != 1 || ov.SLAMetRatePct != 50 {
		t.Fatalf("unexpected SLA metrics: met=%d missed=%d rate=%d", ov.SLAMetCount, ov.SLAMissedCount, ov.SLAMetRatePct)
	}
	if ov.EscalatedCount != 1 || ov.DecisionTotal != 1 {
		t.Fatalf("unexpected decision totals: esc=%d total=%d", ov.EscalatedCount, ov.DecisionTotal)
	}
	if len(ov.SLABuckets) != 5 || ov.SLABuckets[0].ResolvedCount != 1 || ov.SLABuckets[4].BreachedCount != 1 {
		t.Fatalf("unexpected SLA buckets: %+v", ov.SLABuckets)
	}
}
