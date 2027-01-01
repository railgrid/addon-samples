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

package invoicing_test

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/addon-samples/addons/invoicing/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestExactIntegerCentsTotalsAndRounding(t *testing.T) {
	lines := []invoicing.LineItem{
		{Quantity: 3, UnitPriceCents: 1005, AmountCents: 3015},   // $30.15
		{Quantity: 1, UnitPriceCents: 9999, AmountCents: 9999},   // $99.99
		{Quantity: 2, UnitPriceCents: 50000, AmountCents: 100000}, // $1,000.00
	}
	// Subtotal = 113014 cents ($1,130.14)
	// Tax @ 825 bps (8.25%): (113014 * 825 + 5000) / 10000 = 93241550 / 10000 = 9324 cents ($93.24)
	payments := []invoicing.Payment{
		{AmountCents: 50000},
		{AmountCents: 12338},
	}
	totals := invoicing.ComputeTotals(lines, 825, payments)
	if totals.LineItemCount != 3 {
		t.Fatalf("lineItemCount = %d, want 3", totals.LineItemCount)
	}
	if totals.SubtotalCents != 113014 {
		t.Fatalf("subtotalCents = %d, want 113014", totals.SubtotalCents)
	}
	if totals.TaxCents != 9324 {
		t.Fatalf("taxCents = %d, want 9324", totals.TaxCents)
	}
	if totals.TotalCents != 122338 {
		t.Fatalf("totalCents = %d, want 122338", totals.TotalCents)
	}
	if totals.PaidCents != 62338 {
		t.Fatalf("paidCents = %d, want 62338", totals.PaidCents)
	}
	if totals.BalanceDueCents != 60000 {
		t.Fatalf("balanceDueCents = %d, want 60000", totals.BalanceDueCents)
	}

	// Half-up rounding boundary: 100 cents * 50 bps = 5000 -> +5000 / 10000 = 1 cent.
	if got := invoicing.TaxCents(100, 50); got != 1 {
		t.Fatalf("half-up boundary TaxCents(100, 50) = %d, want 1", got)
	}
	// Just below half-up: 99 cents * 50 bps = 4950 -> +5000 = 9950 / 10000 = 0 cents.
	if got := invoicing.TaxCents(99, 50); got != 0 {
		t.Fatalf("TaxCents(99, 50) = %d, want 0", got)
	}
	// Balance clamped at 0 if payments ever exceed total.
	over := invoicing.ComputeTotals(lines, 0, []invoicing.Payment{{AmountCents: 999999}})
	if over.BalanceDueCents != 0 {
		t.Fatalf("balanceDueCents = %d, want 0", over.BalanceDueCents)
	}
	// Large value tax calculation avoids int64 overflow.
	if got := invoicing.TaxCents(1_000_000_000_000_00, 825); got != 82_500_000_000_00 {
		t.Fatalf("large TaxCents = %d, want 8250000000000", got)
	}
	if invoicing.FormatCents(123456) != "1234.56" || invoicing.FormatCents(-5) != "-0.05" || invoicing.FormatCents(0) != "0.00" {
		t.Fatalf("unexpected FormatCents output")
	}
}

