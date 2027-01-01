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

package experiments_test

import (
	"database/sql"
	"fmt"
	"math"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/experiments"
	"github.com/railgrid/addon-samples/addons/experiments/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func twoArmVariants() []experimentsv1alpha1.VariantSpec {
	return []experimentsv1alpha1.VariantSpec{
		{Key: "control", Name: "Control", Weight: 50, IsControl: true},
		{Key: "treatment", Name: "Treatment", Weight: 50},
	}
}

func testExperiment(name, uid string) *experimentsv1alpha1.Experiment {
	return &experimentsv1alpha1.Experiment{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			UID:  types.UID(uid),
		},
		Spec: experimentsv1alpha1.ExperimentSpec{
			DisplayName:          name,
			PrimaryMetricRef:     "checkout-conversion",
			State:                experimentsv1alpha1.StateRunning,
			HashSalt:             "salt-2026",
			TrafficAllocationPct: 100,
			ConfidenceLevel:      0.95,
			Variants:             twoArmVariants(),
		},
	}
}

func TestAssignVariantDeterminismAndUniformity(t *testing.T) {
	variants := twoArmVariants()

	// Determinism: repeated calls always return the exact same bucket and variant.
	first := experiments.AssignVariant("salt-a", "checkout-flow", "user-42", 100, variants)
	for i := 0; i < 20; i++ {
		again := experiments.AssignVariant("salt-a", "checkout-flow", "user-42", 100, variants)
		if again != first {
			t.Fatalf("non-deterministic assignment: got %+v, want %+v", again, first)
		}
	}
	if first.Bucket < 0 || first.Bucket >= 10000 || !first.InExperiment {
		t.Fatalf("unexpected assignment: %+v", first)
	}

	// Uniformity across 20,000 subjects: both bucket allocation and variant split
	// should be well within chi-squared sanity bounds.
	const total = 20000
	counts := map[string]int64{}
	in50 := 0
	for i := 0; i < total; i++ {
		subj := fmt.Sprintf("subj-%d", i)
		r := experiments.AssignVariant("uniform-salt", "exp-1", subj, 100, variants)
		if !r.InExperiment {
			t.Fatalf("expected subject %s in experiment at 100%% allocation", subj)
		}
		counts[r.VariantKey]++
		r50 := experiments.AssignVariant("uniform-salt", "exp-1", subj, 50, variants)
		if r50.InExperiment {
			in50++
		}
	}
	srm, chiSq, pVal := experiments.CheckSRM([]int64{counts["control"], counts["treatment"]}, []int{50, 50})
	if srm {
		t.Fatalf("SHA-256 bucketing showed SRM! counts=%v chiSq=%.4f p=%.6f", counts, chiSq, pVal)
	}
	allocRatio := float64(in50) / float64(total)
	if math.Abs(allocRatio-0.5) > 0.025 {
		t.Fatalf("50%% traffic allocation deviated: got %.4f (%d/%d)", allocRatio, in50, total)
	}

	// Zero allocation excludes everyone.
	excluded := experiments.AssignVariant("salt", "exp", "u1", 0, variants)
	if excluded.InExperiment || excluded.VariantKey != "" {
		t.Fatalf("expected excluded at 0%% allocation, got %+v", excluded)
	}
}

