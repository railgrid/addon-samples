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

package assessments_test

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/addon-samples/addons/vendors/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

var refNow = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func TestComputeRiskScoreDeterministic(t *testing.T) {
	// Best posture: public data, not subprocessor, valid SOC2, valid DPA, SSO enabled, 0 findings => 0.
	clean := &vendorsv1alpha1.Vendor{
		ObjectMeta: metav1.ObjectMeta{Name: "clean-saas"},
		Spec: vendorsv1alpha1.VendorSpec{
			DisplayName:        "Clean SaaS",
			DataClassification: "public",
			Subprocessor:       false,
			SOC2ExpiresAt:      "2027-06-30",
			DPASigned:          true,
			DPAExpiresAt:       "2027-06-30",
			SSOEnabled:         true,
		},
	}
	rb := assessments.ComputeRiskScore(clean, nil, refNow)
	if rb.Total != 0 || rb.Tier != "low" || len(rb.Factors) != 0 {
		t.Fatalf("clean vendor should score 0/low, got %+v", rb)
	}

	// Risky vendor: restricted (+25) + subprocessor (+10) + expired SOC2 (+20) + missing DPA (+12) + no SSO (+8) = 75.
	risky := &vendorsv1alpha1.Vendor{
		ObjectMeta: metav1.ObjectMeta{Name: "risky-db"},
		Spec: vendorsv1alpha1.VendorSpec{
			DisplayName:        "Risky DB",
			DataClassification: "restricted",
			Subprocessor:       true,
			SOC2ExpiresAt:      "2026-12-01",
			DPASigned:          false,
			SSOEnabled:         false,
		},
	}
	rb = assessments.ComputeRiskScore(risky, nil, refNow)
	if rb.Total != 75 || rb.Tier != "critical" {
		t.Fatalf("expected 75/critical, got %d/%s (%+v)", rb.Total, rb.Tier, rb.Factors)
	}

	// Add open findings: critical (+15), high (+8), medium (+3), low (+1) => raw 102, clamped 100.
	findings := []assessments.Assessment{
		{Result: "fail", Severity: "critical", RemediationStatus: "open"},
		{Result: "fail", Severity: "high", RemediationStatus: "open"},
		{Result: "fail", Severity: "medium", RemediationStatus: "open"},
		{Result: "fail", Severity: "low", RemediationStatus: "open"},
		// Mitigated finding must not count.
		{Result: "fail", Severity: "critical", RemediationStatus: "mitigated"},
		// Passed control must not count.
		{Result: "pass", Severity: "critical", RemediationStatus: "none"},
	}
	rb = assessments.ComputeRiskScore(risky, findings, refNow)
	if rb.Raw != 102 || rb.Total != 100 || rb.Tier != "critical" {
		t.Fatalf("expected raw=102 total=100 tier=critical, got %+v", rb)
	}

	// Expiring soon (within 45 days): confidential (+15) + soc2 soon (+8) + dpa soon (+5) = 28 (medium).
	soon := &vendorsv1alpha1.Vendor{
		ObjectMeta: metav1.ObjectMeta{Name: "soon-vendor"},
		Spec: vendorsv1alpha1.VendorSpec{
			DisplayName:        "Soon Vendor",
			DataClassification: "confidential",
			SOC2ExpiresAt:      "2027-01-20", // 22 days
			DPASigned:          true,
			DPAExpiresAt:       "2027-02-12", // 45 days (inclusive)
			SSOEnabled:         true,
		},
	}
	rb = assessments.ComputeRiskScore(soon, nil, refNow)
	if rb.Total != 28 || rb.Tier != "medium" {
		t.Fatalf("expected 28/medium, got %d/%s (%+v)", rb.Total, rb.Tier, rb.Factors)
	}
}

func TestComputeComplianceBps(t *testing.T) {
	cases := []struct {
		passed, failed int
		want           int64
	}{
		{0, 0, 0},
		{8, 0, 10000},
		{0, 4, 0},
		{3, 1, 7500},
		{2, 1, 6666},
		{5, 3, 6250},
	}
	for _, tc := range cases {
		if got := assessments.ComputeComplianceBps(tc.passed, tc.failed); got != tc.want {
			t.Errorf("ComputeComplianceBps(%d, %d) = %d, want %d", tc.passed, tc.failed, got, tc.want)
		}
	}
}

