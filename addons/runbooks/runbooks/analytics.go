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

package runbooks

import (
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
)

// RunbookRollup holds computed status metrics for a Runbook CR.
type RunbookRollup struct {
	StepCount          int32
	ExecutionCount     int32
	SucceededCount     int32
	FailedCount        int32
	SuccessRateBps     int64
	AvgDurationMinutes int32
	LastExecutedAt     *metav1.Time
}

// ComputeRunbookRollup computes exact integer status counters for a Runbook
// across all RunbookExecutions referencing it.
func ComputeRunbookRollup(rb *runbooksv1alpha1.Runbook, executions []runbooksv1alpha1.RunbookExecution) RunbookRollup {
	out := RunbookRollup{
		StepCount: int32(len(rb.Spec.Steps)),
	}
	var terminal int64
	var totalDuration int64
	var timedCount int64
	var latest time.Time

	for i := range executions {
		exec := &executions[i]
		if exec.Spec.RunbookRef != rb.Name {
			continue
		}
		out.ExecutionCount++
		if exec.Spec.StartedAt != nil && exec.Spec.StartedAt.Time.After(latest) {
			latest = exec.Spec.StartedAt.Time
		} else if exec.Spec.StartedAt == nil && exec.CreationTimestamp.Time.After(latest) {
			latest = exec.CreationTimestamp.Time
		}
		switch exec.Spec.State {
		case runbooksv1alpha1.ExecutionStateCompleted:
			out.SucceededCount++
			terminal++
		case runbooksv1alpha1.ExecutionStateFailed, runbooksv1alpha1.ExecutionStateAborted:
			out.FailedCount++
			terminal++
		}
		if IsTerminalExecutionState(exec.Spec.State) {
			dur := exec.Status.DurationSeconds
			if dur == 0 && exec.Spec.StartedAt != nil && exec.Spec.FinishedAt != nil {
				dur = StepDurationSeconds(&exec.Spec.StartedAt.Time, &exec.Spec.FinishedAt.Time)
			}
			if dur > 0 {
				totalDuration += dur
				timedCount++
			}
		}
	}

	out.SuccessRateBps = SuccessRateBps(int64(out.SucceededCount), terminal)
	out.AvgDurationMinutes = AvgDurationMinutes(totalDuration, timedCount)
	if !latest.IsZero() {
		t := metav1.NewTime(latest.UTC())
		out.LastExecutedAt = &t
	}
	return out
}

// OverviewKPIs holds top-level dashboard metrics.
type OverviewKPIs struct {
	TotalRunbooks      int64 `json:"totalRunbooks"`
	ActiveRunbooks     int64 `json:"activeRunbooks"`
	RunningExecutions  int64 `json:"runningExecutions"`
	Executions30d      int64 `json:"executions30d"`
	Succeeded30d       int64 `json:"succeeded30d"`
	Failed30d          int64 `json:"failed30d"`
	SuccessRateBps     int64 `json:"successRateBps"`
	AvgDurationSeconds int64 `json:"avgDurationSeconds"`
	AvgDurationMinutes int32 `json:"avgDurationMinutes"`
}

// GroupReliability breaks down execution reliability by service or category.
type GroupReliability struct {
	Key                string `json:"key"`
	RunbookCount       int64  `json:"runbookCount"`
	ExecutionCount     int64  `json:"executionCount"`
	SucceededCount     int64  `json:"succeededCount"`
	FailedCount        int64  `json:"failedCount"`
	SuccessRateBps     int64  `json:"successRateBps"`
	AvgDurationSeconds int64  `json:"avgDurationSeconds"`
}