func TestComputeVariantStats(t *testing.T) {
	// Textbook case: control 100/1000 (10.0%), treatment 135/1000 (13.5%).
	// Pooled p = 235/2000 = 0.1175
	// SE = sqrt(0.1175 * 0.8825 * 2 / 1000) = 0.014401...
	// z = 0.035 / 0.014401 = 2.4304...
	// two-sided p = 0.01508...
	s := experiments.ComputeVariantStats(1000, 100, 1000, 135, 0.95)
	if math.Abs(s.ControlRatePct-10.0) > 1e-9 {
		t.Fatalf("controlRatePct = %.6f, want 10.0", s.ControlRatePct)
	}
	if math.Abs(s.TreatRatePct-13.5) > 1e-9 {
		t.Fatalf("treatRatePct = %.6f, want 13.5", s.TreatRatePct)
	}
	if math.Abs(s.RelativeLiftPct-35.0) > 1e-9 {
		t.Fatalf("relativeLiftPct = %.6f, want 35.0 (no double *100!)", s.RelativeLiftPct)
	}
	if math.Abs(s.ZScore-2.4304) > 0.002 {
		t.Fatalf("zScore = %.6f, want ~2.4304", s.ZScore)
	}
	if math.Abs(s.PValue-0.0151) > 0.001 {
		t.Fatalf("pValue = %.6f, want ~0.0151", s.PValue)
	}
	if !s.Significant {
		t.Fatalf("expected significant at 95%% confidence, p=%.6f", s.PValue)
	}
	if s.CILow <= 0 || s.CIHigh <= s.AbsoluteLift || s.CILow >= s.AbsoluteLift {
		t.Fatalf("unexpected 95%% CI bounds: [%f, %f] around %f", s.CILow, s.CIHigh, s.AbsoluteLift)
	}
	if experiments.FormatLiftPct(s.RelativeLiftPct) != "+35.0%" {
		t.Fatalf("FormatLiftPct = %q, want +35.0%%", experiments.FormatLiftPct(s.RelativeLiftPct))
	}

	// Same case at 99% confidence (alpha=0.01) must NOT be significant since p ~ 0.0151.
	s99 := experiments.ComputeVariantStats(1000, 100, 1000, 135, 0.99)
	if s99.Significant {
		t.Fatalf("expected NOT significant at 99%% confidence, p=%.6f", s99.PValue)
	}

	// Edge cases: zero exposures.
	zero := experiments.ComputeVariantStats(0, 0, 100, 10, 0.95)
	if zero.Significant || zero.PValue != 1 {
		t.Fatalf("unexpected zero-exposure stats: %+v", zero)
	}

	// Edge case: identical rates.
	eq := experiments.ComputeVariantStats(500, 50, 500, 50, 0.95)
	if eq.Significant || math.Abs(eq.ZScore) > 1e-9 || math.Abs(eq.PValue-1) > 1e-9 {
		t.Fatalf("unexpected equal-rate stats: %+v", eq)
	}

	// Verify ciLower/ciUpper and observedPower fields.
	if s.CILower != s.RelativeCILowPct || s.CIUpper != s.RelativeCIHighPct {
		t.Fatalf("ciLower/ciUpper mismatch: [%f,%f] vs [%f,%f]", s.CILower, s.CIUpper, s.RelativeCILowPct, s.RelativeCIHighPct)
	}
	if s.ObservedPower <= 0.5 || s.ObservedPower >= 1.0 {
		t.Fatalf("expected observedPower in (0.5, 1.0), got %.4f", s.ObservedPower)
	}
}

func TestComputeSampleSizeAndMetricOutcome(t *testing.T) {
	// Baseline 10%, MDE +10% relative (10% -> 11%), 95% confidence, 80% power, 2 variants.
	// Textbook n per arm ~ 14,744..14,760.
	est := experiments.ComputeSampleSize(0.10, 10, 0.95, 0.80, 2, 5000, 100)
	if est.RequiredPerVariant < 14000 || est.RequiredPerVariant > 15500 {
		t.Fatalf("unexpected requiredPerVariant: %d (want ~14750)", est.RequiredPerVariant)
	}
	if est.TotalRequired != est.RequiredPerVariant*2 {
		t.Fatalf("totalRequired=%d, want 2*%d", est.TotalRequired, est.RequiredPerVariant)
	}
	if est.EstimatedDays != 6 {
		t.Fatalf("estimatedDays=%d, want 6 for ~29500/5000", est.EstimatedDays)
	}

	// Percent input > 1 (e.g. 10 instead of 0.10) should match.
	estPct := experiments.ComputeSampleSize(10, 10, 0.95, 0.80, 2, 5000, 100)
	if estPct.RequiredPerVariant != est.RequiredPerVariant {
		t.Fatalf("percent input mismatch: %d vs %d", estPct.RequiredPerVariant, est.RequiredPerVariant)
	}

	// Lower-is-better guardrail regression detection.
	if got := experiments.MetricOutcome(+15.0, true, experimentsv1alpha1.DirectionLowerIsBetter); got != "regression" {
		t.Fatalf("higher error rate should be regression, got %q", got)
	}
	if got := experiments.MetricOutcome(-15.0, true, experimentsv1alpha1.DirectionLowerIsBetter); got != "win" {
		t.Fatalf("lower error rate should be win, got %q", got)
	}
	if got := experiments.MetricOutcome(+15.0, false, experimentsv1alpha1.DirectionHigherIsBetter); got != "neutral" {
		t.Fatalf("non-significant lift should be neutral, got %q", got)
	}
}

