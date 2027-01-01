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

package onboarding_test

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/migrations"
	"github.com/railgrid/addon-samples/addons/onboarding/onboarding"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func samplePlan() *onboardingv1alpha1.OnboardingPlan {
	return &onboardingv1alpha1.OnboardingPlan{
		ObjectMeta: metav1.ObjectMeta{Name: "eng-hire"},
		Spec: onboardingv1alpha1.OnboardingPlanSpec{
			DisplayName:  "Engineering New Hire",
			Kind:         "employee",
			Department:   "Engineering",
			OwnerEmail:   "people-ops@acme.dev",
			DurationDays: 90,
			Active:       true,
			Tasks: []onboardingv1alpha1.PlanTask{
				{ID: "laptop", Title: "Ship laptop & security key", Phase: "pre_start", OwnerRole: "IT", DayOffset: -5, Required: true},
				{ID: "handbook", Title: "Read employee handbook", Phase: "day_1", OwnerRole: "New Hire", DayOffset: 0, Required: true, LinkURL: "https://handbook.acme.dev"},
				{ID: "coffee-chat", Title: "Schedule buddy coffee chat", Phase: "week_1", OwnerRole: "Buddy", DayOffset: 3, Required: false},
				{ID: "first-pr", Title: "Ship first pull request", Phase: "day_30", OwnerRole: "Manager", DayOffset: 14, Required: true},
				{ID: "review-90", Title: "90-day growth checkpoint", Phase: "day_90", OwnerRole: "Manager", DayOffset: 90, Required: false},
			},
		},
	}
}

func sampleJourney(uid, name, startDate string) *onboardingv1alpha1.OnboardingJourney {
	return &onboardingv1alpha1.OnboardingJourney{
		ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID(uid)},
		Spec: onboardingv1alpha1.OnboardingJourneySpec{
			PlanRef:      "eng-hire",
			SubjectName:  "Alex Rivera",
			SubjectEmail: "alex@acme.dev",
			Kind:         "employee",
			Department:   "Engineering",
			ManagerEmail: "mgr@acme.dev",
			BuddyEmail:   "buddy@acme.dev",
			StartDate:    startDate,
			State:        "active",
		},
	}
}

func TestDueDateOffsetAndOverdueMath(t *testing.T) {
	// Cross leap-year February boundary with exact UTC calendar days.
	due, err := onboarding.DueDate("2024-02-27", 3)
	if err != nil {
		t.Fatalf("DueDate failed: %v", err)
	}
	if got := onboarding.FormatDate(due); got != "2024-03-01" {
		t.Fatalf("got %s, want 2024-03-01", got)
	}

	// Negative pre-start offset crossing year boundary.
	pre, err := onboarding.DueDate("2026-01-03", -5)
	if err != nil {
		t.Fatalf("DueDate negative failed: %v", err)
	}
	if got := onboarding.FormatDate(pre); got != "2025-12-29" {
		t.Fatalf("got %s, want 2025-12-29", got)
	}

	today, _ := onboarding.ParseDate("2026-03-10")
	pastDue, _ := onboarding.ParseDate("2026-03-06")
	if got := onboarding.DaysOverdue(pastDue, today, "pending"); got != 4 {
		t.Fatalf("expected 4 days overdue, got %d", got)
	}
	if got := onboarding.DaysOverdue(pastDue, today, "in_progress"); got != 4 {
		t.Fatalf("expected 4 days overdue for in_progress, got %d", got)
	}
	if got := onboarding.DaysOverdue(pastDue, today, "completed"); got != 0 {
		t.Fatalf("completed task should not be overdue, got %d", got)
	}
	if got := onboarding.DaysOverdue(pastDue, today, "skipped"); got != 0 {
		t.Fatalf("skipped task should not be overdue, got %d", got)
	}
	if got := onboarding.DaysOverdue(today, today, "pending"); got != 0 {
		t.Fatalf("task due today should not be overdue, got %d", got)
	}
}