// HistoryItem is a flattened execution record enriched with parent Runbook metadata.
type HistoryItem struct {
	Name               string `json:"name"`
	UID                string `json:"uid,omitempty"`
	RunbookRef         string `json:"runbookRef"`
	RunbookTitle       string `json:"runbookTitle"`
	Title              string `json:"title"`
	Service            string `json:"service"`
	Severity           string `json:"severity"`
	Category           string `json:"category"`
	Environment        string `json:"environment"`
	State              string `json:"state"`
	IncidentRef        string `json:"incidentRef,omitempty"`
	TriggeredBy        string `json:"triggeredBy"`
	Summary            string `json:"summary,omitempty"`
	AbortReason        string `json:"abortReason,omitempty"`
	StartedAt          string `json:"startedAt"`
	FinishedAt         string `json:"finishedAt,omitempty"`
	TotalSteps         int32  `json:"totalSteps"`
	CompletedSteps     int32  `json:"completedSteps"`
	SkippedSteps       int32  `json:"skippedSteps"`
	FailedSteps        int32  `json:"failedSteps"`
	PendingSteps       int32  `json:"pendingSteps"`
	ProgressBps        int64  `json:"progressBps"`
	DurationSeconds    int64  `json:"durationSeconds"`
	EstimatedMinutes   int32  `json:"estimatedMinutes"`
	SLAVarianceSeconds int64  `json:"slaVarianceSeconds"`
	SLAVarianceBps     int64  `json:"slaVarianceBps"`
}

// RunbookSummary is a lightweight Runbook representation for overview lists.
type RunbookSummary struct {
	Name               string   `json:"name"`
	Title              string   `json:"title"`
	Service            string   `json:"service"`
	Owner              string   `json:"owner"`
	Severity           string   `json:"severity"`
	Category           string   `json:"category"`
	EstimatedMinutes   int32    `json:"estimatedMinutes"`
	StepCount          int32    `json:"stepCount"`
	Active             bool     `json:"active"`
	Version            int32    `json:"version"`
	ExecutionCount     int32    `json:"executionCount"`
	SucceededCount     int32    `json:"succeededCount"`
	FailedCount        int32    `json:"failedCount"`
	SuccessRateBps     int64    `json:"successRateBps"`
	AvgDurationMinutes int32    `json:"avgDurationMinutes"`
	LastExecutedAt     string   `json:"lastExecutedAt,omitempty"`
	Tags               []string `json:"tags,omitempty"`
}

// OverviewResponse is returned by GET .../overview.
type OverviewResponse struct {
	KPIs             OverviewKPIs       `json:"kpis"`
	ActiveExecutions []HistoryItem      `json:"activeExecutions"`
	ByService        []GroupReliability `json:"byService"`
	ByCategory       []GroupReliability `json:"byCategory"`
	RecentRunbooks   []RunbookSummary   `json:"recentRunbooks"`
}

// RunbookReliability summarizes reliability metrics per runbook.
type RunbookReliability struct {
	Name               string `json:"name"`
	Title              string `json:"title"`
	Service            string `json:"service"`
	Severity           string `json:"severity"`
	Category           string `json:"category"`
	ExecutionCount     int64  `json:"executionCount"`
	SucceededCount     int64  `json:"succeededCount"`
	FailedCount        int64  `json:"failedCount"`
	RunningCount       int64  `json:"runningCount"`
	SuccessRateBps     int64  `json:"successRateBps"`
	AvgDurationSeconds int64  `json:"avgDurationSeconds"`
	AvgDurationMinutes int32  `json:"avgDurationMinutes"`
	EstimatedMinutes   int32  `json:"estimatedMinutes"`
	SLAVarianceBps     int64  `json:"slaVarianceBps"`
	LastExecutedAt     string `json:"lastExecutedAt,omitempty"`
}

// HistoryFilter filters execution history lists.
type HistoryFilter struct {
	Runbook     string
	State       string
	Environment string
	Severity    string
	Service     string
	Category    string
	Query       string
	Limit       int
}

// HistoryResponse is returned by GET .../history.
type HistoryResponse struct {
	Executions  []HistoryItem        `json:"executions"`
	Reliability []RunbookReliability `json:"reliability"`
	Bottlenecks []StepBottleneck     `json:"bottlenecks"`
	TotalCount  int                  `json:"totalCount"`
}