func TestStateGuardsAndOverpayment(t *testing.T) {
	if err := invoicing.ValidateEditLines(invv1alpha1.InvoiceStateDraft); err != nil {
		t.Fatalf("draft should allow line edits: %v", err)
	}
	if err := invoicing.ValidateEditLines(invv1alpha1.InvoiceStateIssued); !errors.Is(err, invoicing.ErrInvalidState) {
		t.Fatalf("issued must reject line edits, got %v", err)
	}

	if err := invoicing.ValidateIssue(invv1alpha1.InvoiceStateDraft, 0); !errors.Is(err, invoicing.ErrNoLineItems) {
		t.Fatalf("issue with 0 lines must fail, got %v", err)
	}
	if err := invoicing.ValidateIssue(invv1alpha1.InvoiceStateDraft, 1); err != nil {
		t.Fatalf("issue with 1 line should succeed: %v", err)
	}
	if err := invoicing.ValidateIssue(invv1alpha1.InvoiceStatePaid, 2); !errors.Is(err, invoicing.ErrInvalidState) {
		t.Fatalf("issue on paid must fail, got %v", err)
	}

	if err := invoicing.ValidateRecordPayment(invv1alpha1.InvoiceStateDraft, 100, 100, "ach"); !errors.Is(err, invoicing.ErrInvalidState) {
		t.Fatalf("payment on draft must fail, got %v", err)
	}
	if err := invoicing.ValidateRecordPayment(invv1alpha1.InvoiceStateIssued, 101, 100, "ach"); !errors.Is(err, invoicing.ErrOverpayment) {
		t.Fatalf("overpayment must fail, got %v", err)
	}
	if err := invoicing.ValidateRecordPayment(invv1alpha1.InvoiceStateIssued, 0, 100, "ach"); !errors.Is(err, invoicing.ErrInvalidAmount) {
		t.Fatalf("zero payment must fail, got %v", err)
	}
	if err := invoicing.ValidateRecordPayment(invv1alpha1.InvoiceStateIssued, 50, 100, "crypto"); !errors.Is(err, invoicing.ErrInvalidMethod) {
		t.Fatalf("invalid method must fail, got %v", err)
	}
	if err := invoicing.ValidateRecordPayment(invv1alpha1.InvoiceStatePartiallyPaid, 50, 50, "wire"); err != nil {
		t.Fatalf("exact settlement should succeed: %v", err)
	}
	if got := invoicing.NextStateAfterPayment(100, 40); got != invv1alpha1.InvoiceStatePartiallyPaid {
		t.Fatalf("got %s, want partially_paid", got)
	}
	if got := invoicing.NextStateAfterPayment(100, 100); got != invv1alpha1.InvoiceStatePaid {
		t.Fatalf("got %s, want paid", got)
	}

	if err := invoicing.ValidateVoid(invv1alpha1.InvoiceStateIssued, "   "); !errors.Is(err, invoicing.ErrMissingReason) {
		t.Fatalf("void without reason must fail, got %v", err)
	}
	if err := invoicing.ValidateVoid(invv1alpha1.InvoiceStatePaid, "mistake"); !errors.Is(err, invoicing.ErrInvalidState) {
		t.Fatalf("void on paid must fail, got %v", err)
	}
	if err := invoicing.ValidateVoid(invv1alpha1.InvoiceStateIssued, "duplicate billing"); err != nil {
		t.Fatalf("void on issued with reason should succeed: %v", err)
	}
}

func TestAgingBuckets(t *testing.T) {
	now := time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)
	cases := []struct {
		name    string
		dueAt   string
		balance int64
		state   invv1alpha1.InvoiceState
		wantB   invoicing.AgingBucket
		wantD   int
	}{
		{"draft never overdue", "2026-01-01", 5000, invv1alpha1.InvoiceStateDraft, invoicing.BucketCurrent, 0},
		{"paid never overdue", "2026-01-01", 5000, invv1alpha1.InvoiceStatePaid, invoicing.BucketCurrent, 0},
		{"zero balance current", "2026-01-01", 0, invv1alpha1.InvoiceStateIssued, invoicing.BucketCurrent, 0},
		{"due today current", "2026-06-15", 1000, invv1alpha1.InvoiceStateIssued, invoicing.BucketCurrent, 0},
		{"future due current", "2026-07-01", 1000, invv1alpha1.InvoiceStateIssued, invoicing.BucketCurrent, 0},
		{"1 day past due", "2026-06-14", 1000, invv1alpha1.InvoiceStateIssued, invoicing.Bucket1To30, 1},
		{"30 days past due", "2026-05-16", 1000, invv1alpha1.InvoiceStatePartiallyPaid, invoicing.Bucket1To30, 30},
		{"31 days past due", "2026-05-15", 1000, invv1alpha1.InvoiceStateIssued, invoicing.Bucket31To60, 31},
		{"60 days past due", "2026-04-16", 1000, invv1alpha1.InvoiceStateIssued, invoicing.Bucket31To60, 60},
		{"61 days past due", "2026-04-15", 1000, invv1alpha1.InvoiceStateIssued, invoicing.Bucket61To90, 61},
		{"90 days past due", "2026-03-17", 1000, invv1alpha1.InvoiceStateIssued, invoicing.Bucket61To90, 90},
		{"91 days past due", "2026-03-16", 1000, invv1alpha1.InvoiceStateIssued, invoicing.Bucket90Plus, 91},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := invoicing.ClassifyAging(tc.dueAt, tc.balance, tc.state, now); got != tc.wantB {
				t.Fatalf("bucket = %s, want %s", got, tc.wantB)
			}
			if got := invoicing.DaysPastDue(tc.dueAt, tc.balance, tc.state, now); got != tc.wantD {
				t.Fatalf("daysPastDue = %d, want %d", got, tc.wantD)
			}
		})
	}
}

