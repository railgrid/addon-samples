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

package expenses_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/expenses/expenses"
	"github.com/railgrid/addon-samples/addons/expenses/migrations"
)

func testPolicy() *expensesv1alpha1.ExpensePolicy {
	return &expensesv1alpha1.ExpensePolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "standard-travel"},
		Spec: expensesv1alpha1.ExpensePolicySpec{
			DisplayName:              "Standard Travel",
			Categories:               []string{"Travel", "Meals", "Software"},
			MaxItemAmountCents:       50000, // $500.00
			AutoApproveUnderCents:    15000, // $150.00
			ReceiptRequiredOverCents: 2500,  // $25.00
			MonthlyBudgetCents:       200000,
			Currency:                 "USD",
		},
	}
}

func TestMoneyMathAndUtilization(t *testing.T) {
	cases := []struct {
		cents int64
		want  string
	}{
		{0, "0.00"},
		{5, "0.05"},
		{99, "0.99"},
		{12345, "123.45"},
		{-420, "-4.20"},
	}
	for _, tc := range cases {
		if got := expenses.FormatCents(tc.cents); got != tc.want {
			t.Errorf("FormatCents(%d) = %q, want %q", tc.cents, got, tc.want)
		}
	}

	utilCases := []struct {
		spent, budget int64
		want          int32
	}{
		{0, 100000, 0},
		{50000, 0, 0},
		{50000, 200000, 25},
		{1000, 3000, 33},
		{2000, 3000, 67},
		{200000, 200000, 100},
		{350000, 200000, 100},
		{-100, 200000, 0},
	}
	for _, tc := range utilCases {
		if got := expenses.BudgetUtilizationPct(tc.spent, tc.budget); got != tc.want {
			t.Errorf("BudgetUtilizationPct(%d, %d) = %d, want %d", tc.spent, tc.budget, got, tc.want)
		}
	}
}

func TestPolicyEvaluationAndAutoApprove(t *testing.T) {
	p := testPolicy()

	// Compliant item
	if v := expenses.EvaluatePolicy(p, expenses.NewItem{
		Category: "meals", AmountCents: 4250, Currency: "USD", ReceiptRef: "rcpt-1",
	}); v != "" {
		t.Fatalf("expected compliant item, got violation: %s", v)
	}

	// Disallowed category + exceeds max + missing receipt
	v := expenses.EvaluatePolicy(p, expenses.NewItem{
		Category: "Entertainment", AmountCents: 75000, Currency: "USD", ReceiptRef: "",
	})
	for _, want := range []string{"category", "exceeds max", "receipt required"} {
		if !strings.Contains(v, want) {
			t.Errorf("expected violation %q to contain %q", v, want)
		}
	}

	// Auto-approve checks
	if !expenses.CanAutoApprove(p, 15000, 0) {
		t.Error("expected auto-approve when total equals limit and 0 violations")
	}
	if expenses.CanAutoApprove(p, 15001, 0) {
		t.Error("did not expect auto-approve over limit")
	}
	if expenses.CanAutoApprove(p, 5000, 1) {
		t.Error("did not expect auto-approve with violation")
	}
	if expenses.CanAutoApprove(nil, 5000, 0) {
		t.Error("did not expect auto-approve without policy")
	}
}

func TestStateMachineTransitions(t *testing.T) {
	allowed := [][2]string{
		{"draft", "submitted"},
		{"submitted", "approved"},
		{"submitted", "rejected"},
		{"approved", "reimbursed"},
		{"rejected", "draft"},
		{"rejected", "submitted"},
	}
	for _, pair := range allowed {
		if !expenses.ValidTransition(pair[0], pair[1]) {
			t.Errorf("expected %s -> %s to be valid", pair[0], pair[1])
		}
	}
	disallowed := [][2]string{
		{"draft", "approved"},
		{"draft", "reimbursed"},
		{"submitted", "reimbursed"},
		{"approved", "rejected"},
		{"reimbursed", "draft"},
		{"reimbursed", "approved"},
	}
	for _, pair := range disallowed {
		if expenses.ValidTransition(pair[0], pair[1]) {
			t.Errorf("expected %s -> %s to be invalid", pair[0], pair[1])
		}
	}
}

