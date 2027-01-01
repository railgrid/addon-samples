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

// Package okrs holds the OKR add-on's domain math (progress, rollups, pace,
// alignment tree) and all workspace-scoped PostgreSQL queries.
package okrs

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
)

// WeightedKR pairs a key result's computed progress and confidence with its weight.
type WeightedKR struct {
	ProgressPct int
	Weight      int
	Confidence  string
}

// ComputeProgressPct calculates 0..100 progress for both increasing targets
// (e.g. 0 -> 100) and decreasing targets (e.g. latency 500 -> 100).
// Uses big.Int arithmetic to prevent int64 overflow on large currency values.
func ComputeProgressPct(metricType string, start, target, current int64) int {
	if metricType == okrv1alpha1.MetricTypeBoolean {
		if target == start {
			if current == target {
				return 100
			}
			return 0
		}
		if target > start {
			if current >= target {
				return 100
			}
			return 0
		}
		if current <= target {
			return 100
		}
		return 0
	}

	if start == target {
		if current == target {
			return 100
		}
		return 0
	}

	var num, den *big.Int
	if target > start {
		// Increasing target.
		if current <= start {
			return 0
		}
		if current >= target {
			return 100
		}
		num = new(big.Int).Sub(big.NewInt(current), big.NewInt(start))
		den = new(big.Int).Sub(big.NewInt(target), big.NewInt(start))
	} else {
		// Decreasing target (e.g. p99 latency 500ms -> 100ms).
		if current >= start {
			return 0
		}
		if current <= target {
			return 100
		}
		num = new(big.Int).Sub(big.NewInt(start), big.NewInt(current))
		den = new(big.Int).Sub(big.NewInt(start), big.NewInt(target))
	}

	// Rounded integer percentage: (num*100 + den/2) / den
	scaled := new(big.Int).Mul(num, big.NewInt(100))
	half := new(big.Int).Quo(den, big.NewInt(2))
	scaled.Add(scaled, half)
	pct := new(big.Int).Quo(scaled, den).Int64()
	return clampPct(int(pct))
}

// RollupObjectiveProgress computes the weighted mean progress (0..100) across child KRs.
func RollupObjectiveProgress(krs []WeightedKR) int {
	if len(krs) == 0 {
		return 0
	}
	var totalWeighted, totalWeight int64
	for _, kr := range krs {
		w := int64(kr.Weight)
		if w <= 0 {
			w = 1
		}
		totalWeighted += int64(clampPct(kr.ProgressPct)) * w
		totalWeight += w
	}
	if totalWeight == 0 {
		return 0
	}
	return clampPct(int((totalWeighted + totalWeight/2) / totalWeight))
}

// RollupConfidence aggregates KR confidence ratings using weights.
func RollupConfidence(krs []WeightedKR) string {
	if len(krs) == 0 {
		return okrv1alpha1.ConfidenceMedium
	}
	var totalScore, totalWeight int64
	for _, kr := range krs {
		w := int64(kr.Weight)
		if w <= 0 {
			w = 1
		}
		totalScore += confidenceScore(kr.Confidence) * w
		totalWeight += w
	}
	if totalWeight == 0 {
		return okrv1alpha1.ConfidenceMedium
	}
	// Scale by 10 to avoid float rounding: >=25 => high, >=15 => medium, else low.
	avg10 := (totalScore*10 + totalWeight/2) / totalWeight
	if avg10 >= 25 {
		return okrv1alpha1.ConfidenceHigh
	}
	if avg10 >= 15 {
		return okrv1alpha1.ConfidenceMedium
	}
	return okrv1alpha1.ConfidenceLow
}

func confidenceScore(c string) int64 {
	switch c {
	case okrv1alpha1.ConfidenceHigh:
		return 3
	case okrv1alpha1.ConfidenceLow:
		return 1
	default:
		return 2
	}
}

