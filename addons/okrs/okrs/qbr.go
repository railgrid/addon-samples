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

package okrs

import (
	"fmt"
	"sort"
	"strings"
	"time"

	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
)

// ConfidenceDistribution counts Key Results across confidence ratings.
type ConfidenceDistribution struct {
	High   int `json:"high"`
	Medium int `json:"medium"`
	Low    int `json:"low"`
	Total  int `json:"total"`
}

// StatusDistribution counts Key Results across derived pace statuses.
type StatusDistribution struct {
	OnTrack   int `json:"on_track"`
	AtRisk    int `json:"at_risk"`
	Behind    int `json:"behind"`
	Completed int `json:"completed"`
	Total     int `json:"total"`
}

// PacePoint compares expected linear cycle pace against actual rolled-up progress.
type PacePoint struct {
	Label       string `json:"label"`
	Date        string `json:"date"`
	ElapsedPct  int    `json:"elapsedPct"`
	ExpectedPct int    `json:"expectedPct"`
	ActualPct   int    `json:"actualPct"`
}

// ComputeConfidenceDistribution tallies confidence levels across key results.
func ComputeConfidenceDistribution(krs []KeyResultSummary) ConfidenceDistribution {
	var dist ConfidenceDistribution
	for _, kr := range krs {
		switch strings.ToLower(strings.TrimSpace(kr.Confidence)) {
		case okrv1alpha1.ConfidenceHigh:
			dist.High++
		case okrv1alpha1.ConfidenceLow:
			dist.Low++
		default:
			dist.Medium++
		}
		dist.Total++
	}
	return dist
}

// ComputeStatusDistribution tallies derived health statuses across key results.
func ComputeStatusDistribution(krs []KeyResultSummary) StatusDistribution {
	var dist StatusDistribution
	for _, kr := range krs {
		switch kr.Status {
		case okrv1alpha1.KRStatusCompleted:
			dist.Completed++
		case okrv1alpha1.KRStatusAtRisk:
			dist.AtRisk++
		case okrv1alpha1.KRStatusBehind:
			dist.Behind++
		default:
			dist.OnTrack++
		}
		dist.Total++
	}
	return dist
}

// BuildPaceTrajectory constructs a 5-to-8 point linear pace vs actual progress
// series for a cycle using immutable check-in snapshots where available.
func BuildPaceTrajectory(startsAt, endsAt string, currentProgressPct int, checkins []Checkin, now time.Time) []PacePoint {
	current := clampPct(currentProgressPct)
	elapsed := CycleElapsedPct(startsAt, endsAt, now)

	start, startErr := time.Parse("2006-01-02", startsAt)
	end, endErr := time.Parse("2006-01-02", endsAt)
	if startErr != nil || endErr != nil || !end.After(start) {
		return []PacePoint{
			{Label: "Start", Date: startsAt, ElapsedPct: 0, ExpectedPct: 0, ActualPct: 0},
			{Label: "Now", Date: now.UTC().Format("2006-01-02"), ElapsedPct: elapsed, ExpectedPct: elapsed, ActualPct: current},
			{Label: "End", Date: endsAt, ElapsedPct: 100, ExpectedPct: 100, ActualPct: current},
		}
	}

	// Sort check-ins oldest-first for monotonic progression sampling.
	sorted := make([]Checkin, len(checkins))
	copy(sorted, checkins)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
	})

	endInclusive := end.Add(24 * time.Hour)
	totalDur := endInclusive.Sub(start)

	// 6 evenly spaced checkpoints across the cycle (Start, W2/W3, Mid, etc., End).
	const buckets = 6
	points := make([]PacePoint, 0, buckets+1)
	for i := 0; i <= buckets; i++ {
		frac := float64(i) / float64(buckets)
		ptTime := start.Add(time.Duration(frac * float64(totalDur)))
		if i == buckets {
			ptTime = end
		}
		expected := clampPct(int(frac*100 + 0.5))
		label := ptTime.UTC().Format("Jan 2")
		if i == 0 {
			label = "Start"
		} else if i == buckets {
			label = "Target"
		}

		actual := 0
		if i == 0 {
			actual = 0
		} else if expected > elapsed && elapsed < 100 {
			// Future checkpoints carry the current achieved level flat so charts
			// show the honest gap without inventing unachieved future growth.
			actual = current
		} else if len(sorted) > 0 {
			sum := 0
			cnt := 0
			for _, c := range sorted {
				if !c.CreatedAt.After(ptTime) {
					sum += clampPct(c.ProgressPct)
					cnt++
				}
			}
			if cnt > 0 {
				actual = clampPct((sum + cnt/2) / cnt)
			} else if expected > 0 {
				// Interpolate smoothly from 0 to current only when no check-ins precede this bucket.
				if elapsed > 0 {
					actual = clampPct((current * expected) / elapsed)
				}
			}
		} else if elapsed > 0 {
			actual = clampPct((current * expected) / elapsed)
		}

		if expected == elapsed || (i == buckets && elapsed >= 100) {
			actual = current
		}

		points = append(points, PacePoint{
			Label:       label,
			Date:        ptTime.UTC().Format("2006-01-02"),
			ElapsedPct:  expected,
			ExpectedPct: expected,
			ActualPct:   actual,
		})
	}
	return points
}