// ExecutionDetailResponse is returned by GET .../execution-detail/<name>.
type ExecutionDetailResponse struct {
	Execution          runbooksv1alpha1.RunbookExecution `json:"execution"`
	Runbook            *runbooksv1alpha1.Runbook         `json:"runbook,omitempty"`
	Steps              []StepRun                         `json:"steps"`
	Progress           StepProgress                      `json:"progress"`
	ElapsedSeconds     int64                             `json:"elapsedSeconds"`
	EstimatedMinutes   int32                             `json:"estimatedMinutes"`
	SLAVarianceSeconds int64                             `json:"slaVarianceSeconds"`
	SLAVarianceBps     int64                             `json:"slaVarianceBps"`
}

func formatTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func executionStart(exec *runbooksv1alpha1.RunbookExecution) time.Time {
	if exec.Spec.StartedAt != nil && !exec.Spec.StartedAt.IsZero() {
		return exec.Spec.StartedAt.Time.UTC()
	}
	if !exec.CreationTimestamp.IsZero() {
		return exec.CreationTimestamp.Time.UTC()
	}
	return time.Time{}
}

func buildHistoryItem(exec *runbooksv1alpha1.RunbookExecution, rb *runbooksv1alpha1.Runbook, prog *StepProgress, now time.Time) HistoryItem {
	started := executionStart(exec)
	var finished *time.Time
	if exec.Spec.FinishedAt != nil && !exec.Spec.FinishedAt.IsZero() {
		t := exec.Spec.FinishedAt.Time.UTC()
		finished = &t
	}
	dur := ElapsedSeconds(ptrOrNil(started), finished, now)
	if IsTerminalExecutionState(exec.Spec.State) && exec.Status.DurationSeconds > 0 && finished == nil {
		dur = exec.Status.DurationSeconds
	}

	item := HistoryItem{
		Name:            exec.Name,
		UID:             string(exec.UID),
		RunbookRef:      exec.Spec.RunbookRef,
		Title:           exec.Spec.Title,
		Environment:     exec.Spec.Environment,
		State:           exec.Spec.State,
		IncidentRef:     exec.Spec.IncidentRef,
		TriggeredBy:     exec.Spec.TriggeredBy,
		Summary:         exec.Spec.Summary,
		AbortReason:     exec.Spec.AbortReason,
		StartedAt:       formatTime(ptrOrNil(started)),
		FinishedAt:      formatTime(finished),
		TotalSteps:      exec.Status.TotalSteps,
		CompletedSteps:  exec.Status.CompletedSteps,
		SkippedSteps:    exec.Status.SkippedSteps,
		FailedSteps:     exec.Status.FailedSteps,
		PendingSteps:    exec.Status.PendingSteps,
		ProgressBps:     exec.Status.ProgressBps,
		DurationSeconds: dur,
	}
	if prog != nil {
		item.TotalSteps = prog.TotalSteps
		item.CompletedSteps = prog.CompletedSteps
		item.SkippedSteps = prog.SkippedSteps
		item.FailedSteps = prog.FailedSteps
		item.PendingSteps = prog.PendingSteps
		item.ProgressBps = prog.ProgressBps
	}
	if rb != nil {
		item.RunbookTitle = rb.Spec.Title
		item.Service = rb.Spec.Service
		item.Severity = rb.Spec.Severity
		item.Category = rb.Spec.Category
		item.EstimatedMinutes = rb.Spec.EstimatedMinutes
		item.SLAVarianceSeconds = SLAVarianceSeconds(dur, rb.Spec.EstimatedMinutes)
		item.SLAVarianceBps = SLAVarianceBps(dur, rb.Spec.EstimatedMinutes)
	}
	return item
}

func ptrOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// BuildOverview computes workspace KPIs, active executions, reliability
// breakdowns, and recent runbook summaries.
func BuildOverview(rbs []runbooksv1alpha1.Runbook, execs []runbooksv1alpha1.RunbookExecution, stepStats map[string]StepProgress, now time.Time) OverviewResponse {
	rbByName := make(map[string]*runbooksv1alpha1.Runbook, len(rbs))
	for i := range rbs {
		rbByName[rbs[i].Name] = &rbs[i]
	}

	var kpis OverviewKPIs
	kpis.TotalRunbooks = int64(len(rbs))
	cutoff := now.Add(-30 * 24 * time.Hour)

	serviceAgg := make(map[string]*groupAgg)
	categoryAgg := make(map[string]*groupAgg)
	getAgg := func(m map[string]*groupAgg, key string) *groupAgg {
		if key == "" {
			key = "other"
		}
		a, ok := m[key]
		if !ok {
			a = &groupAgg{key: key}
			m[key] = a
		}
		return a
	}

	for i := range rbs {
		rb := &rbs[i]
		if rb.Spec.Active {
			kpis.ActiveRunbooks++
		}
		getAgg(serviceAgg, rb.Spec.Service).runbooks++
		getAgg(categoryAgg, rb.Spec.Category).runbooks++
	}

	var terminal30d, totalDur30d, timed30d int64
	active := []HistoryItem{}
	for i := range execs {
		exec := &execs[i]
		rb := rbByName[exec.Spec.RunbookRef]
		var prog *StepProgress
		if p, ok := stepStats[string(exec.UID)]; ok {
			cp := p
			prog = &cp
		}
		item := buildHistoryItem(exec, rb, prog, now)
		if exec.Spec.State == runbooksv1alpha1.ExecutionStateRunning {
			kpis.RunningExecutions++
			active = append(active, item)
		}
		started := executionStart(exec)
		if !started.IsZero() && !started.Before(cutoff) {
			kpis.Executions30d++
			if exec.Spec.State == runbooksv1alpha1.ExecutionStateCompleted {
				kpis.Succeeded30d++
				terminal30d++
			} else if exec.Spec.State == runbooksv1alpha1.ExecutionStateFailed || exec.Spec.State == runbooksv1alpha1.ExecutionStateAborted {
				kpis.Failed30d++
				terminal30d++
			}
			if IsTerminalExecutionState(exec.Spec.State) && item.DurationSeconds > 0 {
				totalDur30d += item.DurationSeconds
				timed30d++
			}
		}

		svcKey, catKey := "unassigned", "incident"
		if rb != nil {
			svcKey, catKey = rb.Spec.Service, rb.Spec.Category
		}
		for _, a := range []*groupAgg{getAgg(serviceAgg, svcKey), getAgg(categoryAgg, catKey)} {
			a.executions++
			if exec.Spec.State == runbooksv1alpha1.ExecutionStateCompleted {
				a.succeeded++
			} else if exec.Spec.State == runbooksv1alpha1.ExecutionStateFailed || exec.Spec.State == runbooksv1alpha1.ExecutionStateAborted {
				a.failed++
			}
			if IsTerminalExecutionState(exec.Spec.State) && item.DurationSeconds > 0 {
				a.totalDur += item.DurationSeconds
				a.timed++
			}
		}
	}

	kpis.SuccessRateBps = SuccessRateBps(kpis.Succeeded30d, terminal30d)
	kpis.AvgDurationSeconds = AvgDurationSeconds(totalDur30d, timed30d)
	kpis.AvgDurationMinutes = DurationMinutes(kpis.AvgDurationSeconds)

	sort.Slice(active, func(i, j int) bool {
		return active[i].StartedAt > active[j].StartedAt
	})

	summaries := make([]RunbookSummary, 0, len(rbs))
	for i := range rbs {
		rb := &rbs[i]
		rollup := ComputeRunbookRollup(rb, execs)
		last := ""
		if rollup.LastExecutedAt != nil {
			last = rollup.LastExecutedAt.Time.UTC().Format(time.RFC3339)
		}
		summaries = append(summaries, RunbookSummary{
			Name:               rb.Name,
			Title:              rb.Spec.Title,
			Service:            rb.Spec.Service,
			Owner:              rb.Spec.Owner,
			Severity:           rb.Spec.Severity,
			Category:           rb.Spec.Category,
			EstimatedMinutes:   rb.Spec.EstimatedMinutes,
			StepCount:          rollup.StepCount,
			Active:             rb.Spec.Active,
			Version:            rb.Spec.Version,
			ExecutionCount:     rollup.ExecutionCount,
			SucceededCount:     rollup.SucceededCount,
			FailedCount:        rollup.FailedCount,
			SuccessRateBps:     rollup.SuccessRateBps,
			AvgDurationMinutes: rollup.AvgDurationMinutes,
			LastExecutedAt:     last,
			Tags:               rb.Spec.Tags,
		})
	}
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].LastExecutedAt != summaries[j].LastExecutedAt {
			return summaries[i].LastExecutedAt > summaries[j].LastExecutedAt
		}
		return summaries[i].Title < summaries[j].Title
	})
	if len(summaries) > 12 {
		summaries = summaries[:12]
	}

	return OverviewResponse{
		KPIs:             kpis,
		ActiveExecutions: active,
		ByService:        finalizeGroups(serviceAgg),
		ByCategory:       finalizeGroups(categoryAgg),
		RecentRunbooks:   summaries,
	}
}