func TestCSVExportRFC4180(t *testing.T) {
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	inv := invv1alpha1.Invoice{
		ObjectMeta: metav1.ObjectMeta{Name: "inv-2026-0001"},
		Spec: invv1alpha1.InvoiceSpec{
			InvoiceNumber: "INV-2026-0001",
			CustomerRef:   "acme-corp",
			Currency:      "USD",
			State:         invv1alpha1.InvoiceStatePartiallyPaid,
			IssuedAt:      "2026-05-01",
			DueAt:         "2026-05-31",
		},
		Status: invv1alpha1.InvoiceStatus{
			SubtotalCents:   100000,
			TaxCents:        8250,
			TotalCents:      108250,
			PaidCents:       50000,
			BalanceDueCents: 58250,
		},
	}
	rows := invoicing.BuildCSVRows([]invv1alpha1.Invoice{inv}, map[string]string{"acme-corp": `Acme "Global", Inc.`}, now)
	out, err := invoicing.FormatInvoicesCSV(rows)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\r\n") {
		t.Fatalf("expected CRLF line endings per RFC 4180")
	}
	parsed, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatalf("CSV failed to parse: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("expected 2 CSV rows, got %d", len(parsed))
	}
	if parsed[1][3] != `Acme "Global", Inc.` {
		t.Fatalf("escaped customer name mismatch: %q", parsed[1][3])
	}
	if parsed[1][8] != "15" || parsed[1][9] != "1_30" || parsed[1][14] != "582.50" || parsed[1][19] != "58250" {
		t.Fatalf("unexpected CSV fields: %+v", parsed[1])
	}

	// Formula-injection safety: every dangerous prefix must be neutralized with leading quote.
	for _, bad := range []string{"=SUM(A1)", "+cmd|' /C calc'!A0", "-1+1", "@SUM(1+1)", "\t=1", "\r=1", "\n=1", "   =1+1"} {
		safe := invoicing.SanitizeCSVCell(bad)
		if !strings.HasPrefix(safe, "'") {
			t.Fatalf("SanitizeCSVCell(%q) = %q, want leading single quote", bad, safe)
		}
	}
	if got := invoicing.SanitizeCSVCell("Northwind Supply, Inc."); got != "Northwind Supply, Inc." {
		t.Fatalf("unexpected sanitization for normal string: %q", got)
	}
}