// EscapeLIKE escapes PostgreSQL LIKE/ILIKE wildcard characters (\, %, _).
func EscapeLIKE(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// CycleQBRInput captures everything needed to render a Cycle QBR Markdown readout.
type CycleQBRInput struct {
	CycleName      string
	DisplayName    string
	StartsAt       string
	EndsAt         string
	State          string
	Description    string
	ElapsedPct     int
	AvgProgressPct int
	Confidence     ConfidenceDistribution
	Status         StatusDistribution
	Tree           []*AlignmentNode
	GeneratedAt    time.Time
}

// BuildCycleQBRMarkdown formats a board-ready Quarterly Business Review readout.
func BuildCycleQBRMarkdown(in CycleQBRInput) string {
	ts := in.GeneratedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	var b strings.Builder
	title := in.DisplayName
	if title == "" {
		title = in.CycleName
	}
	fmt.Fprintf(&b, "# QBR OKR Readout — %s\n\n", title)
	fmt.Fprintf(&b, "_Generated %s · Period %s to %s · State: `%s`_\n\n",
		ts.Format("2006-01-02 15:04 UTC"), in.StartsAt, in.EndsAt, in.State)
	if in.Description != "" {
		fmt.Fprintf(&b, "> %s\n\n", strings.ReplaceAll(in.Description, "\n", "\n> "))
	}

	b.WriteString("## Executive Summary\n\n")
	fmt.Fprintf(&b, "| Metric | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Average Progress | **%d%%** |\n", in.AvgProgressPct)
	fmt.Fprintf(&b, "| Cycle Elapsed Pace | %d%% (%+d pts vs pace) |\n", in.ElapsedPct, in.AvgProgressPct-in.ElapsedPct)
	fmt.Fprintf(&b, "| Total Key Results | %d |\n", in.Status.Total)
	fmt.Fprintf(&b, "| Status Mix | On Track: %d · Completed: %d · At Risk: %d · Behind: %d |\n",
		in.Status.OnTrack, in.Status.Completed, in.Status.AtRisk, in.Status.Behind)
	fmt.Fprintf(&b, "| Confidence Mix | High: %d · Medium: %d · Low: %d |\n\n",
		in.Confidence.High, in.Confidence.Medium, in.Confidence.Low)

	b.WriteString("## Alignment Hierarchy & Progress\n\n")
	if len(in.Tree) == 0 {
		b.WriteString("_No objectives recorded in this cycle._\n\n")
	} else {
		var walk func(nodes []*AlignmentNode, depth int)
		walk = func(nodes []*AlignmentNode, depth int) {
			for _, n := range nodes {
				indent := strings.Repeat("  ", depth)
				fmt.Fprintf(&b, "%s- **%s** (`%s`, %s, %s) — **%d%%** · Confidence: `%s` · Team: %s\n",
					indent, sanitizeInlineMD(n.Title), n.Name, n.Level, n.State, n.ProgressPct, n.Confidence, fallbackStr(n.Team, "Unassigned"))
				for _, kr := range n.KeyResults {
					fmt.Fprintf(&b, "%s  - KR: %s — **%d%%** (%s / %s, `%s`, `%s` conf)\n",
						indent, sanitizeInlineMD(kr.Title), kr.ProgressPct,
						FormatMetricValue(kr.MetricType, kr.CurrentValue),
						FormatMetricValue(kr.MetricType, kr.TargetValue),
						kr.Status, kr.Confidence)
				}
				if len(n.Children) > 0 {
					walk(n.Children, depth+1)
				}
			}
		}
		walk(in.Tree, 0)
		b.WriteString("\n")
	}

	b.WriteString("## At-Risk & Behind Focus Items\n\n")
	var risks []string
	var collectRisks func(nodes []*AlignmentNode)
	collectRisks = func(nodes []*AlignmentNode) {
		for _, n := range nodes {
			if n.State == okrv1alpha1.ObjectiveStateAtRisk || n.State == okrv1alpha1.ObjectiveStateBehind {
				risks = append(risks, fmt.Sprintf("- **Objective:** %s (`%s`) — %d%% · Team: %s · Owner: %s",
					sanitizeInlineMD(n.Title), n.State, n.ProgressPct, fallbackStr(n.Team, "Unassigned"), fallbackStr(n.Owner, "Unassigned")))
			}
			for _, kr := range n.KeyResults {
				if kr.Status == okrv1alpha1.KRStatusAtRisk || kr.Status == okrv1alpha1.KRStatusBehind {
					risks = append(risks, fmt.Sprintf("- **KR:** %s (`%s`) — %d%% vs %d%% pace · Owner: %s",
						sanitizeInlineMD(kr.Title), kr.Status, kr.ProgressPct, in.ElapsedPct, fallbackStr(kr.Owner, "Unassigned")))
				}
			}
			collectRisks(n.Children)
		}
	}
	collectRisks(in.Tree)
	if len(risks) == 0 {
		b.WriteString("All tracked objectives and key results are currently on pace or completed.\n\n")
	} else {
		b.WriteString(strings.Join(risks, "\n") + "\n\n")
	}

	b.WriteString("## Next Steps & Decisions\n\n")
	b.WriteString("- Confirm mitigation owners and weekly check-in dates for every at-risk or behind item.\n")
	b.WriteString("- Align next cycle's top company priorities against live CRM, Helpdesk, Experiments, and Engineering signals.\n")
	return b.String()
}

// ObjectiveQBRInput captures everything needed to render an Objective QBR readout.
type ObjectiveQBRInput struct {
	Objective   ObjectiveSummary
	ElapsedPct  int
	KeyResults  []KeyResultSummary
	Checkins    []Checkin
	GeneratedAt time.Time
}

// BuildObjectiveQBRMarkdown formats a focused QBR readout for a single Objective.
func BuildObjectiveQBRMarkdown(in ObjectiveQBRInput) string {
	ts := in.GeneratedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	o := in.Objective
	var b strings.Builder
	fmt.Fprintf(&b, "# Objective QBR Readout — %s\n\n", sanitizeInlineMD(o.Title))
	fmt.Fprintf(&b, "_Generated %s · Cycle: `%s` · Level: `%s` · State: `%s`_\n\n",
		ts.Format("2006-01-02 15:04 UTC"), o.CycleRef, o.Level, o.State)
	if o.Description != "" {
		fmt.Fprintf(&b, "> %s\n\n", strings.ReplaceAll(o.Description, "\n", "\n> "))
	}

	fmt.Fprintf(&b, "**Progress:** %d%% (cycle pace: %d%%) · **Confidence:** `%s` · **Team:** %s · **Owner:** %s\n\n",
		o.ProgressPct, in.ElapsedPct, o.Confidence, fallbackStr(o.Team, "Unassigned"), fallbackStr(o.Owner, "Unassigned"))

	b.WriteString("## Key Results Ledger\n\n")
	if len(in.KeyResults) == 0 {
		b.WriteString("_No key results attached to this objective._\n\n")
	} else {
		b.WriteString("| Key Result | Current | Target | Progress | Status | Confidence | Owner |\n")
		b.WriteString("| --- | ---: | ---: | ---: | --- | --- | --- |\n")
		for _, kr := range in.KeyResults {
			fmt.Fprintf(&b, "| %s | %s | %s | %d%% | %s | %s | %s |\n",
				escapeTableCell(kr.Title),
				FormatMetricValue(kr.MetricType, kr.CurrentValue),
				FormatMetricValue(kr.MetricType, kr.TargetValue),
				kr.ProgressPct, kr.Status, kr.Confidence, fallbackStr(kr.Owner, "Unassigned"))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Recent Check-in Highlights\n\n")
	if len(in.Checkins) == 0 {
		b.WriteString("_No check-ins recorded yet._\n")
	} else {
		limit := len(in.Checkins)
		if limit > 10 {
			limit = 10
		}
		for _, c := range in.Checkins[:limit] {
			note := strings.TrimSpace(c.Note)
			if note == "" {
				note = "(no note)"
			}
			fmt.Fprintf(&b, "- **%s** · `%s` → %d%% (`%s`) — %s\n",
				c.CreatedAt.UTC().Format("2006-01-02"),
				c.KRName, c.ProgressPct, c.Confidence, sanitizeInlineMD(note))
		}
	}
	return b.String()
}

func sanitizeInlineMD(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
}

func escapeTableCell(s string) string {
	return strings.ReplaceAll(sanitizeInlineMD(s), "|", `\|`)
}

func fallbackStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