func TestCheckSRM(t *testing.T) {
	// Balanced 50/50 passes.
	srm, chiSq, p := experiments.CheckSRM([]int64{4980, 5020}, []int{50, 50})
	if srm || chiSq > 1 || p < 0.5 {
		t.Fatalf("balanced split triggered SRM: srm=%v chiSq=%.4f p=%.4f", srm, chiSq, p)
	}

	// Skewed 55/45 at n=10000 MUST trigger SRM.
	srm, chiSq, p = experiments.CheckSRM([]int64{5500, 4500}, []int{50, 50})
	if !srm || chiSq < 90 || p >= 0.001 {
		t.Fatalf("skewed split failed to trigger SRM: srm=%v chiSq=%.4f p=%.8f", srm, chiSq, p)
	}

	// Small sample (<100) must not trigger SRM warning.
	srm, _, _ = experiments.CheckSRM([]int64{40, 10}, []int{50, 50})
	if srm {
		t.Fatalf("small sample (<100) should not trigger SRM")
	}

	// 3-way weighted split (50/25/25) skewed.
	srm, _, _ = experiments.CheckSRM([]int64{4000, 3000, 3000}, []int{50, 25, 25})
	if !srm {
		t.Fatalf("3-way skewed split failed to trigger SRM")
	}
}

func TestStateTransitionsAndValidation(t *testing.T) {
	valid := [][2]string{
		{"draft", "running"},
		{"running", "paused"},
		{"paused", "running"},
		{"running", "concluded"},
		{"paused", "concluded"},
	}
	for _, pair := range valid {
		if err := experiments.ValidateTransition(pair[0], pair[1]); err != nil {
			t.Fatalf("expected valid transition %s -> %s, got %v", pair[0], pair[1], err)
		}
	}
	invalid := [][2]string{
		{"draft", "paused"},
		{"draft", "concluded"},
		{"concluded", "running"},
		{"concluded", "paused"},
		{"running", "draft"},
	}
	for _, pair := range invalid {
		if err := experiments.ValidateTransition(pair[0], pair[1]); err == nil {
			t.Fatalf("expected invalid transition %s -> %s to fail", pair[0], pair[1])
		}
	}
	if err := experiments.ValidateVariants(twoArmVariants()); err != nil {
		t.Fatalf("valid variants failed: %v", err)
	}
	if err := experiments.ValidateVariants([]experimentsv1alpha1.VariantSpec{{Key: "only", Name: "Only", Weight: 100, IsControl: true}}); err == nil {
		t.Fatalf("expected <2 variants error")
	}
	if err := experiments.ValidateVariants([]experimentsv1alpha1.VariantSpec{
		{Key: "a", Name: "A", Weight: 50},
		{Key: "b", Name: "B", Weight: 50},
	}); err == nil {
		t.Fatalf("expected missing control error")
	}
}

