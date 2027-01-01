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

package timeoff_test

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/railgrid/addon-samples/addons/timeoff/migrations"
	"github.com/railgrid/addon-samples/addons/timeoff/timeoff"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := timeoff.ParseDate(s)
	if err != nil {
		t.Fatalf("parse date %q: %v", s, err)
	}
	return d
}

func TestWorkingDaysAndHours(t *testing.T) {
	// 2027-01-04 (Mon) through 2027-01-10 (Sun) => 5 working days, 40h
	days, err := timeoff.WorkingDays(mustDate(t, "2027-01-04"), mustDate(t, "2027-01-10"), nil)
	if err != nil || days != 5 {
		t.Fatalf("expected 5 working days, got %d (err=%v)", days, err)
	}
	hours, err := timeoff.WorkingHours(mustDate(t, "2027-01-04"), mustDate(t, "2027-01-10"), nil, 0)
	if err != nil || hours != 40 {
		t.Fatalf("expected 40 hours, got %d (err=%v)", hours, err)
	}

	// Exclude one holiday (Wed 2027-01-06) => 4 working days, 32h
	hours, err = timeoff.WorkingHours(mustDate(t, "2027-01-04"), mustDate(t, "2027-01-10"), []string{"2027-01-06", "2027-01-09"}, 0)
	if err != nil || hours != 32 {
		t.Fatalf("expected 32 hours with Wed holiday (Sat holiday ignored), got %d (err=%v)", hours, err)
	}

	// Half-day override (4h on a single Monday)
	hours, err = timeoff.WorkingHours(mustDate(t, "2027-01-04"), mustDate(t, "2027-01-04"), nil, 4)
	if err != nil || hours != 4 {
		t.Fatalf("expected 4 override hours, got %d (err=%v)", hours, err)
	}

	// Override exceeding working-day capacity rejected
	if _, err := timeoff.WorkingHours(mustDate(t, "2027-01-04"), mustDate(t, "2027-01-04"), nil, 12); !errors.Is(err, timeoff.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for inflated hours, got %v", err)
	}

	// Weekend-only range rejected
	if _, err := timeoff.WorkingHours(mustDate(t, "2027-01-09"), mustDate(t, "2027-01-10"), nil, 0); !errors.Is(err, timeoff.ErrInvalidDates) {
		t.Fatalf("expected ErrInvalidDates for weekend-only range, got %v", err)
	}

	// Holiday-only weekday range rejected
	if _, err := timeoff.WorkingHours(mustDate(t, "2027-01-01"), mustDate(t, "2027-01-01"), []string{"2027-01-01"}, 0); !errors.Is(err, timeoff.ErrInvalidDates) {
		t.Fatalf("expected ErrInvalidDates for holiday-only range, got %v", err)
	}

	// End before start rejected
	if _, err := timeoff.WorkingDays(mustDate(t, "2027-01-10"), mustDate(t, "2027-01-04"), nil); !errors.Is(err, timeoff.ErrInvalidDates) {
		t.Fatalf("expected ErrInvalidDates for reversed range, got %v", err)
	}
}

func TestComputeBalance(t *testing.T) {
	bal := timeoff.ComputeBalance(80, 40, timeoff.EmployeeTotals{
		AdjustedHours:        16,
		UsedHours:            24,
		PendingHours:         8,
		PendingRequestCount:  1,
		UpcomingRequestCount: 2,
	})
	if bal.AvailableHours != 104 {
		t.Fatalf("expected 80+40+16-24-8=104, got %d", bal.AvailableHours)
	}
}

