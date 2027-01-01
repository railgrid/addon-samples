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

package runbooks_test

import (
	"context"
	"encoding/csv"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/runbooks/migrations"
	"github.com/railgrid/addon-samples/addons/runbooks/runbooks"
)

func sampleSteps() []runbooksv1alpha1.RunbookStep {
	return []runbooksv1alpha1.RunbookStep{
		{
			ID:               "confirm-alert",
			Title:            "Confirm primary alert",
			OwnerRole:        "IC",
			ExpectedMinutes:  2,
			Command:          "kubectl get pods -n payments",
			RequiresApproval: false,
			RollbackNote:     "No state change",
		},
		{
			ID:               "approve-failover",
			Title:            "Approve region failover",
			OwnerRole:        "SRE Lead",
			ExpectedMinutes:  5,
			RequiresApproval: true,
			RollbackNote:     "Abort traffic shift before DNS update",
		},
		{
			ID:               "shift-traffic",
			Title:            "Shift ingress traffic to us-west",
			OwnerRole:        "SRE",
			ExpectedMinutes:  10,
			Command:          "trafficctl shift --to us-west --pct 100",
			RequiresApproval: false,
			RollbackNote:     "trafficctl shift --to us-east --pct 100",
		},
		{
			ID:               "verify-slo",
			Title:            "Verify error rate and latency SLO",
			OwnerRole:        "IC",
			ExpectedMinutes:  8,
			RequiresApproval: false,
		},
	}
}

func TestExactIntegerMath(t *testing.T) {
	if got := runbooks.SuccessRateBps(0, 0); got != 0 {
		t.Fatalf("SuccessRateBps(0,0) = %d, want 0", got)
	}
	if got := runbooks.SuccessRateBps(3, 4); got != 7500 {
		t.Fatalf("SuccessRateBps(3,4) = %d, want 7500", got)
	}
	if got := runbooks.SuccessRateBps(2, 3); got != 6666 {
		t.Fatalf("SuccessRateBps(2,3) = %d, want 6666", got)
	}
	if got := runbooks.SuccessRateBps(5, 3); got != 10000 {
		t.Fatalf("SuccessRateBps(5,3) = %d, want 10000", got)
	}
	if got := runbooks.ProgressBps(3, 4); got != 7500 {
		t.Fatalf("ProgressBps(3,4) = %d, want 7500", got)
	}
	if got := runbooks.ProgressBps(1, 3); got != 3333 {
		t.Fatalf("ProgressBps(1,3) = %d, want 3333", got)
	}
	if got := runbooks.AvgDurationSeconds(1800, 3); got != 600 {
		t.Fatalf("AvgDurationSeconds(1800,3) = %d, want 600", got)
	}
	if got := runbooks.AvgDurationMinutes(1800, 3); got != 10 {
		t.Fatalf("AvgDurationMinutes(1800,3) = %d, want 10", got)
	}
	if got := runbooks.DurationMinutes(91); got != 2 {
		t.Fatalf("DurationMinutes(91) = %d, want 2", got)
	}
	if got := runbooks.SLAVarianceSeconds(750, 10); got != 150 {
		t.Fatalf("SLAVarianceSeconds(750,10) = %d, want 150", got)
	}
	if got := runbooks.SLAVarianceSeconds(450, 10); got != -150 {
		t.Fatalf("SLAVarianceSeconds(450,10) = %d, want -150", got)
	}
	if got := runbooks.SLAVarianceBps(750, 10); got != 2500 {
		t.Fatalf("SLAVarianceBps(750,10) = %d, want 2500", got)
	}
	if got := runbooks.FormatBpsPercent(9250); got != "92.5%" {
		t.Fatalf("FormatBpsPercent(9250) = %q, want 92.5%%", got)
	}
	if got := runbooks.FormatBpsPercent(10000); got != "100%" {
		t.Fatalf("FormatBpsPercent(10000) = %q, want 100%%", got)
	}
	if got := runbooks.FormatBpsPercent(-1250); got != "-12.5%" {
		t.Fatalf("FormatBpsPercent(-1250) = %q, want -12.5%%", got)
	}
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(125 * time.Second)
	if got := runbooks.StepDurationSeconds(&t0, &t1); got != 125 {
		t.Fatalf("StepDurationSeconds = %d, want 125", got)
	}
	if got := runbooks.StepDurationSeconds(&t1, &t0); got != 0 {
		t.Fatalf("StepDurationSeconds reversed = %d, want 0", got)
	}
}