func TestPostgresLifecycleIsolationAndCleanup(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws1, ws2 := db.Workspace("team-alpha"), db.Workspace("team-beta")

	expA := testExperiment("checkout-v2", "uid-exp-a")
	expB := testExperiment("pricing-banner", "uid-exp-b")

	// Seed deterministic events for expA in ws1: control 10/100 (10%), treatment 28/100 (28%).
	var batchA []experiments.EventInput
	for i := 0; i < 100; i++ {
		batchA = append(batchA, experiments.EventInput{
			SubjectID:  fmt.Sprintf("c-%d", i),
			VariantKey: "control",
			EventType:  "exposure",
			OccurredAt: "2026-12-20T12:00:00Z",
		})
		if i < 10 {
			batchA = append(batchA, experiments.EventInput{
				SubjectID:  fmt.Sprintf("c-%d", i),
				VariantKey: "control",
				EventType:  "conversion",
				OccurredAt: "2026-12-20T12:05:00Z",
			})
		}
		batchA = append(batchA, experiments.EventInput{
			SubjectID:  fmt.Sprintf("t-%d", i),
			VariantKey: "treatment",
			EventType:  "exposure",
			OccurredAt: "2026-12-21T12:00:00Z",
		})
		if i < 28 {
			batchA = append(batchA, experiments.EventInput{
				SubjectID:  fmt.Sprintf("t-%d", i),
				VariantKey: "treatment",
				EventType:  "conversion",
				OccurredAt: "2026-12-21T12:05:00Z",
			})
		}
	}
	recorded, err := experiments.RecordEvents(ctx, ws1, expA, batchA)
	if err != nil {
		t.Fatalf("RecordEvents ws1 expA: %v", err)
	}
	if recorded != len(batchA) {
		t.Fatalf("recorded = %d, want %d", recorded, len(batchA))
	}

	// Auto-assignment via SHA-256 when variantKey is omitted.
	if _, err := experiments.RecordEvents(ctx, ws1, expB, []experiments.EventInput{
		{SubjectID: "auto-user-1", EventType: "exposure", OccurredAt: "2026-12-22T09:00:00Z"},
	}); err != nil {
		t.Fatalf("RecordEvents auto-assign: %v", err)
	}

	// Write same experiment UID into ws2 to verify strict cross-workspace isolation.
	if _, err := experiments.RecordEvents(ctx, ws2, expA, []experiments.EventInput{
		{SubjectID: "other-u1", VariantKey: "control", EventType: "exposure", OccurredAt: "2026-12-22T10:00:00Z"},
	}); err != nil {
		t.Fatalf("RecordEvents ws2 expA: %v", err)
	}

	// Verify results in ws1 (including cumulative trend, segments, and guardrail metrics).
	expA.Spec.GuardrailMetricRefs = []string{"checkout-error-rate"}
	// Record guardrail events + segmented events.
	guardBatch := []experiments.EventInput{
		{SubjectID: "c-0", VariantKey: "control", EventType: "conversion", MetricName: "checkout-error-rate", Segment: "web", OccurredAt: "2026-12-20T12:06:00Z"},
		{SubjectID: "t-0", VariantKey: "treatment", EventType: "conversion", MetricName: "checkout-error-rate", Segment: "mobile", OccurredAt: "2026-12-21T12:06:00Z"},
	}
	if _, err := experiments.RecordEvents(ctx, ws1, expA, guardBatch); err != nil {
		t.Fatalf("RecordEvents guardrail: %v", err)
	}

	metricDefs := map[string]experimentsv1alpha1.MetricDefinition{
		"checkout-conversion": {
			ObjectMeta: metav1.ObjectMeta{Name: "checkout-conversion"},
			Spec: experimentsv1alpha1.MetricDefinitionSpec{
				DisplayName:                "Checkout Conversion",
				EventName:                  "checkout_completed",
				Direction:                  experimentsv1alpha1.DirectionHigherIsBetter,
				Unit:                       experimentsv1alpha1.UnitPercent,
				MinimumDetectableEffectPct: 10,
			},
		},
		"checkout-error-rate": {
			ObjectMeta: metav1.ObjectMeta{Name: "checkout-error-rate"},
			Spec: experimentsv1alpha1.MetricDefinitionSpec{
				DisplayName: "Checkout Error Rate",
				EventName:   "checkout_error",
				Direction:   experimentsv1alpha1.DirectionLowerIsBetter,
				Unit:        experimentsv1alpha1.UnitPercent,
			},
		},
	}

	resA, err := experiments.ComputeResultsWithMetrics(ctx, ws1, expA, metricDefs)
	if err != nil {
		t.Fatalf("ComputeResults ws1 expA: %v", err)
	}
	if resA.TotalExposures != 200 || resA.TotalConversions != 38 {
		t.Fatalf("unexpected totals: exp=%d conv=%d", resA.TotalExposures, resA.TotalConversions)
	}
	if !resA.Significant {
		t.Fatalf("expected significant lift for 28%% vs 10%% (n=100 each), p=%s", resA.PValue)
	}
	if resA.BestLiftPct != "+180.0%" {
		t.Fatalf("bestLiftPct = %q, want +180.0%%", resA.BestLiftPct)
	}
	if len(resA.DailyTrend) != 2 {
		t.Fatalf("expected 2 daily trend points, got %+v", resA.DailyTrend)
	}
	if len(resA.CumulativeTrend) != 4 {
		t.Fatalf("expected 4 cumulative trend points (2 days x 2 variants), got %d", len(resA.CumulativeTrend))
	}
	if len(resA.MetricResults) != 2 {
		t.Fatalf("expected 2 metric pulse results (primary + guardrail), got %d", len(resA.MetricResults))
	}
	if resA.MetricResults[0].Role != "primary" || resA.MetricResults[1].Role != "guardrail" {
		t.Fatalf("unexpected metric result roles: %+v", resA.MetricResults)
	}
	if resA.SampleSize == nil || resA.SampleSize.TotalRequired <= 0 {
		t.Fatalf("expected sample size estimate, got %+v", resA.SampleSize)
	}

	// Verify ws2 only sees its own single exposure.
	resOther, err := experiments.ComputeResults(ctx, ws2, expA)
	if err != nil {
		t.Fatalf("ComputeResults ws2 expA: %v", err)
	}
	if resOther.TotalExposures != 1 || resOther.TotalConversions != 0 {
		t.Fatalf("cross-workspace leakage in ws2: exp=%d conv=%d", resOther.TotalExposures, resOther.TotalConversions)
	}

	// Finalizer cleanup deletes expA rows from ws1 ONLY.
	if err := experiments.DeleteExperimentRows(ctx, ws1, "uid-exp-a"); err != nil {
		t.Fatalf("DeleteExperimentRows: %v", err)
	}
	afterDel, err := experiments.ComputeResults(ctx, ws1, expA)
	if err != nil {
		t.Fatalf("ComputeResults after delete: %v", err)
	}
	if afterDel.TotalExposures != 0 || afterDel.TotalConversions != 0 || len(afterDel.DailyTrend) != 0 {
		t.Fatalf("expected 0 rows after finalizer cleanup, got %+v", afterDel)
	}
	// expB in ws1 and expA in ws2 must remain untouched.
	totalsWS1, err := experiments.GetAllExperimentTotals(ctx, ws1)
	if err != nil {
		t.Fatalf("GetAllExperimentTotals ws1: %v", err)
	}
	if totalsWS1["uid-exp-b"].Exposures != 1 {
		t.Fatalf("expB in ws1 was disturbed: %+v", totalsWS1)
	}
	resOtherAfter, err := experiments.ComputeResults(ctx, ws2, expA)
	if err != nil || resOtherAfter.TotalExposures != 1 {
		t.Fatalf("ws2 expA was disturbed: %+v err=%v", resOtherAfter, err)
	}
}