func TestExpiryAndWatchlist(t *testing.T) {
	vendors := []vendorsv1alpha1.Vendor{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "alpha"},
			Spec: vendorsv1alpha1.VendorSpec{
				DisplayName:   "Alpha",
				Status:        "active",
				RiskTier:      "high",
				SOC2ExpiresAt: "2027-01-10", // +12 days
				RenewalDate:   "2027-02-12", // +45 days
				AutoRenew:     true,
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "beta"},
			Spec: vendorsv1alpha1.VendorSpec{
				DisplayName:   "Beta",
				Status:        "active",
				RiskTier:      "critical",
				SOC2ExpiresAt: "2026-12-20", // -9 days (expired)
				DPASigned:     true,
				DPAExpiresAt:  "2027-01-05", // +7 days
				RenewalDate:   "2027-06-01", // outside 45d
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "old"},
			Spec: vendorsv1alpha1.VendorSpec{
				DisplayName:   "Old",
				Status:        "deprecated",
				SOC2ExpiresAt: "2026-01-01",
			},
		},
	}

	expBeta := assessments.ComputeExpiryStatus(&vendors[1].Spec, refNow)
	if !expBeta.SOC2Expired || expBeta.SOC2ExpiringSoon || !expBeta.DPAExpiringSoon || expBeta.RenewalSoon {
		t.Fatalf("unexpected expiry for beta: %+v", expBeta)
	}
	wl := assessments.BuildWatchlist(vendors, refNow, 45)
	if len(wl) != 4 {
		t.Fatalf("expected 4 watchlist items (deprecated excluded), got %d: %+v", len(wl), wl)
	}
	if wl[0].VendorName != "beta" || wl[0].Kind != "soc2" || !wl[0].Expired || wl[0].DaysLeft != -9 {
		t.Fatalf("expected expired beta soc2 first, got %+v", wl[0])
	}
	if wl[3].VendorName != "alpha" || wl[3].Kind != "renewal" || !wl[3].AutoRenew || wl[3].DaysLeft != 45 {
		t.Fatalf("expected alpha renewal last, got %+v", wl[3])
	}
}

func TestComputeSpendRollupsExactCents(t *testing.T) {
	vendors := []vendorsv1alpha1.Vendor{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "a"},
			Spec: vendorsv1alpha1.VendorSpec{
				Status:           "active",
				Category:         "infrastructure",
				Department:       "Engineering",
				RiskTier:         "critical",
				AnnualSpendCents: 12000099, // $120,000.99
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "b"},
			Spec: vendorsv1alpha1.VendorSpec{
				Status:           "active",
				Category:         "security",
				Department:       "Security",
				RiskTier:         "high",
				AnnualSpendCents: 3600000, // $36,000.00
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "c"},
			Spec: vendorsv1alpha1.VendorSpec{
				Status:           "active",
				Category:         "infrastructure",
				Department:       "Engineering",
				RiskTier:         "medium",
				AnnualSpendCents: 2400001, // $24,000.01
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "gone"},
			Spec: vendorsv1alpha1.VendorSpec{
				Status:           "deprecated",
				Category:         "other",
				AnnualSpendCents: 9999999,
			},
		},
	}

	s := assessments.ComputeSpendRollups(vendors)
	if s.TotalAnnualSpendCents != 18000100 {
		t.Fatalf("expected 18000100 cents, got %d", s.TotalAnnualSpendCents)
	}
	if s.TotalMonthlySpendCents != 18000100/12 {
		t.Fatalf("expected %d monthly cents, got %d", 18000100/12, s.TotalMonthlySpendCents)
	}
	if len(s.ByCategory) != 2 || s.ByCategory[0].Key != "infrastructure" || s.ByCategory[0].AnnualSpendCents != 14400100 || s.ByCategory[0].VendorCount != 2 {
		t.Fatalf("unexpected category rollups: %+v", s.ByCategory)
	}
	if s.ByCategory[0].ShareBps != int64(14400100)*10000/18000100 {
		t.Fatalf("unexpected shareBps: %+v", s.ByCategory[0])
	}
}