func TestDetectDepartmentConflicts(t *testing.T) {
	entries := []timeoff.CalendarEntry{
		{ID: "1", EmployeeName: "Alice", Department: "Engineering", StartDate: "2027-02-01", EndDate: "2027-02-05", Status: timeoff.StatusApproved},
		{ID: "2", EmployeeName: "Bob", Department: "Engineering", StartDate: "2027-02-03", EndDate: "2027-02-09", Status: timeoff.StatusPending},
		{ID: "3", EmployeeName: "Carol", Department: "Engineering", StartDate: "2027-02-04", EndDate: "2027-02-04", Status: timeoff.StatusApproved},
		{ID: "4", EmployeeName: "Dan", Department: "Engineering", StartDate: "2027-02-01", EndDate: "2027-02-05", Status: timeoff.StatusDenied},
		{ID: "5", EmployeeName: "Eve", Department: "Design", StartDate: "2027-02-01", EndDate: "2027-02-05", Status: timeoff.StatusApproved},
	}
	conflicts := timeoff.DetectDepartmentConflicts(entries, mustDate(t, "2027-02-01"), mustDate(t, "2027-02-12"), 2)
	if len(conflicts) != 2 {
		t.Fatalf("expected 2 departments, got %d", len(conflicts))
	}
	design, eng := conflicts[0], conflicts[1]
	if design.Department != "Design" || design.HasConflict || design.MaxConcurrent != 1 {
		t.Fatalf("unexpected design conflict: %+v", design)
	}
	if eng.Department != "Engineering" || !eng.HasConflict || eng.MaxConcurrent != 3 || eng.PeakDate != "2027-02-04" {
		t.Fatalf("unexpected engineering conflict: %+v", eng)
	}
	if len(eng.ConflictDays) != 3 { // Wed Feb 3, Thu Feb 4, Fri Feb 5
		t.Fatalf("expected 3 conflict weekdays, got %+v", eng.ConflictDays)
	}
}

func TestCSVFormulaSanitization(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1:A2)":    "'=SUM(A1:A2)",
		"+cmd|' /C calc": "'+cmd|' /C calc",
		"-1+1":           "'-1+1",
		"@SUM(1+1)":      "'@SUM(1+1)",
		"\t=1+1":         "'\t=1+1",
		"\r=1+1":         "'\r=1+1",
		"Normal Name":    "Normal Name",
		"":               "",
	}
	for raw, want := range cases {
		if got := timeoff.SanitizeCSVCell(raw); got != want {
			t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", raw, got, want)
		}
	}

	raw, err := timeoff.FormatCSV("all", []timeoff.ExportEmployeeRow{
		{
			ObjectName:     "alice",
			EmployeeName:   "=HYPERLINK(\"http://evil\")",
			EmployeeEmail:  "alice@example.com",
			Department:     "+Ops",
			PolicyRef:      "us-pto",
			StartingHours:  80,
			AccruedHours:   40,
			AvailableHours: 120,
		},
	}, []timeoff.LeaveRequest{
		{
			ID:            "lr-1",
			EmployeeName:  "@Alice",
			EmployeeEmail: "alice@example.com",
			Department:    "Ops",
			PolicyName:    "us-pto",
			LeaveType:     "pto",
			StartDate:     "2027-03-01",
			EndDate:       "2027-03-02",
			Hours:         16,
			Status:        "pending",
			Reason:        "=cmd|'/c whoami'",
			DecisionNote:  "-note",
		},
	})
	if err != nil {
		t.Fatalf("FormatCSV failed: %v", err)
	}
	if !strings.Contains(string(raw), "\r\n") {
		t.Fatalf("expected RFC-4180 CRLF line endings")
	}
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 CSV rows (1 unified header + 2 records), got %d", len(rows))
	}
	if rows[1][2] != "'=HYPERLINK(\"http://evil\")" {
		t.Fatalf("employee name not neutralized: %q", rows[1][2])
	}
	if rows[1][4] != "'+Ops" {
		t.Fatalf("department not neutralized: %q", rows[1][4])
	}
	if rows[2][2] != "'@Alice" || rows[2][17] != "'=cmd|'/c whoami'" || rows[2][18] != "'-note" {
		t.Fatalf("request row not neutralized: %+v", rows[2])
	}
}