func TestStepTransitionGuards(t *testing.T) {
	all := []runbooks.StepRun{
		{StepOrder: 1, StepID: "s1", Title: "Check", Status: runbooks.StepStatusCompleted, RequiresApproval: false},
		{StepOrder: 2, StepID: "s2", Title: "Approve", Status: runbooks.StepStatusPending, RequiresApproval: true},
		{StepOrder: 3, StepID: "s3", Title: "Execute", Status: runbooks.StepStatusPending, RequiresApproval: false},
	}

	// Cannot reset terminal step.
	if err := runbooks.ValidateStepTransition(all[0], runbooks.StepStatusInProgress, "", all); !errors.Is(err, runbooks.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition, got %v", err)
	}
	// Cannot revert to pending.
	if err := runbooks.ValidateStepTransition(all[1], runbooks.StepStatusPending, "", all); !errors.Is(err, runbooks.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for pending reset, got %v", err)
	}
	// Cannot skip approval-gated step without overrideReason.
	if err := runbooks.ValidateStepTransition(all[1], runbooks.StepStatusSkipped, "", all); !errors.Is(err, runbooks.ErrApprovalRequired) {
		t.Fatalf("expected ErrApprovalRequired skipping approval step, got %v", err)
	}
	// Skipping approval-gated step with overrideReason succeeds.
	if err := runbooks.ValidateStepTransition(all[1], runbooks.StepStatusSkipped, "VP approved on Slack #inc-42", all); err != nil {
		t.Fatalf("expected override skip to pass, got %v", err)
	}
	// Cannot complete step 3 while earlier approval step 2 is still pending.
	if err := runbooks.ValidateStepTransition(all[2], runbooks.StepStatusCompleted, "", all); !errors.Is(err, runbooks.ErrApprovalRequired) {
		t.Fatalf("expected ErrApprovalRequired completing past pending approval, got %v", err)
	}
	// Starting step 3 with overrideReason succeeds.
	if err := runbooks.ValidateStepTransition(all[2], runbooks.StepStatusInProgress, "Emergency bypass", all); err != nil {
		t.Fatalf("expected override start to pass, got %v", err)
	}
	// Once step 2 is completed, step 3 can complete normally.
	all[1].Status = runbooks.StepStatusCompleted
	if err := runbooks.ValidateStepTransition(all[2], runbooks.StepStatusCompleted, "", all); err != nil {
		t.Fatalf("expected step 3 complete to pass after approval, got %v", err)
	}
	// Failed step can be retried.
	all[2].Status = runbooks.StepStatusFailed
	if err := runbooks.ValidateStepTransition(all[2], runbooks.StepStatusInProgress, "", all); err != nil {
		t.Fatalf("expected retry from failed to in_progress, got %v", err)
	}
}