func TestProgressBpsAndAssigneeResolution(t *testing.T) {
	if got := onboarding.ProgressBps(0, 0, 0); got != 0 {
		t.Fatalf("expected 0 for zero tasks, got %d", got)
	}
	if got := onboarding.ProgressBps(5, 0, 8); got != 6250 {
		t.Fatalf("expected 6250 bps, got %d", got)
	}
	if got := onboarding.ProgressBps(2, 1, 4); got != 7500 {
		t.Fatalf("expected 7500 bps, got %d", got)
	}
	if got := onboarding.ProgressBps(10, 2, 5); got != 10000 {
		t.Fatalf("expected clamped 10000 bps, got %d", got)
	}
	if got := onboarding.AvgBps([]int64{5000, 10000, 0}); got != 5000 {
		t.Fatalf("expected avg 5000 bps, got %d", got)
	}
	if got := onboarding.AvgDaysToComplete([]int32{10, 20, 30}); got != 20 {
		t.Fatalf("expected avg 20 days, got %d", got)
	}
	if got := onboarding.ResolveAssignee("New Hire", "hire@a.io", "mgr@a.io", "bud@a.io", "ops@a.io"); got != "hire@a.io" {
		t.Fatalf("New Hire resolved to %q", got)
	}
	if got := onboarding.ResolveAssignee("Manager", "hire@a.io", "mgr@a.io", "bud@a.io", "ops@a.io"); got != "mgr@a.io" {
		t.Fatalf("Manager resolved to %q", got)
	}
	if got := onboarding.ResolveAssignee("Buddy", "hire@a.io", "mgr@a.io", "bud@a.io", "ops@a.io"); got != "bud@a.io" {
		t.Fatalf("Buddy resolved to %q", got)
	}
	if got := onboarding.ResolveAssignee("IT", "hire@a.io", "mgr@a.io", "bud@a.io", "ops@a.io"); got != "ops@a.io" {
		t.Fatalf("IT resolved to %q", got)
	}
	if err := onboarding.ValidateLinkURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected javascript: URL to be rejected")
	}
	if err := onboarding.ValidateLinkURL("https://docs.acme.dev/onboarding"); err != nil {
		t.Fatalf("expected https URL to be allowed: %v", err)
	}
}

func TestCSVFormulaSanitization(t *testing.T) {
	cases := map[string]string{
		"=CMD|' /C calc'!A0": "'=CMD|' /C calc'!A0",
		"+SUM(A1:A2)":        "'+SUM(A1:A2)",
		"-1+1":               "'-1+1",
		"@evil":              "'@evil",
		"  =1+1":             "'  =1+1",
		"\tformula":          "'\tformula",
		"\r=cmd":             "'\r=cmd",
		"\n+cmd":             "'\n+cmd",
		"safe value":         "safe value",
		"":                   "",
	}
	for input, want := range cases {
		if got := onboarding.SanitizeCSVField(input); got != want {
			t.Fatalf("SanitizeCSVField(%q) = %q, want %q", input, got, want)
		}
	}

	j := sampleJourney("uid-csv", "alex-rivera", "2026-03-01")
	j.Spec.SubjectName = `=HYPERLINK("http://evil")`
	j.Spec.Notes = "+1-800-evil"
	plan := samplePlan()
	tasks, err := onboarding.MaterializeTasks(j, plan)
	if err != nil {
		t.Fatal(err)
	}
	tasks[0].Note = "@payload"
	today, _ := onboarding.ParseDate("2026-03-10")
	raw, err := onboarding.BuildCSV([]onboardingv1alpha1.OnboardingJourney{*j}, map[string][]onboarding.Task{"uid-csv": tasks}, today)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("invalid RFC-4180 CSV: %v", err)
	}
	if len(records) != 1+len(tasks) {
		t.Fatalf("got %d CSV rows, want %d", len(records), 1+len(tasks))
	}
	if got := records[1][2]; !strings.HasPrefix(got, "'=") {
		t.Fatalf("subject_name formula not neutralized: %q", got)
	}
	if got := records[1][len(records[1])-1]; got != "'@payload" {
		t.Fatalf("task_note formula not neutralized: %q", got)
	}
}

