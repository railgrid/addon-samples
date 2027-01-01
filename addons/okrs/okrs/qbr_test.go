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

package okrs_test

import (
	"strings"
	"testing"
	"time"

	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/okrs"
)

func TestConfidenceAndStatusDistributions(t *testing.T) {
	krs := []okrs.KeyResultSummary{
		{Name: "kr-1", Confidence: okrv1alpha1.ConfidenceHigh, Status: okrv1alpha1.KRStatusOnTrack},
		{Name: "kr-2", Confidence: okrv1alpha1.ConfidenceHigh, Status: okrv1alpha1.KRStatusCompleted},
		{Name: "kr-3", Confidence: okrv1alpha1.ConfidenceMedium, Status: okrv1alpha1.KRStatusAtRisk},
		{Name: "kr-4", Confidence: okrv1alpha1.ConfidenceLow, Status: okrv1alpha1.KRStatusBehind},
		{Name: "kr-5", Confidence: "", Status: okrv1alpha1.KRStatusOnTrack},
	}
	conf := okrs.ComputeConfidenceDistribution(krs)
	if conf.High != 2 || conf.Medium != 2 || conf.Low != 1 || conf.Total != 5 {
		t.Fatalf("unexpected confidence dist: %+v", conf)
	}
	st := okrs.ComputeStatusDistribution(krs)
	if st.OnTrack != 2 || st.Completed != 1 || st.AtRisk != 1 || st.Behind != 1 || st.Total != 5 {
		t.Fatalf("unexpected status dist: %+v", st)
	}
}

func TestBuildPaceTrajectory(t *testing.T) {
	now := time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC)
	checkins := []okrs.Checkin{
		{KRName: "kr-1", ProgressPct: 20, CreatedAt: time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC)},
		{KRName: "kr-1", ProgressPct: 55, CreatedAt: time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC)},
	}
	pts := okrs.BuildPaceTrajectory("2027-01-01", "2027-03-31", 55, checkins, now)
	if len(pts) != 7 {
		t.Fatalf("expected 7 pace points, got %d", len(pts))
	}
	if pts[0].Label != "Start" || pts[0].ExpectedPct != 0 || pts[0].ActualPct != 0 {
		t.Fatalf("unexpected start point: %+v", pts[0])
	}
	last := pts[len(pts)-1]
	if last.Label != "Target" || last.ExpectedPct != 100 || last.ActualPct != 55 {
		t.Fatalf("unexpected end point: %+v", last)
	}
}

func TestBuildCycleAndObjectiveQBRMarkdown(t *testing.T) {
	now := time.Date(2027, 2, 15, 12, 0, 0, 0, time.UTC)
	tree := []*okrs.AlignmentNode{
		{
			ObjectiveSummary: okrs.ObjectiveSummary{
				Name: "obj-growth", Title: "Win Enterprise", Level: "company", State: "on_track",
				Team: "Executive", Owner: "maya@acme.io", ProgressPct: 68, Confidence: "high",
			},
			KeyResults: []okrs.KeyResultSummary{
				{
					Name: "kr-arr", Title: "Add $2.5M ARR", MetricType: okrv1alpha1.MetricTypeCurrencyCents,
					CurrentValue: 170000000, TargetValue: 250000000, ProgressPct: 68,
					Status: okrv1alpha1.KRStatusOnTrack, Confidence: okrv1alpha1.ConfidenceHigh, Owner: "maya@acme.io",
				},
				{
					Name: "kr-act", Title: "Raise activation | Day 7", MetricType: okrv1alpha1.MetricTypePercent,
					CurrentValue: 42, TargetValue: 65, ProgressPct: 25,
					Status: okrv1alpha1.KRStatusBehind, Confidence: okrv1alpha1.ConfidenceLow, Owner: "sarah@acme.io",
				},
			},
		},
	}

	cycleMD := okrs.BuildCycleQBRMarkdown(okrs.CycleQBRInput{
		CycleName:      "q1-2027",
		DisplayName:    "Q1 2027",
		StartsAt:       "2027-01-01",
		EndsAt:         "2027-03-31",
		State:          "active",
		ElapsedPct:     50,
		AvgProgressPct: 68,
		Confidence:     okrs.ConfidenceDistribution{High: 1, Low: 1, Total: 2},
		Status:         okrs.StatusDistribution{OnTrack: 1, Behind: 1, Total: 2},
		Tree:           tree,
		GeneratedAt:    now,
	})
	for _, want := range []string{"# QBR OKR Readout — Q1 2027", "## Executive Summary", "## At-Risk & Behind Focus Items", "Raise activation | Day 7", "$1700000.00"} {
		if !strings.Contains(cycleMD, want) {
			t.Fatalf("cycle QBR markdown missing %q:\n%s", want, cycleMD)
		}
	}

	objMD := okrs.BuildObjectiveQBRMarkdown(okrs.ObjectiveQBRInput{
		Objective:   tree[0].ObjectiveSummary,
		ElapsedPct:  50,
		KeyResults:  tree[0].KeyResults,
		Checkins:    []okrs.Checkin{{KRName: "kr-arr", ProgressPct: 68, Confidence: "high", Note: "Closed renewal", CreatedAt: now}},
		GeneratedAt: now,
	})
	for _, want := range []string{"# Objective QBR Readout — Win Enterprise", `Raise activation \| Day 7`, "Closed renewal"} {
		if !strings.Contains(objMD, want) {
			t.Fatalf("objective QBR markdown missing %q:\n%s", want, objMD)
		}
	}
}

func TestEscapeLIKE(t *testing.T) {
	got := okrs.EscapeLIKE(`a\b%c_d`)
	want := `a\\b\%c\_d`
	if got != want {
		t.Fatalf("EscapeLIKE = %q, want %q", got, want)
	}
}
