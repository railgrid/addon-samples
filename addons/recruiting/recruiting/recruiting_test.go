/*
Copyright 2026 The Railgrid Contributors.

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

package recruiting_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/recruiting/migrations"
	"github.com/railgrid/addon-samples/addons/recruiting/recruiting"
)

func TestExactIntegerMathAndFunnelBPS(t *testing.T) {
	if got := recruiting.AvgScoreFromSlice([]int32{4, 4, 3, 4}); got != 375 {
		t.Fatalf("AvgScoreFromSlice = %d, want 375", got)
	}
	if got := recruiting.FormatScore(375); got != "3.75" {
		t.Fatalf("FormatScore = %q, want 3.75", got)
	}
	if got := recruiting.AvgScoreHundredths(0, 0); got != 0 {
		t.Fatalf("AvgScoreHundredths(0,0) = %d, want 0", got)
	}
	if got := recruiting.ConversionBPS(5, 8); got != 6250 {
		t.Fatalf("ConversionBPS(5,8) = %d, want 6250", got)
	}
	if got := recruiting.FormatBPSPercent(6250); got != "62.5%" {
		t.Fatalf("FormatBPSPercent = %q, want 62.5%%", got)
	}
	if got := recruiting.ConversionBPS(3, 0); got != 0 {
		t.Fatalf("ConversionBPS(3,0) = %d, want 0", got)
	}

	now := time.Date(2026, 12, 29, 18, 30, 0, 0, time.UTC)
	from := time.Date(2026, 12, 19, 23, 59, 0, 0, time.UTC)
	if days := recruiting.DaysBetweenUTC(from, now); days != 10 {
		t.Fatalf("DaysBetweenUTC = %d, want 10", days)
	}
	if days := recruiting.DaysBetweenUTC(now.Add(48*time.Hour), now); days != 0 {
		t.Fatalf("DaysBetweenUTC future = %d, want 0", days)
	}

	candidates := []recruiting.CandidateView{
		{Name: "c1", Stage: recruiting.StageApplied},
		{Name: "c2", Stage: recruiting.StageScreen},
		{Name: "c3", Stage: recruiting.StageInterview},
		{Name: "c4", Stage: recruiting.StageOnsite},
		{Name: "c5", Stage: recruiting.StageOffer},
		{Name: "c6", Stage: recruiting.StageHired},
		{Name: "c7", Stage: recruiting.StageRejected},
		{Name: "c8", Stage: recruiting.StageWithdrawn},
	}
	funnel := recruiting.ComputeFunnel(candidates)
	if len(funnel) != 6 {
		t.Fatalf("funnel len = %d, want 6", len(funnel))
	}
	// Total = 8; reached counts: applied=8, screen=6, interview=5, onsite=4, offer=3, hired=2? Wait:
	// c1=applied (0), c2=screen (1), c3=interview (2), c4=onsite (3), c5=offer (4), c6=hired (5), c7/c8=exit (0)
	// reached: applied=8, screen=5, interview=4, onsite=3, offer=2, hired=1
	wantReached := []int32{8, 5, 4, 3, 2, 1}
	wantConv := []int64{10000, 6250, 5000, 3750, 2500, 1250}
	wantStep := []int64{10000, 6250, 8000, 7500, 6666, 5000}
	for i := range funnel {
		if funnel[i].ReachedCount != wantReached[i] {
			t.Fatalf("stage %s reached = %d, want %d", funnel[i].Stage, funnel[i].ReachedCount, wantReached[i])
		}
		if funnel[i].ConversionBPS != wantConv[i] {
			t.Fatalf("stage %s convBps = %d, want %d", funnel[i].Stage, funnel[i].ConversionBPS, wantConv[i])
		}
		if funnel[i].StepConversionBPS != wantStep[i] {
			t.Fatalf("stage %s stepBps = %d, want %d", funnel[i].Stage, funnel[i].StepConversionBPS, wantStep[i])
		}
	}
}

func TestStageTransitionGuards(t *testing.T) {
	// Normal progression allowed.
	if err := recruiting.ValidateStageTransition("screen", "interview", false, 0, 2, ""); err != nil {
		t.Fatalf("expected valid transition, got %v", err)
	}
	// Terminal stages reject transition without reopen=true.
	for _, terminal := range []string{"hired", "rejected", "withdrawn"} {
		err := recruiting.ValidateStageTransition(terminal, "interview", false, 0, 2, "")
		if !errors.Is(err, recruiting.ErrTerminalStage) {
			t.Fatalf("from %s expected ErrTerminalStage, got %v", terminal, err)
		}
		if err := recruiting.ValidateStageTransition(terminal, "interview", true, 0, 2, ""); err != nil {
			t.Fatalf("from %s with reopen=true should pass, got %v", terminal, err)
		}
	}
	// Headcount guard blocks hiring beyond headcount unless overrideReason set.
	if err := recruiting.ValidateStageTransition("offer", "hired", false, 2, 2, ""); !errors.Is(err, recruiting.ErrHeadcountFull) {
		t.Fatalf("expected ErrHeadcountFull, got %v", err)
	}
	if err := recruiting.ValidateStageTransition("offer", "hired", false, 2, 2, "VP approved backfill"); err != nil {
		t.Fatalf("override should bypass headcount guard, got %v", err)
	}
}

func TestCSVFormulaNeutralization(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1:A2)":      "'=SUM(A1:A2)",
		"+cmd|' /C calc'":  "'+cmd|' /C calc'",
		"-2+3":             "'-2+3",
		"@evil()":          "'@evil()",
		"\t=1+1":           "'\t=1+1",
		"\r=1+1":           "'\r=1+1",
		"\n=1+1":           "'\n=1+1",
		"  =1+1":           "'  =1+1",
		"  \t+foo":         "'  \t+foo",
		"Normal Candidate": "Normal Candidate",
		"":                 "",
	}
	for in, want := range cases {
		if got := recruiting.SanitizeCSVCell(in); got != want {
			t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", in, got, want)
		}
	}
	raw, err := recruiting.BuildCandidatesCSV([]recruiting.CandidateView{
		{
			Name:               "alice",
			FullName:           "=HYPERLINK(\"http://evil\")",
			Email:              "+alice@example.com",
			JobRef:             "staff-eng",
			Stage:              "onsite",
			Source:             "referral",
			ScorecardCount:     2,
			AvgScoreHundredths: 350,
			RejectionReason:    "@formula",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("expected header + 1 row, got %d", len(records))
	}
	row := records[1]
	if !strings.HasPrefix(row[1], "'=") || !strings.HasPrefix(row[2], "'+") || !strings.HasPrefix(row[18], "'@") {
		t.Fatalf("formula injection not neutralized: %#v", row)
	}
	if row[11] != "3.50" {
		t.Fatalf("avg_score = %q, want 3.50", row[11])
	}
}

func TestOverviewAndCriterionAverages(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	jobs := []*recruitingv1alpha1.JobOpening{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "staff-eng"},
			Spec: recruitingv1alpha1.JobOpeningSpec{
				Title:     "Staff Platform Engineer",
				State:     "open",
				Headcount: 2,
				OpenedAt:  "2026-12-01",
			},
		},
	}
	cands := []*recruitingv1alpha1.Candidate{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "c1", UID: "uid-1"},
			Spec:       recruitingv1alpha1.CandidateSpec{JobRef: "staff-eng", FullName: "Ada", Email: "ada@ex.com", Source: "referral", Stage: "hired", AppliedAt: "2026-12-10", StageEnteredAt: "2026-12-25"},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "c2", UID: "uid-2"},
			Spec:       recruitingv1alpha1.CandidateSpec{JobRef: "staff-eng", FullName: "Grace", Email: "grace@ex.com", Source: "inbound", Stage: "offer", AppliedAt: "2026-12-15", StageEnteredAt: "2026-12-27"},
		},
	}
	stats := map[string]recruiting.CandidateScoreStats{
		"uid-1": {Count: 2, ScoreSum: 8, StrongYesCount: 2},
		"uid-2": {Count: 2, ScoreSum: 7, StrongYesCount: 1},
	}
	ov := recruiting.ComputeOverview(jobs, cands, stats, map[string]int32{"staff-eng": 4}, now)
	if ov.KPIs.OpenJobs != 1 || ov.KPIs.HiredCount != 1 || ov.KPIs.OffersExtended != 1 || ov.KPIs.AttainmentBPS != 5000 {
		t.Fatalf("unexpected KPIs: %+v", ov.KPIs)
	}
	if ov.KPIs.AvgScoreHundredths != 375 {
		t.Fatalf("avgScoreHundredths = %d, want 375", ov.KPIs.AvgScoreHundredths)
	}
	avgs := recruiting.ComputeCriterionAverages([]recruiting.Scorecard{
		{CriteriaScores: map[string]int32{"Technical Depth": 4, "Collaboration": 3}},
		{CriteriaScores: map[string]int32{"Technical Depth": 3, "Collaboration": 4}},
	}, nil)
	if len(avgs) != 4 || avgs[0].AvgScoreHundredths != 350 {
		t.Fatalf("unexpected criterion averages: %+v", avgs)
	}
	if got := ov.Openings[0].StageCounts["hired"]; got != 1 {
		t.Fatalf("expected stageCounts[hired]=1, got %d", got)
	}
	if got := ov.Openings[0].StageCounts["offer"]; got != 1 {
		t.Fatalf("expected stageCounts[offer]=1, got %d", got)
	}
	// Consensus tests.
	if c := recruiting.ComputeConsensus(nil); c.Verdict != "pending" || c.Label != "Pending" {
		t.Fatalf("unexpected empty consensus: %+v", c)
	}
	strongHire := recruiting.ComputeConsensus([]recruiting.Scorecard{
		{OverallScore: 4, Recommendation: recruiting.RecStrongYes},
		{OverallScore: 4, Recommendation: recruiting.RecYes},
	})
	if strongHire.Verdict != "strong_hire" || strongHire.Label != "Strong Hire" {
		t.Fatalf("expected strong_hire, got %+v", strongHire)
	}
	hire := recruiting.ComputeConsensus([]recruiting.Scorecard{
		{OverallScore: 3, Recommendation: recruiting.RecYes},
		{OverallScore: 3, Recommendation: recruiting.RecYes},
	})
	if hire.Verdict != "hire" || hire.Label != "Hire" {
		t.Fatalf("expected hire, got %+v", hire)
	}
	noHire := recruiting.ComputeConsensus([]recruiting.Scorecard{
		{OverallScore: 2, Recommendation: recruiting.RecNo},
		{OverallScore: 2, Recommendation: recruiting.RecStrongNo},
	})
	if noHire.Verdict != "no_hire" || noHire.Label != "No Hire" {
		t.Fatalf("expected no_hire, got %+v", noHire)
	}
	mixed := recruiting.ComputeConsensus([]recruiting.Scorecard{
		{OverallScore: 3, Recommendation: recruiting.RecYes},
		{OverallScore: 2, Recommendation: recruiting.RecNo},
	})
	if mixed.Verdict != "mixed" || mixed.Label != "Mixed" {
		t.Fatalf("expected mixed, got %+v", mixed)
	}
	// EscapeLike check.
	if got := recruiting.EscapeLike(`50%_foo\bar`); got != `50\%\_foo\\bar` {
		t.Fatalf("EscapeLike = %q", got)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	url := databasetest.URLAs(t, "recruiting_app")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := database.Open(ctx, database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	if _, err := recruiting.SubmitScorecard(ctx, wsA, recruiting.ScorecardInput{
		CandidateUID:     "uid-a1",
		CandidateName:    "alice",
		JobName:          "staff-eng",
		Stage:            "onsite",
		InterviewerName:  "Bob",
		InterviewerEmail: "bob@company.io",
		Recommendation:   recruiting.RecStrongYes,
		OverallScore:     4,
		CriteriaScores:   map[string]int32{"Technical Depth": 4},
		Strengths:        "Deep distributed systems mastery",
	}); err != nil {
		t.Fatalf("insert wsA scorecard: %v", err)
	}

	if _, err := recruiting.SubmitScorecard(ctx, wsB, recruiting.ScorecardInput{
		CandidateUID:     "uid-b1",
		CandidateName:    "eve",
		JobName:          "staff-eng",
		Stage:            "onsite",
		InterviewerName:  "Bob",
		InterviewerEmail: "bob@company.io",
		Recommendation:   recruiting.RecNo,
		OverallScore:     2,
		CriteriaScores:   map[string]int32{"Technical Depth": 2},
		Concerns:         "Gaps in reliability design",
	}); err != nil {
		t.Fatalf("insert wsB scorecard: %v", err)
	}

	// Verify wsA cannot see wsB's rows and vice versa.
	rowsA, err := recruiting.SearchScorecards(ctx, wsA, recruiting.SearchFilter{})
	if err != nil || len(rowsA) != 1 || rowsA[0].CandidateUID != "uid-a1" {
		t.Fatalf("wsA search leaked rows: %+v, err=%v", rowsA, err)
	}
	rowsB, err := recruiting.SearchScorecards(ctx, wsB, recruiting.SearchFilter{})
	if err != nil || len(rowsB) != 1 || rowsB[0].CandidateUID != "uid-b1" {
		t.Fatalf("wsB search leaked rows: %+v, err=%v", rowsB, err)
	}

	// Verify cross-workspace lookup by UID returns empty under FORCE RLS.
	cross, err := recruiting.ListByCandidate(ctx, wsA, "uid-b1")
	if err != nil || len(cross) != 0 {
		t.Fatalf("cross-workspace read should be empty, got %+v err=%v", cross, err)
	}

	// Verify pg_class reports relrowsecurity=true and relforcerowsecurity=true.
	var rlsEnabled, rlsForced bool
	err = wsA.QueryRow(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relname = 'interview_scorecards' AND n.nspname = current_schema() AND $1 <> ''`).
		Scan(&rlsEnabled, &rlsForced)
	if err != nil {
		t.Fatalf("check RLS metadata: %v", err)
	}
	if !rlsEnabled || !rlsForced {
		t.Fatalf("expected RLS enabled+forced, got enabled=%v forced=%v", rlsEnabled, rlsForced)
	}
}

func TestConcurrentDuplicateReviewerRejected(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-concurrency")

	const workers = 8
	var okCount, dupCount, otherCount atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			email := "Reviewer@Example.com"
			if i%2 == 1 {
				email = "reviewer@example.com" // case-insensitive collision
			}
			_, err := recruiting.SubmitScorecard(ctx, ws, recruiting.ScorecardInput{
				CandidateUID:     "uid-race",
				CandidateName:    "race-cand",
				JobName:          "staff-eng",
				Stage:            "interview",
				InterviewerName:  "Pat Reviewer",
				InterviewerEmail: email,
				Recommendation:   recruiting.RecYes,
				OverallScore:     3,
				CriteriaScores:   map[string]int32{"Execution": 3},
				Summary:          "Solid session",
			})
			switch {
			case err == nil:
				okCount.Add(1)
			case errors.Is(err, recruiting.ErrDuplicateReviewer):
				dupCount.Add(1)
			default:
				otherCount.Add(1)
				t.Errorf("unexpected error: %v", err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 1 || dupCount.Load() != workers-1 || otherCount.Load() != 0 {
		t.Fatalf("expected 1 success and %d duplicates, got ok=%d dup=%d other=%d",
			workers-1, okCount.Load(), dupCount.Load(), otherCount.Load())
	}

	// Same reviewer submitting at a different stage MUST succeed.
	if _, err := recruiting.SubmitScorecard(ctx, ws, recruiting.ScorecardInput{
		CandidateUID:     "uid-race",
		CandidateName:    "race-cand",
		JobName:          "staff-eng",
		Stage:            "onsite",
		InterviewerName:  "Pat Reviewer",
		InterviewerEmail: "reviewer@example.com",
		Recommendation:   recruiting.RecStrongYes,
		OverallScore:     4,
		CriteriaScores:   map[string]int32{"Execution": 4},
	}); err != nil {
		t.Fatalf("different stage should succeed, got %v", err)
	}

	// Stats & deletion cleanup.
	stats, err := recruiting.StatsForCandidate(ctx, ws, "uid-race")
	if err != nil || stats.Count != 2 || stats.ScoreSum != 7 || stats.StrongYesCount != 1 {
		t.Fatalf("unexpected stats: %+v err=%v", stats, err)
	}
	if err := recruiting.DeleteByCandidate(ctx, ws, "uid-race"); err != nil {
		t.Fatal(err)
	}
	if remaining, err := recruiting.ListByCandidate(ctx, ws, "uid-race"); err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 after delete, got %d err=%v", len(remaining), err)
	}
}