func TestPostgresWorkflowsAndGuards(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA, wsB := db.Workspace("ws-alpha"), db.Workspace("ws-beta")
	today, _ := onboarding.ParseDate("2026-03-10")
	plan := samplePlan()
	jA := sampleJourney("uid-a", "alex-rivera", "2026-03-01")
	jB := sampleJourney("uid-b", "sam-lee", "2026-03-01")

	tasksA, err := onboarding.MaterializeTasks(jA, plan)
	if err != nil {
		t.Fatal(err)
	}
	tasksB, err := onboarding.MaterializeTasks(jB, plan)
	if err != nil {
		t.Fatal(err)
	}
	gotA, err := onboarding.Materialize(ctx, wsA, string(jA.UID), jA.Name, plan.Name, tasksA, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotA) != 5 {
		t.Fatalf("expected 5 tasks, got %d", len(gotA))
	}
	if _, err := onboarding.Materialize(ctx, wsB, string(jB.UID), jB.Name, plan.Name, tasksB, today); err != nil {
		t.Fatal(err)
	}

	// Required task skip guard: fails without overrideReason, succeeds with it.
	if _, err := onboarding.UpdateTask(ctx, wsA, "uid-a", "laptop", "skipped", "ops@acme.dev", "no laptop", "", today); !errors.Is(err, onboarding.ErrOverrideRequired) {
		t.Fatalf("expected ErrOverrideRequired, got %v", err)
	}
	skipped, err := onboarding.UpdateTask(ctx, wsA, "uid-a", "laptop", "skipped", "ops@acme.dev", "BYOD", "approved by IT", today)
	if err != nil {
		t.Fatalf("expected skip with overrideReason to succeed: %v", err)
	}
	if skipped.Status != "skipped" || !strings.Contains(skipped.Note, "approved by IT") {
		t.Fatalf("unexpected skipped task: %+v", skipped)
	}

	// Optional task skip works without overrideReason.
	if _, err := onboarding.UpdateTask(ctx, wsA, "uid-a", "coffee-chat", "skipped", "mgr@acme.dev", "later", "", today); err != nil {
		t.Fatalf("optional task skip should succeed: %v", err)
	}

	// Re-materializing is idempotent and preserves completed/skipped progress.
	reMat, err := onboarding.Materialize(ctx, wsA, string(jA.UID), jA.Name, plan.Name, tasksA, today)
	if err != nil {
		t.Fatal(err)
	}
	if reMat[0].Status != "skipped" {
		t.Fatalf("re-materialize clobbered task status: %+v", reMat[0])
	}

	// Reassign and shift due date.
	reassigned, err := onboarding.ReassignTask(ctx, wsA, "uid-a", "handbook", "new-owner@acme.dev", "2026-03-02", today)
	if err != nil {
		t.Fatal(err)
	}
	if reassigned.AssigneeEmail != "new-owner@acme.dev" || reassigned.DueDate != "2026-03-02" || !reassigned.IsOverdue {
		t.Fatalf("unexpected reassigned task: %+v", reassigned)
	}

	// Complete a task and inspect summary metrics.
	if _, err := onboarding.UpdateTask(ctx, wsA, "uid-a", "first-pr", "completed", "mgr@acme.dev", "merged PR #42", "", today); err != nil {
		t.Fatal(err)
	}
	allA, err := onboarding.ListByJourney(ctx, wsA, "uid-a", today)
	if err != nil {
		t.Fatal(err)
	}
	metrics := onboarding.SummarizeTasks(allA, today)
	if metrics.CompletedTasks != 1 || metrics.SkippedTasks != 2 || metrics.PendingTasks != 2 || metrics.ProgressBps != 6000 || metrics.OverdueTasks != 1 {
		t.Fatalf("unexpected metrics: %+v", metrics)
	}

	// Cross-workspace isolation: wsA must never see wsB's tasks.
	overdueA, err := onboarding.ListOverdue(ctx, wsA, today, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range overdueA {
		if tk.JourneyUID != "uid-a" {
			t.Fatalf("workspace leak: got task from %s", tk.JourneyUID)
		}
	}

	// Delete cleanup.
	if err := onboarding.DeleteByJourney(ctx, wsA, "uid-a"); err != nil {
		t.Fatal(err)
	}
	leftA, err := onboarding.ListByJourney(ctx, wsA, "uid-a", today)
	if err != nil || len(leftA) != 0 {
		t.Fatalf("expected 0 tasks after delete, got %d (%v)", len(leftA), err)
	}
	leftB, err := onboarding.ListByJourney(ctx, wsB, "uid-b", today)
	if err != nil || len(leftB) != 5 {
		t.Fatalf("expected wsB unaffected (5 tasks), got %d (%v)", len(leftB), err)
	}
}

func TestConcurrentAdvisoryLockMaterializeAndUpdate(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-conc")
	today, _ := onboarding.ParseDate("2026-03-10")
	plan := samplePlan()
	j := sampleJourney("uid-conc", "conc-hire", "2026-03-10")
	tasks, err := onboarding.MaterializeTasks(j, plan)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := onboarding.Materialize(ctx, ws, string(j.UID), j.Name, plan.Name, tasks, today); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent materialize failed: %v", err)
	}

	var updWG sync.WaitGroup
	updErrs := make(chan error, 10)
	statuses := []string{"in_progress", "completed"}
	for i, tk := range tasks {
		updWG.Add(1)
		go func(key, st string) {
			defer updWG.Done()
			if _, err := onboarding.UpdateTask(ctx, ws, string(j.UID), key, st, "bot@acme.dev", "parallel update", "", today); err != nil {
				updErrs <- err
			}
		}(tk.TaskKey, statuses[i%len(statuses)])
	}
	updWG.Wait()
	close(updErrs)
	for err := range updErrs {
		t.Fatalf("concurrent update failed: %v", err)
	}

	got, err := onboarding.ListByJourney(ctx, ws, string(j.UID), today)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(tasks) {
		t.Fatalf("expected %d unique tasks after concurrent materialize, got %d", len(tasks), len(got))
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	baseURL := os.Getenv("RAILGRID_TEST_POSTGRES_URL")
	if baseURL == "" {
		t.Fatal("RAILGRID_TEST_POSTGRES_URL must be set to verify non-superuser forced RLS")
	}

	// Open a dedicated schema and migrate through sdk/database.
	schema := fmt.Sprintf("rls_onboarding_%d", time.Now().UnixNano())
	adminDB, err := sql.Open("postgres", baseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = adminDB.Close() }()
	ctx := t.Context()
	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = adminDB.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}()

	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	schemaURL := baseURL + sep + "search_path=" + schema
	db, err := database.Open(ctx, database.Options{URL: schemaURL, Migrations: migrations.Files()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	// Verify pg_class has relrowsecurity=true and relforcerowsecurity=true and railgrid_workspace policy exists.
	var enabled, forced bool
	err = adminDB.QueryRowContext(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relname = 'onboarding_tasks'`, schema).Scan(&enabled, &forced)
	if err != nil {
		t.Fatalf("querying pg_class: %v", err)
	}
	if !enabled || !forced {
		t.Fatalf("expected RLS enabled=%v forced=%v, got enabled=%v forced=%v", true, true, enabled, forced)
	}
	var policyCount int
	err = adminDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_policies
		WHERE schemaname = $1 AND tablename = 'onboarding_tasks' AND policyname = 'railgrid_workspace'`, schema).Scan(&policyCount)
	if err != nil || policyCount != 1 {
		t.Fatalf("expected railgrid_workspace policy on onboarding_tasks, got %d (%v)", policyCount, err)
	}

	// Seed two workspaces via sdk/database.
	today, _ := onboarding.ParseDate("2026-03-10")
	plan := samplePlan()
	tasksA, _ := onboarding.MaterializeTasks(sampleJourney("uid-rls-a", "j-a", "2026-03-01"), plan)
	tasksB, _ := onboarding.MaterializeTasks(sampleJourney("uid-rls-b", "j-b", "2026-03-01"), plan)
	if _, err := onboarding.Materialize(ctx, db.Workspace("ws-rls-a"), "uid-rls-a", "j-a", plan.Name, tasksA, today); err != nil {
		t.Fatal(err)
	}
	if _, err := onboarding.Materialize(ctx, db.Workspace("ws-rls-b"), "uid-rls-b", "j-b", plan.Name, tasksB, today); err != nil {
		t.Fatal(err)
	}

	// Test using a non-superuser role inside a transaction so RLS is truly enforced by Postgres.
	roleName := fmt.Sprintf("ob_rls_user_%d", time.Now().UnixNano())
	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE ROLE %s NOLOGIN NOSUPERUSER NOBYPASSRLS`, roleName)); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = adminDB.ExecContext(ctx, "DROP ROLE IF EXISTS "+roleName)
	}()
	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`GRANT USAGE ON SCHEMA %s TO %s`, schema, roleName)); err != nil {
		t.Fatal(err)
	}
	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %s TO %s`, schema, roleName)); err != nil {
		t.Fatal(err)
	}

	tx, err := adminDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL search_path TO %s`, schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL ROLE %s`, roleName)); err != nil {
		t.Fatal(err)
	}
	// Without setting railgrid.workspace, non-superuser sees 0 rows.
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM onboarding_tasks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("non-superuser without railgrid.workspace saw %d rows, want 0", count)
	}
	// Set railgrid.workspace = 'ws-rls-a': must see ONLY ws-rls-a's 5 rows.
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-rls-a', true)`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM onboarding_tasks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(tasksA) {
		t.Fatalf("non-superuser in ws-rls-a saw %d rows, want %d", count, len(tasksA))
	}
	// Attempting to insert a row belonging to ws-rls-b while scoped to ws-rls-a must fail WITH CHECK.
	_, err = tx.ExecContext(ctx, `INSERT INTO onboarding_tasks (
		workspace, id, journey_uid, journey_name, plan_name, sort_order, task_key, title, phase, owner_role, due_date
	) VALUES ('ws-rls-b', 'bad-id', 'uid-bad', 'j-bad', 'eng-hire', 0, 'k', 't', 'day_1', 'IT', '2026-03-10')`)
	if err == nil {
		t.Fatal("expected RLS WITH CHECK violation inserting row for wrong workspace")
	}
}
