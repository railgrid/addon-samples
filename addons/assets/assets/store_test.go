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

package assets_test

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/railgrid/addon-samples/addons/assets/assets"
	"github.com/railgrid/addon-samples/addons/assets/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestBookValueAndDepreciationMath(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)

	// 12 months elapsed out of 36 -> 2/3 remaining.
	got := assets.BookValueCents(360000, "2025-12-29", 36, now)
	if got != 240000 {
		t.Fatalf("12/36 depreciated book value = %d, want 240000", got)
	}
	// Fully depreciated after 40 months on 36-month life.
	if got := assets.BookValueCents(360000, "2023-08-01", 36, now); got != 0 {
		t.Fatalf("fully depreciated book value = %d, want 0", got)
	}
	// Future purchase date -> no depreciation yet.
	if got := assets.BookValueCents(199900, "2027-01-15", 36, now); got != 199900 {
		t.Fatalf("future purchase book value = %d, want 199900", got)
	}
	// 0 depreciation months disables depreciation.
	if got := assets.BookValueCents(500000, "2020-01-01", 0, now); got != 500000 {
		t.Fatalf("disabled depreciation book value = %d, want 500000", got)
	}
	// Huge value (would overflow naive int64 * remainingMonths without big.Int).
	// Exact floor(5e18 * 24 / 36) = floor(1e19 / 3) = 3333333333333333333.
	huge := int64(5_000_000_000_000_000_000)
	if got := assets.BookValueCents(huge, "2025-12-29", 36, now); got != 3_333_333_333_333_333_333 {
		t.Fatalf("huge book value = %d, want 3333333333333333333", got)
	}
	// Monthly depreciation exact floor.
	if got := assets.MonthlyDepreciationCents(360000, 36); got != 10000 {
		t.Fatalf("monthly depreciation = %d, want 10000", got)
	}
	// Annual run-rate.
	if got := assets.AnnualRunRateCents(12500); got != 150000 {
		t.Fatalf("annual run rate = %d, want 150000", got)
	}
	// Seat utilization basis points.
	if got := assets.SeatUtilizationBps(37, 50); got != 7400 {
		t.Fatalf("seat utilization bps = %d, want 7400", got)
	}
	if got := assets.SeatUtilizationBps(5, 0); got != 0 {
		t.Fatalf("zero totalSeats bps = %d, want 0", got)
	}
}

func TestWarrantyAndLicenseAlerts(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	soon, expired, days, has := assets.WarrantyStatus("2027-01-10", now)
	if !has || !soon || expired || days != 12 {
		t.Fatalf("expiring soon: soon=%v expired=%v days=%d has=%v", soon, expired, days, has)
	}
	soon, expired, days, has = assets.WarrantyStatus("2026-12-20", now)
	if !has || soon || !expired || days != -9 {
		t.Fatalf("expired: soon=%v expired=%v days=%d has=%v", soon, expired, days, has)
	}
	soon, expired, days, has = assets.WarrantyStatus("2027-06-01", now)
	if !has || soon || expired || days <= 30 {
		t.Fatalf("healthy warranty: soon=%v expired=%v days=%d has=%v", soon, expired, days, has)
	}
	_, _, _, has = assets.WarrantyStatus("", now)
	if has {
		t.Fatal("empty warranty should have has=false")
	}

	cases := []struct {
		used, total int32
		want        string
	}{
		{11, 10, "oversubscribed"},
		{10, 10, "full"},
		{9, 10, "near_full"},
		{6, 10, "healthy"},
		{3, 10, "underutilized"},
	}
	for _, tc := range cases {
		if got := assets.LicenseAlert(tc.used, tc.total); got != tc.want {
			t.Fatalf("LicenseAlert(%d, %d) = %q, want %q", tc.used, tc.total, got, tc.want)
		}
	}
}

func TestStateTransitionGuards(t *testing.T) {
	if err := assets.CanTransitionState("assigned", "retired", 2, false); err == nil {
		t.Fatal("expected error retiring asset with 2 active seats")
	}
	if err := assets.CanTransitionState("assigned", "retired", 2, true); err != nil {
		t.Fatalf("expected forced retire to pass, got %v", err)
	}
	if err := assets.CanTransitionState("assigned", "in_stock", 1, false); err == nil {
		t.Fatal("expected error marking assigned asset in_stock while seat active")
	}
	if err := assets.CanTransitionState("in_stock", "assigned", 0, false); err == nil {
		t.Fatal("expected error marking in_stock asset assigned with 0 seats")
	}
	if err := assets.CanTransitionState("in_stock", "maintenance", 0, false); err != nil {
		t.Fatalf("in_stock -> maintenance failed: %v", err)
	}
	if err := assets.CanTransitionState("in_stock", "bogus", 0, false); err == nil {
		t.Fatal("expected error for invalid state")
	}
}