func TestCSVFormulaSanitization(t *testing.T) {
	cases := map[string]string{
		"=CMD|' /C calc'!A0": "'=CMD|' /C calc'!A0",
		"+1+1":               "'+1+1",
		"-2+3":               "'-2+3",
		"@SUM(A1:A5)":        "'@SUM(A1:A5)",
		"\tcmd":              "'\tcmd",
		"\rcmd":              "'\rcmd",
		"\ncmd":              "'\ncmd",
		"\n=1+1":             "'\n=1+1",
		"  =1+1":             "'  =1+1",
		" \t+2+2":            "' \t+2+2",
		" \tfoo":             "' \tfoo",
		" \nbar":             "' \nbar",
		"  -3":               "'  -3",
		"  @evil()":          "'  @evil()",
		"Normal text":        "Normal text",
		"":                   "",
	}
	for in, want := range cases {
		if got := runbooks.SanitizeCSVCell(in); got != want {
			t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", in, got, want)
		}
	}

	raw, err := runbooks.ExportHistoryCSV([]runbooks.HistoryItem{{
		Name:        "run-1",
		RunbookRef:  "rb-1",
		Title:       `=HYPERLINK("http://evil","click")`,
		Service:     "payments",
		Severity:    "sev1",
		Category:    "incident",
		Environment: "prod",
		State:       "completed",
		Summary:     `He said "ok", then +done`,
		ProgressBps: 10000,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\r\n") {
		t.Fatalf("expected RFC-4180 CRLF line endings")
	}
	recs, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil || len(recs) != 2 {
		t.Fatalf("parse CSV: len=%d err=%v", len(recs), err)
	}
	if !strings.HasPrefix(recs[1][2], "'=") {
		t.Fatalf("formula cell not neutralized: %q", recs[1][2])
	}

	stepCSV, err := runbooks.ExportExecutionStepsCSV("exec-1", []runbooks.StepRun{{
		StepOrder:  1,
		StepID:     "s1",
		Title:      "@evil",
		Status:     "completed",
		OutputNote: "-drop",
	}})
	if err != nil {
		t.Fatal(err)
	}
	stepRecs, err := csv.NewReader(strings.NewReader(string(stepCSV))).ReadAll()
	if err != nil || len(stepRecs) != 2 {
		t.Fatalf("parse step CSV: len=%d err=%v", len(stepRecs), err)
	}
	if stepRecs[1][3] != "'@evil" || stepRecs[1][12] != "'-drop" {
		t.Fatalf("step CSV formula not neutralized: title=%q note=%q", stepRecs[1][3], stepRecs[1][12])
	}
}

func TestAnalyticsOverviewAndHistory(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	s1 := metav1.NewTime(now.Add(-2 * time.Hour))
	f1 := metav1.NewTime(now.Add(-100 * time.Minute)) // 20 min = 1200s
	s2 := metav1.NewTime(now.Add(-30 * time.Minute))
	f2 := metav1.NewTime(now.Add(-10 * time.Minute)) // 20 min = 1200s
	s3 := metav1.NewTime(now.Add(-5 * time.Minute))

	rbs := []runbooksv1alpha1.Runbook{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "pg-failover"},
			Spec: runbooksv1alpha1.RunbookSpec{
				Title:            "Postgres Failover",
				Service:          "payments",
				Owner:            "dba-team",
				Severity:         "sev1",
				Category:         "database",
				EstimatedMinutes: 15,
				Active:           true,
				Version:          2,
				Steps:            sampleSteps(),
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "cache-flush"},
			Spec: runbooksv1alpha1.RunbookSpec{
				Title:            "Redis Cache Flush",
				Service:          "edge",
				Owner:            "platform",
				Severity:         "sev3",
				Category:         "maintenance",
				EstimatedMinutes: 10,
				Active:           false,
				Version:          1,
				Steps:            sampleSteps()[:2],
			},
		},
	}
	execs := []runbooksv1alpha1.RunbookExecution{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "pg-failover-a", UID: types.UID("u1")},
			Spec:       runbooksv1alpha1.RunbookExecutionSpec{RunbookRef: "pg-failover", Title: "Run A", Environment: "prod", State: "completed", TriggeredBy: "alice", StartedAt: &s1, FinishedAt: &f1},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "pg-failover-b", UID: types.UID("u2")},
			Spec:       runbooksv1alpha1.RunbookExecutionSpec{RunbookRef: "pg-failover", Title: "Run B", Environment: "staging", State: "failed", TriggeredBy: "bob", StartedAt: &s2, FinishedAt: &f2},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "pg-failover-c", UID: types.UID("u3")},
			Spec:       runbooksv1alpha1.RunbookExecutionSpec{RunbookRef: "pg-failover", Title: "Run C", IncidentRef: "INC-2026-041", Environment: "prod", State: "running", TriggeredBy: "carol", StartedAt: &s3},
		},
	}

	overview := runbooks.BuildOverview(rbs, execs, map[string]runbooks.StepProgress{
		"u3": {TotalSteps: 4, CompletedSteps: 1, PendingSteps: 3, ProgressBps: 2500},
	}, now)
	if overview.KPIs.TotalRunbooks != 2 || overview.KPIs.ActiveRunbooks != 1 {
		t.Fatalf("unexpected runbook KPIs: %+v", overview.KPIs)
	}
	if overview.KPIs.RunningExecutions != 1 || overview.KPIs.Executions30d != 3 {
		t.Fatalf("unexpected exec KPIs: %+v", overview.KPIs)
	}
	if overview.KPIs.SuccessRateBps != 5000 || overview.KPIs.AvgDurationSeconds != 1200 {
		t.Fatalf("unexpected reliability KPIs: %+v", overview.KPIs)
	}
	if len(overview.ActiveExecutions) != 1 || overview.ActiveExecutions[0].ProgressBps != 2500 {
		t.Fatalf("unexpected active executions: %+v", overview.ActiveExecutions)
	}

	hist := runbooks.BuildHistory(rbs, execs, nil, nil, runbooks.HistoryFilter{Query: "INC-2026-041"}, now)
	if hist.TotalCount != 1 || hist.Executions[0].Name != "pg-failover-c" {
		t.Fatalf("unexpected filtered history: %+v", hist)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	url := databasetest.URLAs(t, "runbooks_app")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open non-superuser DB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Verify Postgres applied ENABLE + FORCE ROW LEVEL SECURITY on runbook_step_runs.
	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	var relrowsecurity, relforcerowsecurity bool
	err = wsA.QueryRow(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c
		WHERE c.relname = 'runbook_step_runs' AND $1 <> ''`).Scan(&relrowsecurity, &relforcerowsecurity)
	if err != nil {
		t.Fatalf("query pg_class RLS flags: %v", err)
	}
	if !relrowsecurity || !relforcerowsecurity {
		t.Fatalf("expected ENABLE and FORCE RLS, got rls=%v force=%v", relrowsecurity, relforcerowsecurity)
	}

	if _, err := runbooks.MaterializeSteps(ctx, wsA, "uid-shared", "exec-a", "rb-a", sampleSteps()); err != nil {
		t.Fatalf("materialize wsA: %v", err)
	}
	if _, err := runbooks.MaterializeSteps(ctx, wsB, "uid-shared", "exec-b", "rb-b", sampleSteps()[:2]); err != nil {
		t.Fatalf("materialize wsB: %v", err)
	}

	stepsA, err := runbooks.ListStepsByExecutionUID(ctx, wsA, "uid-shared")
	if err != nil || len(stepsA) != 4 {
		t.Fatalf("wsA steps = %d, err=%v", len(stepsA), err)
	}
	stepsB, err := runbooks.ListStepsByExecutionUID(ctx, wsB, "uid-shared")
	if err != nil || len(stepsB) != 2 {
		t.Fatalf("wsB steps = %d, err=%v", len(stepsB), err)
	}

	// Cross-tenant update must not affect wsA.
	if err := runbooks.DeleteByExecutionUID(ctx, wsB, "uid-shared"); err != nil {
		t.Fatalf("delete wsB: %v", err)
	}
	stepsAAfter, err := runbooks.ListStepsByExecutionUID(ctx, wsA, "uid-shared")
	if err != nil || len(stepsAAfter) != 4 {
		t.Fatalf("wsA steps after wsB delete = %d, err=%v", len(stepsAAfter), err)
	}
}

func TestMaterializeAndTransitionSteps(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team-ops")

	steps, err := runbooks.MaterializeSteps(ctx, ws, "uid-1", "exec-1", "pg-failover", sampleSteps())
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 4 {
		t.Fatalf("got %d steps, want 4", len(steps))
	}

	base := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	// Start and complete step 1.
	st1, prog, err := runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID:  "uid-1",
		ExecutionName: "exec-1",
		StepID:        "confirm-alert",
		Status:        runbooks.StepStatusInProgress,
		Operator:      "alice",
		Now:           base,
	})
	if err != nil || st1.Status != runbooks.StepStatusInProgress || prog.InProgressSteps != 1 {
		t.Fatalf("start step 1: %+v %+v %v", st1, prog, err)
	}
	st1, prog, err = runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID:  "uid-1",
		ExecutionName: "exec-1",
		StepID:        "confirm-alert",
		Status:        runbooks.StepStatusCompleted,
		Operator:      "alice",
		OutputNote:    "Primary pod CrashLoopBackOff confirmed",
		Now:           base.Add(90 * time.Second),
	})
	if err != nil || st1.DurationSeconds != 90 || prog.CompletedSteps != 1 || prog.ProgressBps != 2500 {
		t.Fatalf("complete step 1: %+v %+v %v", st1, prog, err)
	}

	// Re-materializing must NOT overwrite operator progress.
	again, err := runbooks.MaterializeSteps(ctx, ws, "uid-1", "exec-1", "pg-failover", sampleSteps())
	if err != nil || again[0].Status != runbooks.StepStatusCompleted {
		t.Fatalf("idempotent materialize clobbered step 1: %+v %v", again, err)
	}

	// Skipping approval step 2 without override fails.
	_, _, err = runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID: "uid-1",
		StepID:       "approve-failover",
		Status:       runbooks.StepStatusSkipped,
		Now:          base.Add(2 * time.Minute),
	})
	if !errors.Is(err, runbooks.ErrApprovalRequired) {
		t.Fatalf("expected ErrApprovalRequired, got %v", err)
	}

	// Completing step 3 before approval step 2 fails.
	_, _, err = runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID: "uid-1",
		StepOrder:    3,
		Status:       runbooks.StepStatusCompleted,
		Now:          base.Add(3 * time.Minute),
	})
	if !errors.Is(err, runbooks.ErrApprovalRequired) {
		t.Fatalf("expected ErrApprovalRequired for out-of-order step 3, got %v", err)
	}

	// Complete step 2, fail step 3, verify bottlenecks & overview stats.
	if _, _, err := runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID: "uid-1",
		StepID:       "approve-failover",
		Status:       runbooks.StepStatusCompleted,
		Operator:     "lead",
		Now:          base.Add(4 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID: "uid-1",
		StepID:       "shift-traffic",
		Status:       runbooks.StepStatusFailed,
		Operator:     "sre",
		OutputNote:   "Ingress quota exceeded",
		Now:          base.Add(5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	stats, err := runbooks.OverviewStepStats(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	p := stats["uid-1"]
	if p.TotalSteps != 4 || p.CompletedSteps != 2 || p.FailedSteps != 1 || p.PendingSteps != 1 || p.ProgressBps != 7500 {
		t.Fatalf("unexpected overview stats: %+v", p)
	}

	bottlenecks, err := runbooks.StepBottlenecks(ctx, ws, "pg-failover", 10)
	if err != nil || len(bottlenecks) == 0 || bottlenecks[0].StepID != "shift-traffic" || bottlenecks[0].FailedRuns != 1 {
		t.Fatalf("unexpected bottlenecks: %+v, err=%v", bottlenecks, err)
	}

	// Delete cleans up all rows for execution UID.
	if err := runbooks.DeleteByExecutionUID(ctx, ws, "uid-1"); err != nil {
		t.Fatal(err)
	}
	after, err := runbooks.ListStepsByExecutionUID(ctx, ws, "uid-1")
	if err != nil || len(after) != 0 {
		t.Fatalf("expected 0 steps after delete, got %d, err=%v", len(after), err)
	}
}

func TestConcurrentAdvisoryLockStepUpdates(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team-race")

	// Concurrently materialize the same execution 8 times.
	var matWG sync.WaitGroup
	matErrs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		matWG.Add(1)
		go func() {
			defer matWG.Done()
			rows, err := runbooks.MaterializeSteps(ctx, ws, "uid-race", "exec-race", "rb-race", sampleSteps())
			if err != nil {
				matErrs <- err
				return
			}
			if len(rows) != 4 {
				matErrs <- errors.New("expected exactly 4 materialized steps")
			}
		}()
	}
	matWG.Wait()
	close(matErrs)
	for err := range matErrs {
		t.Fatalf("concurrent materialize error: %v", err)
	}

	// Complete approval step first so concurrent updates to steps 1, 3, 4 can race cleanly.
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	if _, _, err := runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID: "uid-race",
		StepID:       "approve-failover",
		Status:       runbooks.StepStatusCompleted,
		Operator:     "approver",
		Now:          now,
	}); err != nil {
		t.Fatal(err)
	}

	// Concurrently complete distinct steps and confirm no lost counts or ordering issues.
	var wg sync.WaitGroup
	targets := []string{"confirm-alert", "shift-traffic", "verify-slo"}
	errs := make(chan error, len(targets))
	for _, id := range targets {
		wg.Add(1)
		go func(stepID string) {
			defer wg.Done()
			_, _, err := runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
				ExecutionUID: "uid-race",
				StepID:       stepID,
				Status:       runbooks.StepStatusCompleted,
				Operator:     "worker-" + stepID,
				Now:          now.Add(time.Minute),
			})
			if err != nil {
				errs <- err
			}
		}(id)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent step update error: %v", err)
	}

	finalSteps, err := runbooks.ListStepsByExecutionUID(ctx, ws, "uid-race")
	if err != nil {
		t.Fatal(err)
	}
	prog := runbooks.ComputeProgress(finalSteps)
	if prog.TotalSteps != 4 || prog.CompletedSteps != 4 || prog.ProgressBps != 10000 {
		t.Fatalf("unexpected final progress after concurrent updates: %+v", prog)
	}
}