func TestLifecycleAndLedgerInvariant(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-alpha")
	other := db.Workspace("ws-beta")

	alice := timeoff.EmployeeParams{
		ObjectName:    "alice",
		UID:           "uid-alice",
		EmployeeName:  "Alice Chen",
		EmployeeEmail: "alice@example.com",
		Department:    "Engineering",
		StartingHours: 40,
		AccruedHours:  16,
	}
	ptoPolicy := timeoff.PolicyParams{
		Name:             "us-pto",
		LeaveType:        "pto",
		MaxNegativeHours: 0,
		RequiresApproval: true,
		MinNoticeDays:    3,
		Holidays:         []string{"2027-01-06"},
		Active:           true,
	}
	now := mustDate(t, "2027-01-01")

	// Min notice enforced (2027-01-04 is Monday, only 3 days from 2027-01-01; test 2027-01-04 with now=2027-01-03 => 1 day < 3)
	if _, _, err := timeoff.RequestLeave(ctx, ws, timeoff.RequestLeaveInput{
		Employee:         alice,
		Policy:           ptoPolicy,
		StartDate:        "2027-01-04",
		EndDate:          "2027-01-04",
		Now:              mustDate(t, "2027-01-03"),
		EnforceMinNotice: true,
	}); !errors.Is(err, timeoff.ErrMinNotice) {
		t.Fatalf("expected ErrMinNotice, got %v", err)
	}

	// Request Mon Jan 4 - Fri Jan 8 with Wed Jan 6 holiday => 4 days = 32h
	req, bal, err := timeoff.RequestLeave(ctx, ws, timeoff.RequestLeaveInput{
		Employee:         alice,
		Policy:           ptoPolicy,
		StartDate:        "2027-01-04",
		EndDate:          "2027-01-08",
		Reason:           "Winter ski trip",
		Now:              now,
		EnforceMinNotice: true,
	})
	if err != nil {
		t.Fatalf("RequestLeave failed: %v", err)
	}
	if req.Hours != 32 || req.Status != timeoff.StatusPending {
		t.Fatalf("unexpected request: %+v", req)
	}
	if bal.PendingHours != 32 || bal.UsedHours != 0 || bal.AvailableHours != 24 {
		t.Fatalf("unexpected balance after request: %+v", bal)
	}

	// Overlap rejected even against pending request
	if _, _, err := timeoff.RequestLeave(ctx, ws, timeoff.RequestLeaveInput{
		Employee:  alice,
		Policy:    ptoPolicy,
		StartDate: "2027-01-08",
		EndDate:   "2027-01-11",
		Hours:     8,
		Now:       now,
	}); !errors.Is(err, timeoff.ErrOverlap) {
		t.Fatalf("expected ErrOverlap, got %v", err)
	}

	// Approve => usage ledger (-32h)
	approved, bal, err := timeoff.DecideLeave(ctx, ws, timeoff.DecideLeaveInput{
		RequestID:    req.ID,
		Employee:     alice,
		Policy:       ptoPolicy,
		Decision:     "approve",
		DecisionNote: "Have fun!",
		DecidedBy:    "mgr@example.com",
		Now:          now,
	})
	if err != nil {
		t.Fatalf("DecideLeave approve failed: %v", err)
	}
	if approved.Status != timeoff.StatusApproved || bal.UsedHours != 32 || bal.PendingHours != 0 || bal.AvailableHours != 24 {
		t.Fatalf("unexpected state after approve: req=%+v bal=%+v", approved, bal)
	}
	assertLedgerInvariant(t, ws, alice.UID, bal)

	// Re-deciding an approved request fails
	if _, _, err := timeoff.DecideLeave(ctx, ws, timeoff.DecideLeaveInput{
		RequestID: req.ID,
		Employee:  alice,
		Policy:    ptoPolicy,
		Decision:  "deny",
		Now:       now,
	}); !errors.Is(err, timeoff.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition, got %v", err)
	}

	// Cancel approved => refund ledger (+32h)
	cancelled, bal, err := timeoff.CancelLeave(ctx, ws, timeoff.CancelLeaveInput{
		RequestID:   req.ID,
		Employee:    alice,
		Note:        "Plans changed",
		CancelledBy: "alice@example.com",
		Now:         now,
	})
	if err != nil {
		t.Fatalf("CancelLeave failed: %v", err)
	}
	if cancelled.Status != timeoff.StatusCancelled || bal.UsedHours != 0 || bal.AvailableHours != 56 {
		t.Fatalf("unexpected state after cancel: req=%+v bal=%+v", cancelled, bal)
	}
	assertLedgerInvariant(t, ws, alice.UID, bal)

	// Ledger entries contain both usage and refund
	ledger, err := timeoff.ListLedger(ctx, ws, alice.UID, 20)
	if err != nil || len(ledger) != 2 {
		t.Fatalf("expected 2 ledger entries (usage+refund), got %d (err=%v)", len(ledger), err)
	}

	// Adjust balance +8h (carryover)
	_, bal, err = timeoff.AdjustBalance(ctx, ws, timeoff.AdjustBalanceInput{
		Employee:   alice,
		Kind:       timeoff.LedgerCarryover,
		DeltaHours: 8,
		Note:       "FY26 carryover",
		RecordedBy: "hr@example.com",
		Now:        now,
	})
	if err != nil || bal.AdjustedHours != 8 || bal.AvailableHours != 64 {
		t.Fatalf("unexpected balance after adjustment: %+v (err=%v)", bal, err)
	}
	assertLedgerInvariant(t, ws, alice.UID, bal)

	// Auto-approve policy skips pending and writes usage row immediately
	sickPolicy := timeoff.PolicyParams{
		Name:             "sick",
		LeaveType:        "sick",
		RequiresApproval: false,
		Active:           true,
	}
	sickReq, bal, err := timeoff.RequestLeave(ctx, ws, timeoff.RequestLeaveInput{
		Employee:  alice,
		Policy:    sickPolicy,
		StartDate: "2027-01-11",
		EndDate:   "2027-01-11",
		Hours:     4,
		Reason:    "Dentist",
		Now:       now,
	})
	if err != nil || sickReq.Status != timeoff.StatusApproved || sickReq.Hours != 4 || bal.UsedHours != 4 || bal.AvailableHours != 60 {
		t.Fatalf("unexpected auto-approve result: req=%+v bal=%+v err=%v", sickReq, bal, err)
	}
	assertLedgerInvariant(t, ws, alice.UID, bal)

	// Workspace isolation: ws-beta sees nothing from ws-alpha
	otherReqs, err := timeoff.ListRequests(ctx, other, timeoff.RequestFilter{})
	if err != nil || len(otherReqs) != 0 {
		t.Fatalf("expected empty requests in ws-beta, got %d (err=%v)", len(otherReqs), err)
	}

	// DeletePolicyData cleans up sick requests and their ledger rows only
	if err := timeoff.DeletePolicyData(ctx, ws, "sick"); err != nil {
		t.Fatalf("DeletePolicyData failed: %v", err)
	}
	remaining, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{PolicyName: "sick"})
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 sick requests after DeletePolicyData, got %d (err=%v)", len(remaining), err)
	}

	// DeleteEmployeeData wipes all remaining rows for alice
	if err := timeoff.DeleteEmployeeData(ctx, ws, alice.UID); err != nil {
		t.Fatalf("DeleteEmployeeData failed: %v", err)
	}
	reqsAfter, err := timeoff.ListRequests(ctx, ws, timeoff.RequestFilter{EmployeeUID: alice.UID})
	if err != nil || len(reqsAfter) != 0 {
		t.Fatalf("expected 0 requests after delete, got %d", len(reqsAfter))
	}
	ledgerAfter, err := timeoff.ListLedger(ctx, ws, alice.UID, 20)
	if err != nil || len(ledgerAfter) != 0 {
		t.Fatalf("expected 0 ledger rows after delete, got %d", len(ledgerAfter))
	}
}