type groupAgg struct {
	key        string
	runbooks   int64
	executions int64
	succeeded  int64
	failed     int64
	totalDur   int64
	timed      int64
}

func finalizeGroups(m map[string]*groupAgg) []GroupReliability {
	out := make([]GroupReliability, 0, len(m))
	for _, a := range m {
		terminal := a.succeeded + a.failed
		out = append(out, GroupReliability{
			Key:                a.key,
			RunbookCount:       a.runbooks,
			ExecutionCount:     a.executions,
			SucceededCount:     a.succeeded,
			FailedCount:        a.failed,
			SuccessRateBps:     SuccessRateBps(a.succeeded, terminal),
			AvgDurationSeconds: AvgDurationSeconds(a.totalDur, a.timed),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ExecutionCount != out[j].ExecutionCount {
			return out[i].ExecutionCount > out[j].ExecutionCount
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// BuildExecutionDetail builds the enriched response for GET .../execution-detail/<name>.
func BuildExecutionDetail(rb *runbooksv1alpha1.Runbook, exec *runbooksv1alpha1.RunbookExecution, steps []StepRun, now time.Time) ExecutionDetailResponse {
	prog := ComputeProgress(steps)
	started := executionStart(exec)
	var finished *time.Time
	if exec.Spec.FinishedAt != nil && !exec.Spec.FinishedAt.IsZero() {
		t := exec.Spec.FinishedAt.Time.UTC()
		finished = &t
	}
	elapsed := ElapsedSeconds(ptrOrNil(started), finished, now)
	var est int32
	if rb != nil {
		est = rb.Spec.EstimatedMinutes
	}
	return ExecutionDetailResponse{
		Execution:          *exec,
		Runbook:            rb,
		Steps:              steps,
		Progress:           prog,
		ElapsedSeconds:     elapsed,
		EstimatedMinutes:   est,
		SLAVarianceSeconds: SLAVarianceSeconds(elapsed, est),
		SLAVarianceBps:     SLAVarianceBps(elapsed, est),
	}
}

// BuildReliabilityMetrics computes per-runbook reliability rows.
func BuildReliabilityMetrics(rbs []runbooksv1alpha1.Runbook, execs []runbooksv1alpha1.RunbookExecution, serviceFilter, categoryFilter string, now time.Time) []RunbookReliability {
	svc := strings.ToLower(strings.TrimSpace(serviceFilter))
	cat := strings.ToLower(strings.TrimSpace(categoryFilter))
	out := make([]RunbookReliability, 0, len(rbs))
	for i := range rbs {
		rb := &rbs[i]
		if svc != "" && strings.ToLower(rb.Spec.Service) != svc {
			continue
		}
		if cat != "" && strings.ToLower(rb.Spec.Category) != cat {
			continue
		}
		var execCount, succeeded, failed, running, totalDur, timed int64
		var latest time.Time
		for j := range execs {
			e := &execs[j]
			if e.Spec.RunbookRef != rb.Name {
				continue
			}
			execCount++
			st := executionStart(e)
			if st.After(latest) {
				latest = st
			}
			switch e.Spec.State {
			case runbooksv1alpha1.ExecutionStateCompleted:
				succeeded++
			case runbooksv1alpha1.ExecutionStateFailed, runbooksv1alpha1.ExecutionStateAborted:
				failed++
			case runbooksv1alpha1.ExecutionStateRunning:
				running++
			}
			if IsTerminalExecutionState(e.Spec.State) {
				var fin *time.Time
				if e.Spec.FinishedAt != nil && !e.Spec.FinishedAt.IsZero() {
					t := e.Spec.FinishedAt.Time.UTC()
					fin = &t
				}
				dur := ElapsedSeconds(ptrOrNil(st), fin, now)
				if dur > 0 {
					totalDur += dur
					timed++
				}
			}
		}
		avgSec := AvgDurationSeconds(totalDur, timed)
		last := ""
		if !latest.IsZero() {
			last = latest.UTC().Format(time.RFC3339)
		}
		out = append(out, RunbookReliability{
			Name:               rb.Name,
			Title:              rb.Spec.Title,
			Service:            rb.Spec.Service,
			Severity:           rb.Spec.Severity,
			Category:           rb.Spec.Category,
			ExecutionCount:     execCount,
			SucceededCount:     succeeded,
			FailedCount:        failed,
			RunningCount:       running,
			SuccessRateBps:     SuccessRateBps(succeeded, succeeded+failed),
			AvgDurationSeconds: avgSec,
			AvgDurationMinutes: DurationMinutes(avgSec),
			EstimatedMinutes:   rb.Spec.EstimatedMinutes,
			SLAVarianceBps:     SLAVarianceBps(avgSec, rb.Spec.EstimatedMinutes),
			LastExecutedAt:     last,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ExecutionCount != out[j].ExecutionCount {
			return out[i].ExecutionCount > out[j].ExecutionCount
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// BuildHistory filters executions and packages them with reliability metrics
// and Postgres step bottlenecks.
func BuildHistory(rbs []runbooksv1alpha1.Runbook, execs []runbooksv1alpha1.RunbookExecution, stepStats map[string]StepProgress, bottlenecks []StepBottleneck, f HistoryFilter, now time.Time) HistoryResponse {
	rbByName := make(map[string]*runbooksv1alpha1.Runbook, len(rbs))
	for i := range rbs {
		rbByName[rbs[i].Name] = &rbs[i]
	}

	q := strings.ToLower(strings.TrimSpace(f.Query))
	items := make([]HistoryItem, 0, len(execs))
	for i := range execs {
		exec := &execs[i]
		rb := rbByName[exec.Spec.RunbookRef]
		if f.Runbook != "" && exec.Spec.RunbookRef != f.Runbook {
			continue
		}
		if f.State != "" && exec.Spec.State != f.State {
			continue
		}
		if f.Environment != "" && exec.Spec.Environment != f.Environment {
			continue
		}
		if f.Severity != "" && (rb == nil || rb.Spec.Severity != f.Severity) {
			continue
		}
		if f.Service != "" && (rb == nil || !strings.EqualFold(rb.Spec.Service, f.Service)) {
			continue
		}
		if f.Category != "" && (rb == nil || !strings.EqualFold(rb.Spec.Category, f.Category)) {
			continue
		}
		var prog *StepProgress
		if p, ok := stepStats[string(exec.UID)]; ok {
			cp := p
			prog = &cp
		}
		item := buildHistoryItem(exec, rb, prog, now)
		if q != "" {
			haystack := strings.ToLower(strings.Join([]string{
				item.Name, item.Title, item.RunbookRef, item.RunbookTitle,
				item.Service, item.IncidentRef, item.TriggeredBy, item.Summary,
			}, " "))
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].StartedAt != items[j].StartedAt {
			return items[i].StartedAt > items[j].StartedAt
		}
		return items[i].Name > items[j].Name
	})

	total := len(items)
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	if len(items) > limit {
		items = items[:limit]
	}

	return HistoryResponse{
		Executions:  items,
		Reliability: BuildReliabilityMetrics(rbs, execs, f.Service, f.Category, now),
		Bottlenecks: bottlenecks,
		TotalCount:  total,
	}
}