func TestPostgresCRUDIsolationAndFinalizerCleanup(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws1 := db.Workspace("ws-alpha")
	ws2 := db.Workspace("ws-beta")

	li1, err := invoicing.AddLineItem(ctx, ws1, invoicing.LineItem{
		InvoiceUID:     "uid-inv-1",
		InvoiceName:    "inv-1",
		Description:    "Wholesale widget crate",
		Quantity:       4,
		UnitPriceCents: 25000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if li1.AmountCents != 100000 || li1.SortOrder != 1 {
		t.Fatalf("unexpected line item: %+v", li1)
	}
	li2, err := invoicing.AddLineItem(ctx, ws1, invoicing.LineItem{
		InvoiceUID:     "uid-inv-1",
		InvoiceName:    "inv-1",
		Description:    "Freight & palletization",
		Quantity:       1,
		UnitPriceCents: 15000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if li2.SortOrder != 2 {
		t.Fatalf("expected sort_order 2, got %d", li2.SortOrder)
	}

	// Same UID in another workspace must stay completely isolated.
	if _, err := invoicing.AddLineItem(ctx, ws2, invoicing.LineItem{
		InvoiceUID:     "uid-inv-1",
		InvoiceName:    "inv-1",
		Description:    "Tenant B private item",
		Quantity:       1,
		UnitPriceCents: 99900,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := invoicing.RecordPayment(ctx, ws1, invoicing.Payment{
		InvoiceUID:  "uid-inv-1",
		InvoiceName: "inv-1",
		AmountCents: 40000,
		Method:      "ach",
		Reference:   "ACH-1001",
		RecordedBy:  "alice",
	}); err != nil {
		t.Fatal(err)
	}

	lines, payments, totals, err := invoicing.LoadInvoiceTotals(ctx, ws1, "uid-inv-1", 825)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || len(payments) != 1 {
		t.Fatalf("ws1 counts = %d lines, %d payments; want 2, 1", len(lines), len(payments))
	}
	if totals.SubtotalCents != 115000 || totals.TaxCents != 9488 || totals.TotalCents != 124488 || totals.BalanceDueCents != 84488 {
		t.Fatalf("unexpected totals: %+v", totals)
	}

	// ws2 cannot delete ws1's line item.
	if err := invoicing.DeleteLineItem(ctx, ws2, "uid-inv-1", li1.ID); !errors.Is(err, invoicing.ErrNotFound) {
		t.Fatalf("cross-workspace delete must return ErrNotFound, got %v", err)
	}

	// ws1 can delete its own line item.
	if err := invoicing.DeleteLineItem(ctx, ws1, "uid-inv-1", li2.ID); err != nil {
		t.Fatal(err)
	}

	// Finalizer cleanup deletes all rows for uid-inv-1 in ws1 only.
	if err := invoicing.DeleteInvoiceRows(ctx, ws1, "uid-inv-1"); err != nil {
		t.Fatal(err)
	}
	lines1, payments1, _, err := invoicing.LoadInvoiceTotals(ctx, ws1, "uid-inv-1", 0)
	if err != nil || len(lines1) != 0 || len(payments1) != 0 {
		t.Fatalf("expected ws1 rows deleted, got %d lines, %d payments, err=%v", len(lines1), len(payments1), err)
	}
	lines2, _, _, err := invoicing.LoadInvoiceTotals(ctx, ws2, "uid-inv-1", 0)
	if err != nil || len(lines2) != 1 || lines2[0].Description != "Tenant B private item" {
		t.Fatalf("ws2 rows should be untouched: %+v, err=%v", lines2, err)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	roleURL := databasetest.URLAs(t, "inv_app")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: roleURL, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("opening non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Seed a row through the SDK for ws-one.
	wsOne := db.Workspace("ws-one")
	if _, err := invoicing.AddLineItem(ctx, wsOne, invoicing.LineItem{
		InvoiceUID:     "uid-rls",
		InvoiceName:    "inv-rls",
		Description:    "RLS protected line",
		Quantity:       1,
		UnitPriceCents: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := invoicing.RecordPayment(ctx, wsOne, invoicing.Payment{
		InvoiceUID:  "uid-rls",
		InvoiceName: "inv-rls",
		AmountCents: 500,
		Method:      "wire",
		Reference:   "WIRE-1",
	}); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("postgres", roleURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	// Confirm the role is NOT a superuser and does NOT bypass RLS.
	var bypass bool
	if err := raw.QueryRowContext(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&bypass); err != nil {
		t.Fatal(err)
	}
	if bypass {
		t.Fatalf("test role unexpectedly bypasses RLS")
	}

	for _, table := range []string{"invoice_line_items", "invoice_payments"} {
		// 1. relrowsecurity = true AND relforcerowsecurity = true.
		var rls, force bool
		if err := raw.QueryRowContext(ctx, `
			SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relname = $1`, table).Scan(&rls, &force); err != nil {
			t.Fatalf("checking pg_class for %s: %v", table, err)
		}
		if !rls || !force {
			t.Fatalf("%s: relrowsecurity=%v relforcerowsecurity=%v; want true, true", table, rls, force)
		}

		// 2. Policy WITH CHECK is non-empty.
		var withCheck sql.NullString
		if err := raw.QueryRowContext(ctx, `
			SELECT with_check
			FROM pg_policies
			WHERE schemaname = current_schema() AND tablename = $1 AND policyname = 'railgrid_workspace'`, table).Scan(&withCheck); err != nil {
			t.Fatalf("checking pg_policies for %s: %v", table, err)
		}
		if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
			t.Fatalf("%s: expected non-empty WITH CHECK policy", table)
		}

		// 3. Unscoped SELECT returns 0 rows.
		var count int
		if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
			t.Fatalf("unscoped SELECT on %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s: unscoped SELECT returned %d rows, want 0", table, count)
		}
	}

	// 4. Cross-workspace INSERT rejected by WITH CHECK.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-one', true)`); err != nil {
		t.Fatal(err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO invoice_line_items (workspace, id, invoice_uid, invoice_name, description, quantity, unit_price_cents, amount_cents, sort_order)
		VALUES ('ws-two', 'li_bad', 'uid-bad', 'inv-bad', 'Spoofed', 1, 100, 100, 1)`)
	if err == nil {
		t.Fatalf("expected cross-workspace INSERT into invoice_line_items to be rejected by RLS WITH CHECK")
	}
	_ = tx.Rollback()

	tx2, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback() }()
	if _, err := tx2.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-one', true)`); err != nil {
		t.Fatal(err)
	}
	_, err = tx2.ExecContext(ctx, `
		INSERT INTO invoice_payments (workspace, id, invoice_uid, invoice_name, amount_cents, method, reference, note, recorded_by)
		VALUES ('ws-two', 'pay_bad', 'uid-bad', 'inv-bad', 100, 'ach', 'REF', '', 'mallory')`)
	if err == nil {
		t.Fatalf("expected cross-workspace INSERT into invoice_payments to be rejected by RLS WITH CHECK")
	}
}