func TestCSVFormulaSanitization(t *testing.T) {
	payloads := []struct{ in, want string }{
		{"=CMD|' /C calc'!A0", "'=CMD|' /C calc'!A0"},
		{"+SUM(A1:A2)", "'+SUM(A1:A2)"},
		{"-1+1", "'-1+1"},
		{"@HYPERLINK(\"http://evil\")", "'@HYPERLINK(\"http://evil\")"},
		{"\t=1+1", "'\t=1+1"},
		{"\r=1+1", "'\r=1+1"},
		{"\n=1+1", "'\n=1+1"},
		{" =1+1", "' =1+1"},
		{"  +SUM(A1)", "'  +SUM(A1)"},
		{"Normal Vendor Inc.", "Normal Vendor Inc."},
		{"", ""},
	}
	for _, tc := range payloads {
		if got := assessments.SanitizeCSVCell(tc.in); got != tc.want {
			t.Errorf("SanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Posture aggregation check
	posture := assessments.ComputeCompliancePosture([]vendorsv1alpha1.Vendor{
		{Spec: vendorsv1alpha1.VendorSpec{Status: "active", SOC2ExpiresAt: "2027-06-01", DPASigned: true, DPAExpiresAt: "2027-06-01", SSOEnabled: true, Subprocessor: true}},
		{Spec: vendorsv1alpha1.VendorSpec{Status: "active", SOC2ExpiresAt: "2027-01-10", DPASigned: false, SSOEnabled: false}},
		{Spec: vendorsv1alpha1.VendorSpec{Status: "deprecated", SOC2ExpiresAt: "2025-01-01"}},
	}, refNow)
	if posture.TotalActive != 2 || posture.SOC2Valid != 1 || posture.SOC2ExpiringSoon != 1 || posture.DPASigned != 1 || posture.DPAMissing != 1 || posture.SSOEnabled != 1 || posture.SSOMissing != 1 || posture.Subprocessors != 1 {
		t.Fatalf("unexpected compliance posture: %+v", posture)
	}

	vendors := []vendorsv1alpha1.Vendor{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "evil-vendor"},
			Spec: vendorsv1alpha1.VendorSpec{
				DisplayName:      "=HYPERLINK(\"http://evil.example\",\"click\")",
				Domain:           "+evil.example",
				Category:         "devtools",
				Department:       "-Finance",
				OwnerEmail:       "@admin",
				Status:           "active",
				RiskTier:         "high",
				AnnualSpendCents: 123456,
			},
		},
	}
	raw, err := assessments.FormatVendorsCSV(vendors, map[string]assessments.RiskBreakdown{
		"evil-vendor": {Total: 67},
	})
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("invalid RFC-4180 CSV: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected header + 1 row, got %d", len(records))
	}
	row := records[1]
	if !strings.HasPrefix(row[1], "'=") || !strings.HasPrefix(row[2], "'+") || !strings.HasPrefix(row[4], "'-") || !strings.HasPrefix(row[5], "'@") {
		t.Fatalf("formula injection payloads not neutralized: %#v", row)
	}
	if row[8] != "67" || row[10] != "123456" || row[11] != "1234.56" {
		t.Fatalf("unexpected score/spend fields: %#v", row)
	}
}