func TestCSVExportAndFormulaSanitization(t *testing.T) {
	if got := assets.SanitizeCSVCell("=SUM(A1:A2)"); got != "'=SUM(A1:A2)" {
		t.Fatalf("formula sanitization failed: %q", got)
	}
	if got := assets.SanitizeCSVCell(" +cmd"); got != "' +cmd" {
		t.Fatalf("leading space formula sanitization failed: %q", got)
	}
	out, err := assets.ExportCSV([]assets.ExportRow{{
		Name:               "macbook-pro-16",
		AssetTag:           "AST-2026-0001",
		DisplayName:        "=MacBook \"Pro\", 16\"",
		CategoryRef:        "laptops",
		AssetType:          "hardware",
		State:              "assigned",
		Vendor:             "Apple",
		TotalSeats:         1,
		SeatsUsed:          1,
		UtilizationBps:     10000,
		PurchasePriceCents: 349900,
		BookValueCents:     233266,
		MonthlyCostCents:   0,
		AnnualRunRateCents: 0,
		MaintenanceCount:   2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatalf("invalid RFC-4180 CSV: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("want 2 CSV rows (header + 1), got %d", len(recs))
	}
	if recs[1][2] != "'=MacBook \"Pro\", 16\"" {
		t.Fatalf("unexpected CSV cell: %q", recs[1][2])
	}
	if recs[1][16] != "3499.00" || recs[1][17] != "2332.66" {
		t.Fatalf("unexpected CSV currency formatting: %q %q", recs[1][16], recs[1][17])
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	url := databasetest.URLAs(t, "addon_assets_app")
	ctx := t.Context()
	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Verify both tables have relrowsecurity=true AND relforcerowsecurity=true.
	raw, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	var super bool
	if err := raw.QueryRowContext(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil {
		t.Fatal(err)
	}
	if super {
		t.Fatal("expected non-superuser role without BYPASSRLS")
	}

	for _, tbl := range []string{"asset_assignments", "asset_maintenance"} {
		var rls, force bool
		if err := raw.QueryRowContext(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = current_schema() AND c.relname = $1`, tbl).Scan(&rls, &force); err != nil {
			t.Fatalf("inspect %s RLS: %v", tbl, err)
		}
		if !rls || !force {
			t.Fatalf("table %s must have ENABLE and FORCE ROW LEVEL SECURITY (got rls=%v force=%v)", tbl, rls, force)
		}
	}

	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")
	if _, _, err := assets.Checkout(ctx, wsA, assets.CheckoutInput{
		AssetUID: "uid-shared", AssetName: "figma", AssigneeName: "Alice Alpha", SeatCount: 1,
	}, 5); err != nil {
		t.Fatal(err)
	}
	if _, _, err := assets.LogMaintenance(ctx, wsA, assets.MaintenanceInput{
		AssetUID: "uid-shared", AssetName: "figma", Kind: "renewal", Summary: "Alpha annual renewal", CostCents: 10000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := assets.Checkout(ctx, wsB, assets.CheckoutInput{
		AssetUID: "uid-shared", AssetName: "figma", AssigneeName: "Bob Beta", SeatCount: 2,
	}, 5); err != nil {
		t.Fatal(err)
	}

	// Workspace A must only see Alice's assignment and Alpha's maintenance.
	asgsA, err := assets.ListAssignments(ctx, wsA, "uid-shared")
	if err != nil || len(asgsA) != 1 || asgsA[0].AssigneeName != "Alice Alpha" {
		t.Fatalf("wsA assignments leak: %+v err=%v", asgsA, err)
	}
	mntA, err := assets.ListMaintenance(ctx, wsA, "uid-shared")
	if err != nil || len(mntA) != 1 {
		t.Fatalf("wsA maintenance leak: %+v err=%v", mntA, err)
	}

	// Workspace B must only see Bob's assignment and 0 maintenance rows.
	asgsB, err := assets.ListAssignments(ctx, wsB, "uid-shared")
	if err != nil || len(asgsB) != 1 || asgsB[0].AssigneeName != "Bob Beta" {
		t.Fatalf("wsB assignments leak: %+v err=%v", asgsB, err)
	}
	mntB, err := assets.ListMaintenance(ctx, wsB, "uid-shared")
	if err != nil || len(mntB) != 0 {
		t.Fatalf("wsB maintenance leak: %+v err=%v", mntB, err)
	}

	// Raw query with NO workspace setting must see 0 rows due to FORCE RLS.
	var rawCount int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_assignments`).Scan(&rawCount); err != nil {
		t.Fatal(err)
	}
	if rawCount != 0 {
		t.Fatalf("FORCE RLS failed: unscoped raw connection saw %d rows, want 0", rawCount)
	}
}

func TestConcurrentCheckoutSeatCapacityGuard(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ws := db.Workspace("ws-concurrency")
	ctx := t.Context()

	const totalSeats int32 = 3
	const contenders = 10

	var wg sync.WaitGroup
	var succeeded atomic.Int32
	var rejected atomic.Int32
	start := make(chan struct{})

	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, _, err := assets.Checkout(context.Background(), ws, assets.CheckoutInput{
				AssetUID:     "uid-saas-seat-pool",
				AssetName:    "github-enterprise",
				AssigneeName: "Engineer",
				SeatCount:    1,
			}, totalSeats)
			if err == nil {
				succeeded.Add(1)
			} else if errors.Is(err, assets.ErrSeatCapacityExceeded) {
				rejected.Add(1)
			} else {
				t.Errorf("goroutine %d unexpected error: %v", idx, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if succeeded.Load() != totalSeats || rejected.Load() != contenders-totalSeats {
		t.Fatalf("concurrent seat guard failed: succeeded=%d rejected=%d (want %d and %d)",
			succeeded.Load(), rejected.Load(), totalSeats, contenders-totalSeats)
	}

	counts, err := assets.GetAssetCounts(ctx, ws, "uid-saas-seat-pool")
	if err != nil {
		t.Fatal(err)
	}
	if counts.SeatsUsed != totalSeats || counts.AssignmentCount != totalSeats {
		t.Fatalf("post-race counts = %+v, want seatsUsed=%d assignmentCount=%d", counts, totalSeats, totalSeats)
	}
}

func TestCheckoutCheckinMaintenanceAndDeleteLifecycle(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ws := db.Workspace("ws-life")
	ctx := t.Context()
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)

	// 1-seat hardware checkout succeeds, second fails.
	a1, counts, err := assets.Checkout(ctx, ws, assets.CheckoutInput{
		AssetUID: "uid-mbp-1", AssetName: "mbp-1", AssigneeName: "Elena", AssigneeEmail: "elena@acme.test", SeatCount: 1, Now: now,
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if counts.SeatsUsed != 1 || counts.PrimaryAssignee != "elena@acme.test" {
		t.Fatalf("unexpected counts after checkout: %+v", counts)
	}
	if _, _, err := assets.Checkout(ctx, ws, assets.CheckoutInput{
		AssetUID: "uid-mbp-1", AssetName: "mbp-1", AssigneeName: "Marcus", SeatCount: 1, Now: now,
	}, 1); !errors.Is(err, assets.ErrSeatCapacityExceeded) {
		t.Fatalf("expected ErrSeatCapacityExceeded, got %v", err)
	}

	// Log maintenance.
	nextDue := now.AddDate(0, 6, 0)
	if _, counts, err := assets.LogMaintenance(ctx, ws, assets.MaintenanceInput{
		AssetUID: "uid-mbp-1", AssetName: "mbp-1", Kind: "inspection", Summary: "Annual battery check", CostCents: 4500, PerformedBy: "IT", PerformedAt: &now, NextDueAt: &nextDue,
	}); err != nil || counts.MaintenanceCount != 1 {
		t.Fatalf("LogMaintenance failed: counts=%+v err=%v", counts, err)
	}

	// Check-in frees seat.
	ret, counts, err := assets.Checkin(ctx, ws, assets.CheckinInput{
		AssetUID: "uid-mbp-1", AssignmentID: a1.ID, Note: "Returned clean", Now: now.Add(time.Hour),
	})
	if err != nil || ret.Status != "returned" || counts.SeatsUsed != 0 {
		t.Fatalf("Checkin failed: ret=%+v counts=%+v err=%v", ret, counts, err)
	}

	// DeleteAssetData removes both ledger tables cleanly.
	if err := assets.DeleteAssetData(ctx, ws, "uid-mbp-1"); err != nil {
		t.Fatal(err)
	}
	asgs, err := assets.ListAssignments(ctx, ws, "uid-mbp-1")
	if err != nil || len(asgs) != 0 {
		t.Fatalf("expected 0 assignments after delete, got %d (%v)", len(asgs), err)
	}
	mnts, err := assets.ListMaintenance(ctx, ws, "uid-mbp-1")
	if err != nil || len(mnts) != 0 {
		t.Fatalf("expected 0 maintenance rows after delete, got %d (%v)", len(mnts), err)
	}
}