// ValidConfidence normalizes a confidence string or returns false if invalid.
func ValidConfidence(c string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "":
		return okrv1alpha1.ConfidenceMedium, true
	case okrv1alpha1.ConfidenceHigh:
		return okrv1alpha1.ConfidenceHigh, true
	case okrv1alpha1.ConfidenceMedium:
		return okrv1alpha1.ConfidenceMedium, true
	case okrv1alpha1.ConfidenceLow:
		return okrv1alpha1.ConfidenceLow, true
	default:
		return "", false
	}
}

// CycleElapsedPct returns how much of the [startsAt, endsAt] inclusive date range
// has elapsed as of now, clamped 0..100.
func CycleElapsedPct(startsAt, endsAt string, now time.Time) int {
	start, err := time.Parse("2006-01-02", startsAt)
	if err != nil {
		return 0
	}
	end, err := time.Parse("2006-01-02", endsAt)
	if err != nil {
		return 0
	}
	// Treat endsAt as inclusive through the end of that UTC day.
	endExclusive := end.Add(24 * time.Hour)
	if !endExclusive.After(start) {
		return 0
	}
	nowUTC := now.UTC()
	if !nowUTC.After(start) {
		return 0
	}
	if !nowUTC.Before(endExclusive) {
		return 100
	}
	elapsed := nowUTC.Sub(start)
	total := endExclusive.Sub(start)
	pct := (elapsed.Seconds() / total.Seconds()) * 100.0
	return clampPct(int(pct + 0.5))
}

// DeriveStatus classifies KR health by comparing actual progress against expected cycle pace.
func DeriveStatus(progressPct, elapsedPct int) string {
	p := clampPct(progressPct)
	e := clampPct(elapsedPct)
	if p >= 100 {
		return okrv1alpha1.KRStatusCompleted
	}
	if e <= 0 {
		return okrv1alpha1.KRStatusOnTrack
	}
	gap := e - p
	switch {
	case gap <= 10:
		return okrv1alpha1.KRStatusOnTrack
	case gap <= 25:
		return okrv1alpha1.KRStatusAtRisk
	default:
		return okrv1alpha1.KRStatusBehind
	}
}

// FormatMetricValue formats an int64 metric value for human-readable summaries.
func FormatMetricValue(metricType string, value int64) string {
	switch metricType {
	case okrv1alpha1.MetricTypePercent:
		return fmt.Sprintf("%d%%", value)
	case okrv1alpha1.MetricTypeCurrencyCents:
		neg := value < 0
		abs := value
		if neg {
			abs = -abs
		}
		dollars := abs / 100
		cents := abs % 100
		s := fmt.Sprintf("$%d.%02d", dollars, cents)
		if neg {
			return "-" + s
		}
		return s
	case okrv1alpha1.MetricTypeBoolean:
		if value != 0 {
			return "Done"
		}
		return "Not done"
	default:
		return fmt.Sprintf("%d", value)
	}
}

// KeyResultSummary is the read-model representation of a KeyResult in alignment trees.
type KeyResultSummary struct {
	Name          string     `json:"name"`
	UID           string     `json:"uid"`
	Title         string     `json:"title"`
	ObjectiveRef  string     `json:"objectiveRef"`
	CycleRef      string     `json:"cycleRef"`
	Owner         string     `json:"owner"`
	MetricType    string     `json:"metricType"`
	StartValue    int64      `json:"startValue"`
	TargetValue   int64      `json:"targetValue"`
	CurrentValue  int64      `json:"currentValue"`
	Weight        int32      `json:"weight"`
	Confidence    string     `json:"confidence"`
	ProgressPct   int        `json:"progressPct"`
	Status        string     `json:"status"`
	CheckinCount  int32      `json:"checkinCount"`
	LastCheckinAt *time.Time `json:"lastCheckinAt,omitempty"`
}