func TestChecklistLifecycleAndConcurrentAdvisoryLock(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	// Concurrently materialize the default checklist 10 times for the same review.
	const workers = 10
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, err := assessments.EnsureDefaultChecklist(ctx, wsA, "rev-uid-1", "acme-onboarding", "ven-uid-1", "acme")
			if err != nil {
				errs <- err
				return
			}
			if len(rows) != 8 {
				errs <- fmt.Errorf("expected 8 controls, got %d", len(rows))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent EnsureDefaultChecklist failed: %v", err)
	}

	// Concurrent updates to distinct controls on the same review must all succeed without losing updates.
	controls := assessments.DefaultControls()
	errs = make(chan error, len(controls))
	for i, tpl := range controls {
		wg.Add(1)
		go func(idx int, code string) {
			defer wg.Done()
			res := "pass"
			note := ""
			due := ""
			if idx == 2 { // ENC-01 (critical)
				res = "fail"
				note = "At-rest encryption unverified"
				due = "2027-01-31"
			} else if idx == 5 { // AVL-01
				res = "na"
			}
			_, _, err := assessments.RecordAssessment(ctx, wsA, "rev-uid-1", "acme-onboarding", "ven-uid-1", "acme", assessments.RecordInput{
				ControlCode: code,
				Result:      res,
				FindingNote: note,
				RemediationDue: due,
				AssessedBy:  "sec-reviewer@example.com",
			})
			if err != nil {
				errs <- err
			}
		}(i, tpl.Code)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent RecordAssessment failed: %v", err)
	}

	summary, err := assessments.SummarizeReview(ctx, wsA, "rev-uid-1")
	if err != nil {
		t.Fatal(err)
	}
	// 6 pass, 1 fail (critical, open), 1 na => 6*10000/7 = 8571 bps.
	if summary.AssessmentCount != 8 || summary.PassedCount != 6 || summary.FailedCount != 1 || summary.NACount != 1 || summary.OpenFindingsCount != 1 || summary.OpenCriticalFailedCount != 1 || summary.ComplianceBps != 8571 {
		t.Fatalf("unexpected summary after concurrent updates: %+v", summary)
	}

	// Workspace B must not see Workspace A's rows.
	rowsB, err := assessments.ListAll(ctx, wsB)
	if err != nil || len(rowsB) != 0 {
		t.Fatalf("workspace isolation breached: %d rows, err=%v", len(rowsB), err)
	}

	// Transition remediation on non-failed control must fail.
	if _, _, err := assessments.UpdateRemediation(ctx, wsA, "rev-uid-1", assessments.RemediationInput{
		ControlCode:       "ACC-01",
		RemediationStatus: "mitigated",
	}); !errors.Is(err, assessments.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput updating remediation on passed control, got %v", err)
	}

	// Mitigate the failed critical control.
	updated, sumAfter, err := assessments.UpdateRemediation(ctx, wsA, "rev-uid-1", assessments.RemediationInput{
		ControlCode:       "ENC-01",
		RemediationStatus: "mitigated",
		FindingNote:       "Verified AES-256 KMS encryption",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.RemediationStatus != "mitigated" || sumAfter.OpenFindingsCount != 0 || sumAfter.OpenCriticalFailedCount != 0 {
		t.Fatalf("expected mitigated & 0 open findings, got %+v / %+v", updated, sumAfter)
	}

	// Seed another review and delete by review, then delete by vendor.
	if _, err := assessments.EnsureDefaultChecklist(ctx, wsA, "rev-uid-2", "acme-annual", "ven-uid-1", "acme"); err != nil {
		t.Fatal(err)
	}
	if err := assessments.DeleteByReview(ctx, wsA, "rev-uid-1"); err != nil {
		t.Fatal(err)
	}
	rem, err := assessments.ListByVendor(ctx, wsA, "ven-uid-1")
	if err != nil || len(rem) != 8 {
		t.Fatalf("expected 8 rows left for ven-uid-1 after deleting rev-uid-1, got %d (%v)", len(rem), err)
	}
	if err := assessments.DeleteByVendor(ctx, wsA, "ven-uid-1"); err != nil {
		t.Fatal(err)
	}
	rem, err = assessments.ListByVendor(ctx, wsA, "ven-uid-1")
	if err != nil || len(rem) != 0 {
		t.Fatalf("expected 0 rows after DeleteByVendor, got %d (%v)", len(rem), err)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	suffixBytes := make([]byte, 4)
	_, _ = rand.Read(suffixBytes)
	roleName := "vendors_rls_" + hex.EncodeToString(suffixBytes)

	// databasetest.URLAs creates a fresh schema owned by a non-superuser role
	// (password == roleName) and drops both when the test completes.
	nonSuperURL := databasetest.URLAs(t, roleName)

	ctx := t.Context()
	db, err := database.Open(ctx, database.Options{
		URL:        nonSuperURL,
		Migrations: migrations.Files(),
	})
	if err != nil {
		t.Fatalf("open db as non-superuser: %v", err)
	}
	defer func() { _ = db.Close() }()

	ws1 := db.Workspace("rls-ws-1")
	ws2 := db.Workspace("rls-ws-2")

	if _, err := assessments.EnsureDefaultChecklist(ctx, ws1, "rev-1", "r1", "ven-1", "v1"); err != nil {
		t.Fatalf("seed ws1: %v", err)
	}
	if _, err := assessments.EnsureDefaultChecklist(ctx, ws2, "rev-2", "r2", "ven-2", "v2"); err != nil {
		t.Fatalf("seed ws2: %v", err)
	}

	// Verify Postgres catalog flags on the schema created by URLAs.
	adminDB, err := sql.Open("postgres", nonSuperURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = adminDB.Close() }()

	var isSuper, bypassRLS, rlsEnabled, rlsForced bool
	if err := adminDB.QueryRow(`SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&isSuper, &bypassRLS); err != nil {
		t.Fatalf("check rolsuper/rolbypassrls: %v", err)
	}
	if isSuper || bypassRLS {
		t.Fatalf("expected non-superuser non-bypassrls role %q, got rolsuper=%v rolbypassrls=%v", roleName, isSuper, bypassRLS)
	}
	if err := adminDB.QueryRow(
		`SELECT c.relrowsecurity, c.relforcerowsecurity
		 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = current_schema() AND c.relname = 'vendor_assessments'`,
	).Scan(&rlsEnabled, &rlsForced); err != nil {
		t.Fatalf("inspect pg_class: %v", err)
	}
	if !rlsEnabled || !rlsForced {
		t.Fatalf("expected RLS enabled & forced on vendor_assessments, got enabled=%v forced=%v", rlsEnabled, rlsForced)
	}

	var policyCount int
	var withCheck sql.NullString
	if err := adminDB.QueryRow(
		`SELECT count(*), max(with_check) FROM pg_policies
		 WHERE schemaname = current_schema() AND tablename = 'vendor_assessments' AND policyname = 'railgrid_workspace'`,
	).Scan(&policyCount, &withCheck); err != nil || policyCount != 1 {
		t.Fatalf("expected railgrid_workspace policy on vendor_assessments, got count=%d err=%v", policyCount, err)
	}
	if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
		t.Fatalf("expected non-empty WITH CHECK expression on railgrid_workspace policy, got %#v", withCheck)
	}

	// Cross-workspace INSERT must be rejected by forced RLS WITH CHECK.
	_, insErr := ws1.Exec(ctx, `INSERT INTO vendor_assessments (
		workspace, id, review_uid, review_name, vendor_uid, vendor_name,
		control_code, domain, question, result, severity, remediation_status
	) VALUES (CASE WHEN $1::text = '' THEN 'rls-ws-1' ELSE 'rls-ws-2' END, 'asmt-rls-spoof', 'rev-spoof', 'rs', 'ven-spoof', 'vs', 'ACC-01', 'access', 'q', 'pending', 'high', 'none')`)
	if insErr == nil {
		t.Fatalf("expected RLS WITH CHECK to reject cross-workspace INSERT from ws1 into rls-ws-2")
	}
	if !strings.Contains(strings.ToLower(insErr.Error()), "row-level security") {
		t.Fatalf("expected row-level security violation on cross-workspace INSERT, got: %v", insErr)
	}

	// Even with a query that references $1 tautologically (without filtering workspace column),
	// forced RLS must strictly hide ws2 rows from ws1!
	rows, err := ws1.Query(ctx, `SELECT vendor_name FROM vendor_assessments WHERE $1::text <> ''`)
	if err != nil {
		t.Fatalf("unscoped query under RLS failed: %v", err)
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		var vn string
		if err := rows.Scan(&vn); err != nil {
			t.Fatal(err)
		}
		if vn != "v1" {
			t.Fatalf("RLS leak! ws1 saw row belonging to vendor %q", vn)
		}
		count++
	}
	if count != 8 {
		t.Fatalf("expected exactly 8 ws1 rows under forced RLS, got %d", count)
	}
}