func TestRecordEventsIdempotentDuplicateIDs(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team-idem")
	exp := testExperiment("idem-exp", "uid-idem-1")

	batch := []experiments.EventInput{
		{ID: "wh-idem-1", SubjectID: "u1", VariantKey: "control", EventType: "exposure", Segment: "web", OccurredAt: "2026-12-26T12:00:00Z"},
		{ID: "wh-idem-2", SubjectID: "u1", VariantKey: "control", EventType: "conversion", Segment: "web", OccurredAt: "2026-12-26T12:01:00Z"},
		{ID: "wh-idem-3", SubjectID: "u2", VariantKey: "treatment", EventType: "exposure", Segment: "web", OccurredAt: "2026-12-26T12:02:00Z"},
		// In-batch duplicate ID should also be ignored cleanly.
		{ID: "wh-idem-3", SubjectID: "u2", VariantKey: "treatment", EventType: "exposure", Segment: "web", OccurredAt: "2026-12-26T12:02:00Z"},
	}

	firstCount, err := experiments.RecordEvents(ctx, ws, exp, batch)
	if err != nil {
		t.Fatalf("first RecordEvents: %v", err)
	}
	if firstCount != 3 {
		t.Fatalf("first inserted count = %d, want 3", firstCount)
	}

	// Replaying the exact same batch must insert 0 rows and MUST NOT inflate rollups!
	secondCount, err := experiments.RecordEvents(ctx, ws, exp, batch)
	if err != nil {
		t.Fatalf("second RecordEvents: %v", err)
	}
	if secondCount != 0 {
		t.Fatalf("replay inserted count = %d, want 0", secondCount)
	}

	res, err := experiments.ComputeResults(ctx, ws, exp)
	if err != nil {
		t.Fatalf("ComputeResults after replay: %v", err)
	}
	if res.TotalExposures != 2 || res.TotalConversions != 1 {
		t.Fatalf("rollups inflated by duplicate IDs: exposures=%d conversions=%d (want 2, 1)", res.TotalExposures, res.TotalConversions)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	connURL := databasetest.URLAs(t, "experiments_rls_user")
	ctx := t.Context()

	sdkDB, err := database.Open(ctx, database.Options{URL: connURL, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("opening non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = sdkDB.Close() })

	// Seed rows through SDK workspace handles.
	exp := testExperiment("rls-exp", "uid-rls-1")
	if _, err := experiments.RecordEvents(ctx, sdkDB.Workspace("ws-a"), exp, []experiments.EventInput{
		{ID: "evt-rls-a", SubjectID: "s1", VariantKey: "control", EventType: "exposure", OccurredAt: "2026-12-25T00:00:00Z"},
	}); err != nil {
		t.Fatalf("seeding ws-a: %v", err)
	}
	if _, err := experiments.RecordEvents(ctx, sdkDB.Workspace("ws-b"), exp, []experiments.EventInput{
		{ID: "evt-rls-b", SubjectID: "s2", VariantKey: "treatment", EventType: "exposure", OccurredAt: "2026-12-25T00:00:00Z"},
	}); err != nil {
		t.Fatalf("seeding ws-b: %v", err)
	}

	raw, err := sql.Open("postgres", connURL)
	if err != nil {
		t.Fatalf("sql.Open non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	// 1. Verify relrowsecurity=true AND relforcerowsecurity=true and WITH CHECK policy on both tables.
	for _, tbl := range []string{"experiment_events", "experiment_daily_rollups"} {
		var enabled, forced bool
		if err := raw.QueryRowContext(ctx, `
			SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relname = $1`, tbl).Scan(&enabled, &forced); err != nil {
			t.Fatalf("inspecting pg_class for %s: %v", tbl, err)
		}
		if !enabled || !forced {
			t.Fatalf("table %s missing forced RLS: relrowsecurity=%v relforcerowsecurity=%v", tbl, enabled, forced)
		}
		var withCheck sql.NullString
		if err := raw.QueryRowContext(ctx, `
			SELECT with_check FROM pg_policies
			WHERE schemaname = current_schema() AND tablename = $1 LIMIT 1`, tbl).Scan(&withCheck); err != nil {
			t.Fatalf("inspecting pg_policies for %s: %v", tbl, err)
		}
		if !withCheck.Valid || withCheck.String == "" {
			t.Fatalf("table %s missing WITH CHECK policy", tbl)
		}
	}

	// 2. Unscoped SELECT (without railgrid.workspace setting) must return 0 rows.
	for _, tbl := range []string{"experiment_events", "experiment_daily_rollups"} {
		var n int
		if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil {
			t.Fatalf("unscoped SELECT on %s: %v", tbl, err)
		}
		if n != 0 {
			t.Fatalf("unscoped SELECT on %s leaked %d rows", tbl, n)
		}
	}

	// 3. Cross-workspace INSERT must be rejected by RLS WITH CHECK policy.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-a', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO experiment_events (workspace, id, experiment_uid, experiment_name, subject_id, variant_key, event_type)
		VALUES ('ws-b', 'evt-bad', 'uid-rls-1', 'rls-exp', 'evil', 'control', 'exposure')`); err == nil {
		t.Fatalf("expected cross-workspace INSERT into experiment_events to be rejected by RLS WITH CHECK")
	}

	// Rollback aborted tx and verify scoped SELECT returns only ws-a's row.
	_ = tx.Rollback()
	tx2, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback() }()
	if _, err := tx2.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-a', true)`); err != nil {
		t.Fatal(err)
	}
	var seen int
	if err := tx2.QueryRowContext(ctx, `SELECT count(*) FROM experiment_events`).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	if seen != 1 {
		t.Fatalf("scoped SELECT for ws-a returned %d rows, want 1", seen)
	}
}