// ObjectiveSummary is the read-model representation of an Objective in alignment trees.
type ObjectiveSummary struct {
	Name               string     `json:"name"`
	UID                string     `json:"uid"`
	Title              string     `json:"title"`
	Description        string     `json:"description,omitempty"`
	CycleRef           string     `json:"cycleRef"`
	ParentObjectiveRef string     `json:"parentObjectiveRef,omitempty"`
	Owner              string     `json:"owner"`
	Team               string     `json:"team"`
	Level              string     `json:"level"`
	State              string     `json:"state"`
	ProgressPct        int        `json:"progressPct"`
	Confidence         string     `json:"confidence"`
	KeyResultCount     int        `json:"keyResultCount"`
	LastCheckinAt      *time.Time `json:"lastCheckinAt,omitempty"`
}

// AlignmentNode represents one objective in the hierarchical alignment tree.
type AlignmentNode struct {
	ObjectiveSummary
	KeyResults []KeyResultSummary `json:"keyResults"`
	Children   []*AlignmentNode   `json:"children"`
	CycleBreak bool               `json:"cycleBreak,omitempty"`
}

// BuildAlignmentTree links objectives into a cycle-safe company -> department -> team hierarchy
// with nested Key Results attached to each objective.
func BuildAlignmentTree(objectives []ObjectiveSummary, krs []KeyResultSummary) []*AlignmentNode {
	nodes := make(map[string]*AlignmentNode, len(objectives))
	for _, obj := range objectives {
		n := &AlignmentNode{
			ObjectiveSummary: obj,
			KeyResults:       []KeyResultSummary{},
			Children:         []*AlignmentNode{},
		}
		nodes[obj.Name] = n
	}

	// Attach KRs to their owning objectives.
	for _, kr := range krs {
		if parent, ok := nodes[kr.ObjectiveRef]; ok {
			parent.KeyResults = append(parent.KeyResults, kr)
		}
	}
	for _, n := range nodes {
		sort.Slice(n.KeyResults, func(i, j int) bool {
			if n.KeyResults[i].Title != n.KeyResults[j].Title {
				return n.KeyResults[i].Title < n.KeyResults[j].Title
			}
			return n.KeyResults[i].Name < n.KeyResults[j].Name
		})
	}

	// Determine safe parent edges with explicit cycle detection.
	parentOf := make(map[string]string, len(nodes))
	cycleBroken := make(map[string]bool)
	for _, obj := range objectives {
		p := obj.ParentObjectiveRef
		if p == "" {
			continue
		}
		if _, ok := nodes[p]; !ok {
			// Parent not in this filtered set; promote to root.
			continue
		}
		if p == obj.Name {
			cycleBroken[obj.Name] = true
			continue
		}
		parentOf[obj.Name] = p
	}

	// Detect cycles in deterministic name order by walking parentOf for each node.
	names := make([]string, 0, len(parentOf))
	for name := range parentOf {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		seen := map[string]bool{name: true}
		cur := parentOf[name]
		for cur != "" {
			if seen[cur] {
				delete(parentOf, name)
				cycleBroken[name] = true
				break
			}
			seen[cur] = true
			cur = parentOf[cur]
		}
	}

	roots := []*AlignmentNode{}
	for name, n := range nodes {
		if cycleBroken[name] {
			n.CycleBreak = true
		}
		if p, ok := parentOf[name]; ok {
			nodes[p].Children = append(nodes[p].Children, n)
		} else {
			roots = append(roots, n)
		}
	}

	sortNodes(roots)
	return roots
}

func sortNodes(list []*AlignmentNode) {
	sort.Slice(list, func(i, j int) bool {
		li, lj := levelRank(list[i].Level), levelRank(list[j].Level)
		if li != lj {
			return li < lj
		}
		if list[i].Title != list[j].Title {
			return list[i].Title < list[j].Title
		}
		return list[i].Name < list[j].Name
	})
	for _, n := range list {
		if len(n.Children) > 0 {
			sortNodes(n.Children)
		}
	}
}

func levelRank(level string) int {
	switch level {
	case okrv1alpha1.ObjectiveLevelCompany:
		return 0
	case okrv1alpha1.ObjectiveLevelDepartment:
		return 1
	default:
		return 2
	}
}

func clampPct(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}