func TestExportItemsCSV(t *testing.T) {
	items := []expenses.Item{
		{
			ID:              "item-1",
			ReportName:      "q4-onsite",
			ReportUID:       "uid-1",
			IncurredOn:      "2026-11-12",
			Merchant:        "Acme, \"Fine\" Dining",
			Category:        "Meals",
			AmountCents:     8950,
			Currency:        "USD",
			Reimbursable:    true,
			ReceiptRef:      "rcpt-101",
			Memo:            "Team dinner",
			PolicyViolation: "",
			CreatedAt:       time.Date(2026, 11, 12, 18, 0, 0, 0, time.UTC),
		},
	}
	csv := expenses.ExportItemsCSV(items)
	if !strings.HasPrefix(csv, "id,report_name,report_uid,") {
		t.Fatalf("unexpected header: %s", csv)
	}
	if !strings.Contains(csv, `"Acme, ""Fine"" Dining"`) {
		t.Fatalf("expected RFC-4180 escaped merchant, got:\n%s", csv)
	}
	if !strings.Contains(csv, "8950,89.50,USD,true") {
		t.Fatalf("expected cents and formatted amount, got:\n%s", csv)
	}
}

func TestCSVFormulaSafetyAndEscapeLike(t *testing.T) {
	items := []expenses.Item{
		{
			ID:         "item-f1",
			ReportName: "rep",
			ReportUID:  "uid",
			IncurredOn: "2026-12-01",
			Merchant:   "=HYPERLINK(\"http://evil\")",
			Category:   "+cmd|' /C calc'!A0",
			Memo:       "  =SUM(A1:A2)",
			ReceiptRef: "@rcpt",
			Currency:   "USD",
			CreatedAt:  time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	csv := expenses.ExportItemsCSV(items)
	for _, want := range []string{`"'=HYPERLINK`, `'+cmd`, `,'  =SUM`, `'@rcpt`} {
		if !strings.Contains(csv, want) {
			t.Errorf("expected formula-safe prefix %q in CSV:\n%s", want, csv)
		}
	}
	if got := expenses.CSVSafeCell("-1+1"); got != "'-1+1" {
		t.Errorf("CSVSafeCell(-1+1) = %q", got)
	}
	if got := expenses.CSVSafeCell("\t=1"); got != "'\t=1" {
		t.Errorf("CSVSafeCell(tab=1) = %q", got)
	}
	if got := expenses.EscapeLike(`a%b_c\d`); got != `a\%b\_c\\d` {
		t.Errorf("EscapeLike = %q", got)
	}
}

func TestComplianceAndAuditPacketMarkdown(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-comp")
	p := testPolicy()

	_, err := expenses.AddItem(ctx, ws, expenses.NewItem{
		ReportUID: "uid-c1", ReportName: "comp-rep", Merchant: "Delta", Category: "Travel",
		AmountCents: 30000, Currency: "USD", IncurredOn: "2026-12-01", ReceiptRef: "RCPT-1", Reimbursable: true,
	}, p)
	if err != nil {
		t.Fatalf("AddItem 1: %v", err)
	}
	_, err = expenses.AddItem(ctx, ws, expenses.NewItem{
		ReportUID: "uid-c1", ReportName: "comp-rep", Merchant: "Fancy Bar", Category: "Entertainment",
		AmountCents: 70000, Currency: "USD", IncurredOn: "2026-12-02", ReceiptRef: "", Reimbursable: true,
	}, p)
	if err != nil {
		t.Fatalf("AddItem 2: %v", err)
	}

	comp, err := expenses.ComputeCompliance(ctx, ws)
	if err != nil {
		t.Fatalf("ComputeCompliance: %v", err)
	}
	if comp.TotalItems != 2 || comp.CompliantItems != 1 || comp.ViolatingItems != 1 || comp.CompliancePct != 50 {
		t.Fatalf("unexpected compliance: %+v", comp)
	}
	if comp.MissingReceiptCount != 1 || comp.OverLimitCount != 1 || comp.DisallowedCategoryCount != 1 {
		t.Fatalf("expected all 3 violation kinds counted, got %+v", comp)
	}

	cats, err := expenses.SpendByCategory(ctx, ws, "")
	if err != nil {
		t.Fatalf("SpendByCategory: %v", err)
	}
	if len(cats) != 2 || cats[0].SharePct != 70 || cats[1].SharePct != 30 || cats[0].ViolationCount != 1 {
		t.Fatalf("unexpected category shares: %+v", cats)
	}

	items, _ := expenses.ListReportItems(ctx, ws, "uid-c1")
	md := expenses.BuildAuditPacketMarkdown(&expensesv1alpha1.ExpenseReport{
		ObjectMeta: metav1.ObjectMeta{Name: "comp-rep", UID: "uid-c1"},
		Spec: expensesv1alpha1.ExpenseReportSpec{
			Title:         "Compliance Audit Test",
			EmployeeEmail: "maya@acme.dev",
			Department:    "Engineering",
			PolicyRef:     "standard-travel",
			State:         expensesv1alpha1.StateSubmitted,
			Currency:      "USD",
		},
	}, p, items, nil)
	for _, want := range []string{"# Expense Audit Packet: Compliance Audit Test", "Policy Compliance Summary", "Fancy Bar", "USD 1000.00"} {
		if !strings.Contains(md, want) {
			t.Errorf("audit packet markdown missing %q:\n%s", want, md)
		}
	}
}

func TestAddItemErrInvalidInput(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ws := db.Workspace("ws-val")
	_, err := expenses.AddItem(t.Context(), ws, expenses.NewItem{
		ReportUID:   "uid-1",
		ReportName:  "r-1",
		Merchant:    "",
		Category:    "Travel",
		AmountCents: 1000,
	}, nil)
	if !errors.Is(err, expenses.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty merchant, got %v", err)
	}
	_, err = expenses.AddItem(t.Context(), ws, expenses.NewItem{
		ReportUID:   "uid-1",
		ReportName:  "r-1",
		Merchant:    "Delta",
		Category:    "Travel",
		AmountCents: 0,
	}, nil)
	if !errors.Is(err, expenses.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for non-positive amount, got %v", err)
	}
}

func TestLedgerCRUDAndWorkspaceIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA, wsB := db.Workspace("ws-alpha"), db.Workspace("ws-beta")
	policy := testPolicy()

	// Insert items in workspace A
	it1, err := expenses.AddItem(ctx, wsA, expenses.NewItem{
		ReportUID: "rep-uid-1", ReportName: "trip-nyc", Merchant: "Delta", Category: "Travel",
		AmountCents: 42000, Currency: "USD", IncurredOn: "2026-12-01", ReceiptRef: "rcpt-delta", Reimbursable: true,
	}, policy)
	if err != nil {
		t.Fatalf("AddItem compliant: %v", err)
	}
	if it1.PolicyViolation != "" {
		t.Fatalf("expected no violation, got %q", it1.PolicyViolation)
	}

	it2, err := expenses.AddItem(ctx, wsA, expenses.NewItem{
		ReportUID: "rep-uid-1", ReportName: "trip-nyc", Merchant: "Steakhouse", Category: "Meals",
		AmountCents: 18500, Currency: "USD", IncurredOn: "2026-12-02", ReceiptRef: "", Reimbursable: false,
	}, policy)
	if err != nil {
		t.Fatalf("AddItem violating: %v", err)
	}
	if !strings.Contains(it2.PolicyViolation, "receipt required") {
		t.Fatalf("expected receipt violation, got %q", it2.PolicyViolation)
	}

	// Insert item in workspace B with same report_uid
	if _, err := expenses.AddItem(ctx, wsB, expenses.NewItem{
		ReportUID: "rep-uid-1", ReportName: "trip-nyc", Merchant: "Private Corp", Category: "Travel",
		AmountCents: 99999, Currency: "USD", IncurredOn: "2026-12-01", ReceiptRef: "rcpt-b", Reimbursable: true,
	}, nil); err != nil {
		t.Fatalf("AddItem wsB: %v", err)
	}

	// Verify DB CHECK (amount_cents > 0) rejects zero/negative inserts directly.
	if _, err := wsA.Exec(ctx, `
		INSERT INTO expense_items (workspace, id, report_uid, report_name, merchant, category, amount_cents, incurred_on)
		VALUES ($1, 'bad-zero', 'rep-uid-1', 'trip-nyc', 'Bad', 'Meals', 0, '2026-12-01'::date)`,
	); err == nil {
		t.Fatal("expected CHECK constraint to reject amount_cents = 0")
	}

	// Totals scoped strictly to wsA
	totals, err := expenses.ComputeReportTotals(ctx, wsA, "rep-uid-1")
	if err != nil {
		t.Fatalf("ComputeReportTotals: %v", err)
	}
	if totals.ItemCount != 2 || totals.TotalCents != 60500 || totals.PolicyViolationCount != 1 || totals.ReimbursableCents != 42000 {
		t.Fatalf("unexpected totals: %+v", totals)
	}

	// Filters
	viols, err := expenses.ListItems(ctx, wsA, expenses.ItemFilter{ViolationsOnly: true})
	if err != nil || len(viols) != 1 || viols[0].ID != it2.ID {
		t.Fatalf("violations filter: %+v, err=%v", viols, err)
	}
	catMeals, err := expenses.ListItems(ctx, wsA, expenses.ItemFilter{Category: "meals"})
	if err != nil || len(catMeals) != 1 || catMeals[0].ID != it2.ID {
		t.Fatalf("category filter: %+v, err=%v", catMeals, err)
	}

	// Cross-workspace delete must not touch wsB
	if _, err := expenses.DeleteItem(ctx, wsB, "rep-uid-1", it1.ID); !errors.Is(err, expenses.ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting wsA item from wsB, got %v", err)
	}

	// Audit log + isolation
	if _, err := expenses.AppendAudit(ctx, wsA, "rep-uid-1", "trip-nyc", "alice@example.com", "created", "Created report", 0); err != nil {
		t.Fatalf("AppendAudit wsA: %v", err)
	}
	if _, err := expenses.AppendAudit(ctx, wsB, "rep-uid-1", "trip-nyc", "mallory@example.com", "created", "Other ws", 0); err != nil {
		t.Fatalf("AppendAudit wsB: %v", err)
	}
	auditA, err := expenses.ListAudit(ctx, wsA, "rep-uid-1", 50)
	if err != nil || len(auditA) != 1 || auditA[0].Actor != "alice@example.com" {
		t.Fatalf("audit isolation failed: %+v, err=%v", auditA, err)
	}

	// Finalizer cleanup deletes both items and audit log rows in wsA only
	if err := expenses.DeleteReportRows(ctx, wsA, "rep-uid-1"); err != nil {
		t.Fatalf("DeleteReportRows: %v", err)
	}
	if remA, err := expenses.ListReportItems(ctx, wsA, "rep-uid-1"); err != nil || len(remA) != 0 {
		t.Fatalf("expected 0 items in wsA after finalizer cleanup, got %d, err=%v", len(remA), err)
	}
	if audA, err := expenses.ListAudit(ctx, wsA, "rep-uid-1", 50); err != nil || len(audA) != 0 {
		t.Fatalf("expected 0 audit rows in wsA after finalizer cleanup, got %d, err=%v", len(audA), err)
	}
	// wsB remains untouched
	if remB, err := expenses.ListReportItems(ctx, wsB, "rep-uid-1"); err != nil || len(remB) != 1 {
		t.Fatalf("expected 1 item intact in wsB, got %d, err=%v", len(remB), err)
	}
	if audB, err := expenses.ListAudit(ctx, wsB, "rep-uid-1", 50); err != nil || len(audB) != 1 {
		t.Fatalf("expected 1 audit row intact in wsB, got %d, err=%v", len(audB), err)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	url := databasetest.URLAs(t, "expenses_rls_user")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	// Open & migrate as the non-superuser role that owns the schema.
	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("database.Open as non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Seed a row through workspace alpha.
	wsA := db.Workspace("ws-alpha")
	if _, err := expenses.AddItem(ctx, wsA, expenses.NewItem{
		ID: "rls-item-1", ReportUID: "rep-1", ReportName: "r1",
		Merchant: "Cloud Co", Category: "Software", AmountCents: 12000,
		Currency: "USD", IncurredOn: "2026-12-05", ReceiptRef: "rcpt-1", Reimbursable: true,
	}, nil); err != nil {
		t.Fatalf("AddItem wsA: %v", err)
	}
	if _, err := expenses.AppendAudit(ctx, wsA, "rep-1", "r1", "alice@example.com", "created", "rls seed", 12000); err != nil {
		t.Fatalf("AppendAudit wsA: %v", err)
	}

	// Open a raw sql.DB connection as the SAME non-superuser role to inspect pg_class, pg_policies, and RLS enforcement.
	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatalf("raw sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	// Verify connected role is NOT superuser and does NOT bypass RLS.
	var bypasses bool
	if err := raw.QueryRowContext(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&bypasses); err != nil {
		t.Fatalf("checking role privileges: %v", err)
	}
	if bypasses {
		t.Fatal("test role unexpectedly has SUPERUSER or BYPASSRLS")
	}

	for _, table := range []string{"expense_items", "expense_audit_log"} {
		var rls, forceRLS bool
		err := raw.QueryRowContext(ctx, `
			SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relname = $1`,
			table,
		).Scan(&rls, &forceRLS)
		if err != nil {
			t.Fatalf("reading pg_class for %s: %v", table, err)
		}
		if !rls || !forceRLS {
			t.Fatalf("table %s: relrowsecurity=%v relforcerowsecurity=%v, want both true", table, rls, forceRLS)
		}

		// Verify a policy with WITH CHECK exists.
		var withCheck sql.NullString
		err = raw.QueryRowContext(ctx, `
			SELECT with_check
			FROM pg_policies
			WHERE schemaname = current_schema() AND tablename = $1
			LIMIT 1`,
			table,
		).Scan(&withCheck)
		if err != nil {
			t.Fatalf("reading pg_policies for %s: %v", table, err)
		}
		if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
			t.Fatalf("table %s: expected non-empty RLS WITH CHECK expression", table)
		}

		// Unscoped SELECT without railgrid.workspace setting must return 0 rows.
		var count int
		if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&count); err != nil {
			t.Fatalf("unscoped SELECT on %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("unscoped SELECT on %s returned %d rows, want 0", table, count)
		}
	}

	// Cross-workspace INSERT via workspace beta handle must be rejected by RLS WITH CHECK.
	_, err = db.Workspace("ws-beta").Exec(ctx, `
		INSERT INTO expense_items (workspace, id, report_uid, report_name, merchant, category, amount_cents, incurred_on)
		VALUES ('ws-alpha', 'cross-ws-evil', 'rep-1', 'r1', 'Evil', 'Meals', 500, '2026-12-05'::date)
		-- $1 referenced to pass workspace handle check
		/* $1 */`,
	)
	if err == nil {
		t.Fatal("expected RLS WITH CHECK to reject cross-workspace INSERT into expense_items")
	}

	// Also verify cross-workspace INSERT into expense_audit_log is rejected.
	_, err = db.Workspace("ws-beta").Exec(ctx, `
		INSERT INTO expense_audit_log (workspace, id, report_uid, report_name, actor, action, detail, amount_cents)
		VALUES ('ws-alpha', 'cross-ws-aud', 'rep-1', 'r1', 'eve', 'forged', 'bad', 0)
		/* $1 */`,
	)
	if err == nil {
		t.Fatal("expected RLS WITH CHECK to reject cross-workspace INSERT into expense_audit_log")
	}
}