func assertLedgerInvariant(t *testing.T, ws database.Workspace, uid string, bal timeoff.BalanceSummary) {
	t.Helper()
	sum, err := timeoff.LedgerSum(t.Context(), ws, uid)
	if err != nil {
		t.Fatalf("LedgerSum failed: %v", err)
	}
	want := bal.AdjustedHours - bal.UsedHours
	if sum != want {
		t.Fatalf("ledger invariant violated: SUM(delta_hours)=%d, want adjusted(%d)-used(%d)=%d", sum, bal.AdjustedHours, bal.UsedHours, want)
	}
}

func TestConcurrentAdvisoryLockOverlapAndOverdraft(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-race")

	emp := timeoff.EmployeeParams{
		ObjectName:    "bob",
		UID:           "uid-bob",
		EmployeeName:  "Bob Patel",
		EmployeeEmail: "bob@example.com",
		Department:    "Platform",
		StartingHours: 16, // Only 2 working days available!
		AccruedHours:  0,
	}
	policy := timeoff.PolicyParams{
		Name:             "pto",
		LeaveType:        "pto",
		MaxNegativeHours: 0,
		RequiresApproval: true,
		Active:           true,
	}
	now := mustDate(t, "2027-02-01")

	// 1. Overlap race: 8 goroutines request the exact same date range concurrently.
	const overlapWorkers = 8
	var overlapOK, overlapErr int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < overlapWorkers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, _, err := timeoff.RequestLeave(ctx, ws, timeoff.RequestLeaveInput{
				Employee:  emp,
				Policy:    policy,
				StartDate: "2027-02-08",
				EndDate:   "2027-02-08",
				Hours:     8,
				Reason:    fmt.Sprintf("race-%d", idx),
				Now:       now,
			})
			if err == nil {
				atomic.AddInt32(&overlapOK, 1)
			} else if errors.Is(err, timeoff.ErrOverlap) {
				atomic.AddInt32(&overlapErr, 1)
			} else {
				t.Errorf("unexpected overlap race error: %v", err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if overlapOK != 1 || overlapErr != overlapWorkers-1 {
		t.Fatalf("overlap guard failed: ok=%d overlapErr=%d", overlapOK, overlapErr)
	}

	// 2. Overdraft race: 16h total, 8h already pending => only 8h remaining!
	// Launch 8 goroutines requesting DISTINCT non-overlapping weekdays (8h each).
	dates := []string{
		"2027-02-15", "2027-02-16", "2027-02-17", "2027-02-18",
		"2027-02-19", "2027-02-22", "2027-02-23", "2027-02-24",
	}
	var balOK, balErr int32
	start2 := make(chan struct{})
	for i, d := range dates {
		wg.Add(1)
		go func(idx int, date string) {
			defer wg.Done()
			<-start2
			_, _, err := timeoff.RequestLeave(ctx, ws, timeoff.RequestLeaveInput{
				Employee:  emp,
				Policy:    policy,
				StartDate: date,
				EndDate:   date,
				Hours:     8,
				Reason:    fmt.Sprintf("overdraft-%d", idx),
				Now:       now,
			})
			if err == nil {
				atomic.AddInt32(&balOK, 1)
			} else if errors.Is(err, timeoff.ErrInsufficientBalance) {
				atomic.AddInt32(&balErr, 1)
			} else {
				t.Errorf("unexpected overdraft race error: %v", err)
			}
		}(i, d)
	}
	close(start2)
	wg.Wait()
	if balOK != 1 || balErr != int32(len(dates)-1) {
		t.Fatalf("overdraft guard failed: ok=%d insufficient=%d (want 1 ok, %d insufficient)", balOK, balErr, len(dates)-1)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	dsn := os.Getenv("RAILGRID_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("RAILGRID_TEST_POSTGRES_URL not set")
	}
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	wsA := db.Workspace("tenant-a")
	wsB := db.Workspace("tenant-b")
	empA := timeoff.EmployeeParams{ObjectName: "a", UID: "uid-a", EmployeeName: "A", EmployeeEmail: "a@example.com", Department: "Eng", StartingHours: 80}
	empB := timeoff.EmployeeParams{ObjectName: "b", UID: "uid-b", EmployeeName: "B", EmployeeEmail: "b@example.com", Department: "Eng", StartingHours: 80}
	pol := timeoff.PolicyParams{Name: "pto", LeaveType: "pto", RequiresApproval: true, Active: true}
	now := mustDate(t, "2027-03-01")

	if _, _, err := timeoff.RequestLeave(ctx, wsA, timeoff.RequestLeaveInput{Employee: empA, Policy: pol, StartDate: "2027-03-08", EndDate: "2027-03-08", Now: now}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := timeoff.RequestLeave(ctx, wsB, timeoff.RequestLeaveInput{Employee: empB, Policy: pol, StartDate: "2027-03-08", EndDate: "2027-03-08", Now: now}); err != nil {
		t.Fatal(err)
	}

	// Verify relrowsecurity AND relforcerowsecurity on both tables inside the workspace's schema.
	var relRLS, relForceRLS bool
	for _, tbl := range []string{"leave_requests", "leave_ledger"} {
		err := wsA.QueryRow(ctx, `
			SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c
			WHERE c.relname = $2 AND c.relnamespace = current_schema()::regnamespace AND $1 = $1
		`, tbl).Scan(&relRLS, &relForceRLS)
		if err != nil {
			t.Fatalf("inspect pg_class for %s: %v", tbl, err)
		}
		if !relRLS || !relForceRLS {
			t.Fatalf("table %s must have RLS enabled and forced: rls=%v force=%v", tbl, relRLS, relForceRLS)
		}
	}

	// Also prove non-superuser isolation directly against Postgres.
	var schemaName string
	if err := wsA.QueryRow(ctx, `SELECT current_schema() WHERE $1 = $1`).Scan(&schemaName); err != nil {
		t.Fatalf("read current_schema: %v", err)
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open admin conn: %v", err)
	}
	defer func() { _ = admin.Close() }()

	role := fmt.Sprintf("rls_reader_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE ROLE %s NOLOGIN NOSUPERUSER NOBYPASSRLS`, role)); err != nil {
		t.Fatalf("create role: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), fmt.Sprintf(`REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA %q FROM %s`, schemaName, role))
		_, _ = admin.ExecContext(context.Background(), fmt.Sprintf(`REVOKE USAGE ON SCHEMA %q FROM %s`, schemaName, role))
		_, _ = admin.ExecContext(context.Background(), fmt.Sprintf(`DROP ROLE IF EXISTS %s`, role))
	})
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`GRANT USAGE ON SCHEMA %q TO %s`, schemaName, role)); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`GRANT SELECT ON %q.leave_requests, %q.leave_ledger TO %s`, schemaName, schemaName, role)); err != nil {
		t.Fatal(err)
	}

	tx, err := admin.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL ROLE %s`, role)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL search_path TO %q`, schemaName)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'tenant-a', true)`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM leave_requests`).Scan(&count); err != nil {
		t.Fatalf("non-superuser SELECT failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected non-superuser RLS to see exactly 1 row for tenant-a, got %d", count)
	}
	var leak int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM leave_requests WHERE workspace = 'tenant-b'`).Scan(&leak); err != nil {
		t.Fatal(err)
	}
	if leak != 0 {
		t.Fatalf("RLS LEAK: tenant-a saw %d rows of tenant-b!", leak)
	}
}
