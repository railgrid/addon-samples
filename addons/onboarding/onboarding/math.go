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

// Package onboarding contains the domain rules, exact integer math, CSV
// export, and Postgres storage for onboarding playbooks and materialized
// checklist tasks.
package onboarding

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
)

const DateLayout = "2006-01-02"

// Ordered phases in an onboarding timeline.
var Phases = []string{"pre_start", "day_1", "week_1", "day_30", "day_90"}

// Allowed enums.
var (
	ValidKinds = map[string]bool{
		"employee":   true,
		"customer":   true,
		"contractor": true,
		"partner":    true,
	}
	ValidPhases = map[string]bool{
		"pre_start": true,
		"day_1":     true,
		"week_1":    true,
		"day_30":    true,
		"day_90":    true,
	}
	ValidJourneyStates = map[string]bool{
		"planned":   true,
		"active":    true,
		"completed": true,
		"paused":    true,
		"cancelled": true,
	}
	ValidTaskStatuses = map[string]bool{
		"pending":     true,
		"in_progress": true,
		"completed":   true,
		"skipped":     true,
	}
	// ErrOverrideRequired is returned when skipping a required task or
	// completing a journey with required tasks remaining without an explicit
	// overrideReason.
	ErrOverrideRequired = errors.New("overrideReason is required")
	// ErrNotFound is returned when a task row does not exist in the workspace.
	ErrNotFound = errors.New("task not found")
	// ErrBadInput is returned when caller input violates domain rules.
	ErrBadInput = errors.New("invalid input")
)

var dnsLabelPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// Task is one materialized checklist row for an OnboardingJourney.
type Task struct {
	ID            string     `json:"id"`
	JourneyUID    string     `json:"journeyUid"`
	JourneyName   string     `json:"journeyName"`
	PlanName      string     `json:"planName"`
	SortOrder     int32      `json:"sortOrder"`
	TaskKey       string     `json:"taskKey"`
	Title         string     `json:"title"`
	Description   string     `json:"description,omitempty"`
	Phase         string     `json:"phase"`
	OwnerRole     string     `json:"ownerRole"`
	AssigneeEmail string     `json:"assigneeEmail,omitempty"`
	DueDate       string     `json:"dueDate"`
	Required      bool       `json:"required"`
	LinkURL       string     `json:"linkUrl,omitempty"`
	Status        string     `json:"status"`
	CompletedBy   string     `json:"completedBy,omitempty"`
	CompletedAt   *time.Time `json:"completedAt,omitempty"`
	Note          string     `json:"note,omitempty"`
	DaysOverdue   int32      `json:"daysOverdue"`
	IsOverdue     bool       `json:"isOverdue"`
}

// JourneyMetrics holds exact integer progress counts derived from tasks.
type JourneyMetrics struct {
	TotalTasks        int32 `json:"totalTasks"`
	CompletedTasks    int32 `json:"completedTasks"`
	SkippedTasks      int32 `json:"skippedTasks"`
	PendingTasks      int32 `json:"pendingTasks"`
	InProgressTasks   int32 `json:"inProgressTasks"`
	OverdueTasks      int32 `json:"overdueTasks"`
	RequiredOverdue   int32 `json:"requiredOverdue"`
	DueWithin7Days    int32 `json:"dueWithin7Days"`
	RequiredRemaining int32 `json:"requiredRemaining"`
	ProgressBps       int64 `json:"progressBps"`
	OnTimeDoneCount   int32 `json:"onTimeDoneCount"`
	DoneCount         int32 `json:"doneCount"`
	OnTimeBps         int64 `json:"onTimeBps"`
}

// PhaseSummary holds aggregated progress counts across one or more journeys.
type PhaseSummary struct {
	Phase          string `json:"phase"`
	TotalTasks     int32  `json:"totalTasks"`
	CompletedTasks int32  `json:"completedTasks"`
	SkippedTasks   int32  `json:"skippedTasks"`
	PendingTasks   int32  `json:"pendingTasks"`
	OverdueTasks   int32  `json:"overdueTasks"`
	ProgressBps    int64  `json:"progressBps"`
}

// JourneyHealth computes the health status for one journey: on_track, at_risk, or blocked.
func JourneyHealth(metrics JourneyMetrics, state string) string {
	s := strings.ToLower(strings.TrimSpace(state))
	if s == "paused" || s == "cancelled" {
		return "blocked"
	}
	if s == "completed" {
		return "on_track"
	}
	if metrics.RequiredOverdue > 0 || metrics.OverdueTasks >= 2 {
		return "blocked"
	}
	if metrics.OverdueTasks == 1 || (metrics.DueWithin7Days >= 3 && metrics.ProgressBps < 5000) {
		return "at_risk"
	}
	return "on_track"
}

// SummarizePhases aggregates task progress by canonical phase order.
func SummarizePhases(tasks []Task, today time.Time) []PhaseSummary {
	grouped := make(map[string][]Task, len(Phases))
	for _, t := range tasks {
		p := defaultPhase(t.Phase)
		grouped[p] = append(grouped[p], t)
	}
	out := make([]PhaseSummary, 0, len(Phases))
	for _, p := range Phases {
		m := SummarizeTasks(grouped[p], today)
		out = append(out, PhaseSummary{
			Phase:          p,
			TotalTasks:     m.TotalTasks,
			CompletedTasks: m.CompletedTasks,
			SkippedTasks:   m.SkippedTasks,
			PendingTasks:   m.PendingTasks,
			OverdueTasks:   m.OverdueTasks,
			ProgressBps:    m.ProgressBps,
		})
	}
	return out
}

// PhaseOrder returns the canonical timeline index for an onboarding phase.
func PhaseOrder(phase string) int {
	for i, p := range Phases {
		if p == phase {
			return i
		}
	}
	return len(Phases)
}

// IsValidDNSLabel checks whether s is a single lowercase RFC 1123 DNS label.
func IsValidDNSLabel(s string) bool {
	return len(s) > 0 && len(s) <= 63 && dnsLabelPattern.MatchString(s)
}

// Slugify converts a display name into a valid lowercase DNS label.
func Slugify(raw string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "journey"
	}
	return out
}

// TodayUTC returns the UTC calendar date midnight for now.
func TodayUTC(now time.Time) time.Time {
	u := now.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// ParseDate parses a strict YYYY-MM-DD UTC calendar date.
func ParseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: date %q must be YYYY-MM-DD", ErrBadInput, s)
	}
	if t.Format(DateLayout) != s {
		return time.Time{}, fmt.Errorf("%w: date %q must be YYYY-MM-DD", ErrBadInput, s)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
}

// FormatDate formats a UTC time as YYYY-MM-DD.
func FormatDate(t time.Time) string {
	return t.UTC().Format(DateLayout)
}

// DueDate computes startDate + dayOffset using pure UTC calendar arithmetic.
func DueDate(startDate string, dayOffset int32) (time.Time, error) {
	start, err := ParseDate(startDate)
	if err != nil {
		return time.Time{}, err
	}
	return start.AddDate(0, 0, int(dayOffset)), nil
}

// TargetDateForPlan returns startDate + durationDays as YYYY-MM-DD.
func TargetDateForPlan(startDate string, durationDays int32) (string, error) {
	if durationDays <= 0 {
		durationDays = 30
	}
	due, err := DueDate(startDate, durationDays)
	if err != nil {
		return "", err
	}
	return FormatDate(due), nil
}

// IsTerminalTaskStatus reports whether a task status is finished.
func IsTerminalTaskStatus(status string) bool {
	return status == "completed" || status == "skipped"
}

// DaysBetween returns whole UTC calendar days from a to b (b - a).
func DaysBetween(a, b time.Time) int32 {
	ua := TodayUTC(a)
	ub := TodayUTC(b)
	return int32(ub.Sub(ua) / (24 * time.Hour))
}

// DaysOverdue returns how many whole UTC calendar days a non-terminal task is
// past dueDate relative to today. Returns 0 when finished or not yet overdue.
func DaysOverdue(dueDate, today time.Time, status string) int32 {
	if IsTerminalTaskStatus(status) {
		return 0
	}
	diff := DaysBetween(dueDate, today)
	if diff <= 0 {
		return 0
	}
	return diff
}

// ProgressBps returns exact integer basis points (0..10000) for
// (completed + skipped) * 10000 / total.
func ProgressBps(completed, skipped, total int32) int64 {
	if total <= 0 {
		return 0
	}
	done := int64(completed) + int64(skipped)
	if done < 0 {
		return 0
	}
	if done > int64(total) {
		done = int64(total)
	}
	return (done * 10000) / int64(total)
}

// AvgBps computes the integer arithmetic mean of basis point values.
func AvgBps(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	var sum int64
	for _, v := range values {
		sum += v
	}
	return sum / int64(len(values))
}

// AvgDaysToComplete computes the integer mean of completion durations in days.
func AvgDaysToComplete(durations []int32) int32 {
	if len(durations) == 0 {
		return 0
	}
	var sum int64
	for _, d := range durations {
		if d < 0 {
			d = 0
		}
		sum += int64(d)
	}
	return int32(sum / int64(len(durations)))
}

// ResolveAssignee maps a template ownerRole to a concrete email when possible.
func ResolveAssignee(ownerRole, subjectEmail, managerEmail, buddyEmail, planOwnerEmail string) string {
	role := strings.ToLower(strings.TrimSpace(ownerRole))
	switch {
	case strings.Contains(role, "new hire"), strings.Contains(role, "hire"),
		strings.Contains(role, "employee"), strings.Contains(role, "customer"),
		strings.Contains(role, "contractor"), strings.Contains(role, "partner"),
		strings.Contains(role, "champion"), strings.Contains(role, "subject"):
		return strings.TrimSpace(subjectEmail)
	case strings.Contains(role, "manager"), strings.Contains(role, "account owner"),
		strings.Contains(role, "csm"), strings.Contains(role, "cs"),
		strings.Contains(role, "lead"):
		if m := strings.TrimSpace(managerEmail); m != "" {
			return m
		}
		return strings.TrimSpace(planOwnerEmail)
	case strings.Contains(role, "buddy"), strings.Contains(role, "mentor"),
		strings.Contains(role, "se"), strings.Contains(role, "solutions"),
		strings.Contains(role, "implementation"):
		if b := strings.TrimSpace(buddyEmail); b != "" {
			return b
		}
		return strings.TrimSpace(managerEmail)
	default:
		if p := strings.TrimSpace(planOwnerEmail); p != "" {
			return p
		}
		return strings.TrimSpace(managerEmail)
	}
}

// ValidateLinkURL allows empty strings or http/https URLs only.
func ValidateLinkURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: invalid linkUrl %q", ErrBadInput, raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: linkUrl %q must use http or https scheme with host", ErrBadInput, raw)
	}
	return nil
}

// SanitizeCSVField neutralizes spreadsheet formula injection (CWE-1236)
// before RFC-4180 CSV encoding.
func SanitizeCSVField(s string) string {
	if s == "" {
		return ""
	}
	first := s[0]
	if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' || first == '\n' {
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t")
	if trimmed != "" {
		tf := trimmed[0]
		if tf == '=' || tf == '+' || tf == '-' || tf == '@' {
			return "'" + s
		}
	}
	return s
}

// MaterializeTasks expands an OnboardingPlan's template tasks into concrete
// journey tasks sorted by phase, dayOffset, and original order.
func MaterializeTasks(journey *onboardingv1alpha1.OnboardingJourney, plan *onboardingv1alpha1.OnboardingPlan) ([]Task, error) {
	if journey == nil || plan == nil {
		return nil, fmt.Errorf("%w: journey and plan are required", ErrBadInput)
	}
	if _, err := ParseDate(journey.Spec.StartDate); err != nil {
		return nil, err
	}
	type indexed struct {
		idx  int
		task onboardingv1alpha1.PlanTask
	}
	items := make([]indexed, 0, len(plan.Spec.Tasks))
	for i, pt := range plan.Spec.Tasks {
		items = append(items, indexed{idx: i, task: pt})
	}
	sort.SliceStable(items, func(i, j int) bool {
		pi := PhaseOrder(defaultPhase(items[i].task.Phase))
		pj := PhaseOrder(defaultPhase(items[j].task.Phase))
		if pi != pj {
			return pi < pj
		}
		if items[i].task.DayOffset != items[j].task.DayOffset {
			return items[i].task.DayOffset < items[j].task.DayOffset
		}
		return items[i].idx < items[j].idx
	})
	out := make([]Task, 0, len(items))
	for i, item := range items {
		pt := item.task
		phase := defaultPhase(pt.Phase)
		if !ValidPhases[phase] {
			return nil, fmt.Errorf("%w: invalid task phase %q", ErrBadInput, phase)
		}
		if err := ValidateLinkURL(pt.LinkURL); err != nil {
			return nil, err
		}
		due, err := DueDate(journey.Spec.StartDate, pt.DayOffset)
		if err != nil {
			return nil, err
		}
		assignee := ResolveAssignee(
			pt.OwnerRole,
			journey.Spec.SubjectEmail,
			journey.Spec.ManagerEmail,
			journey.Spec.BuddyEmail,
			plan.Spec.OwnerEmail,
		)
		taskID := fmt.Sprintf("%s:%s", string(journey.UID), pt.ID)
		out = append(out, Task{
			ID:            taskID,
			JourneyUID:    string(journey.UID),
			JourneyName:   journey.Name,
			PlanName:      plan.Name,
			SortOrder:     int32(i),
			TaskKey:       pt.ID,
			Title:         pt.Title,
			Description:   pt.Description,
			Phase:         phase,
			OwnerRole:     pt.OwnerRole,
			AssigneeEmail: assignee,
			DueDate:       FormatDate(due),
			Required:      pt.Required,
			LinkURL:       strings.TrimSpace(pt.LinkURL),
			Status:        "pending",
		})
	}
	return out, nil
}

func defaultPhase(phase string) string {
	if strings.TrimSpace(phase) == "" {
		return "day_1"
	}
	return strings.TrimSpace(phase)
}

// EnrichTaskOverdue populates DaysOverdue and IsOverdue relative to today.
func EnrichTaskOverdue(t *Task, today time.Time) {
	due, err := ParseDate(t.DueDate)
	if err != nil {
		t.DaysOverdue = 0
		t.IsOverdue = false
		return
	}
	d := DaysOverdue(due, today, t.Status)
	t.DaysOverdue = d
	t.IsOverdue = d > 0
}

// SummarizeTasks derives exact integer JourneyMetrics from materialized tasks.
func SummarizeTasks(tasks []Task, today time.Time) JourneyMetrics {
	var m JourneyMetrics
	m.TotalTasks = int32(len(tasks))
	weekHorizon := TodayUTC(today).AddDate(0, 0, 7)
	for i := range tasks {
		t := tasks[i]
		due, dueErr := ParseDate(t.DueDate)
		switch t.Status {
		case "completed":
			m.CompletedTasks++
			m.DoneCount++
			if dueErr == nil && t.CompletedAt != nil {
				if !TodayUTC(*t.CompletedAt).After(due) {
					m.OnTimeDoneCount++
				}
			}
		case "skipped":
			m.SkippedTasks++
			m.DoneCount++
		case "in_progress":
			m.PendingTasks++
			m.InProgressTasks++
			if t.Required {
				m.RequiredRemaining++
			}
		default:
			m.PendingTasks++
			if t.Required {
				m.RequiredRemaining++
			}
		}
		if !IsTerminalTaskStatus(t.Status) && dueErr == nil {
			if DaysOverdue(due, today, t.Status) > 0 {
				m.OverdueTasks++
				if t.Required {
					m.RequiredOverdue++
				}
			} else if !due.After(weekHorizon) {
				m.DueWithin7Days++
			}
		}
	}
	m.ProgressBps = ProgressBps(m.CompletedTasks, m.SkippedTasks, m.TotalTasks)
	if m.DoneCount > 0 {
		m.OnTimeBps = (int64(m.OnTimeDoneCount) * 10000) / int64(m.DoneCount)
	}
	return m
}

// BuildCSV produces an RFC-4180 CSV export of journeys and their task progress
// with CWE-1236 spreadsheet formula neutralization on all text fields.
func BuildCSV(journeys []onboardingv1alpha1.OnboardingJourney, tasksByJourney map[string][]Task, today time.Time) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"journey_name",
		"plan_ref",
		"subject_name",
		"subject_email",
		"kind",
		"department",
		"manager_email",
		"buddy_email",
		"state",
		"start_date",
		"target_date",
		"total_tasks",
		"completed_tasks",
		"skipped_tasks",
		"pending_tasks",
		"overdue_tasks",
		"required_remaining",
		"progress_bps",
		"task_key",
		"task_phase",
		"task_title",
		"task_owner_role",
		"task_assignee",
		"task_due_date",
		"task_required",
		"task_status",
		"task_days_overdue",
		"task_note",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	sorted := make([]onboardingv1alpha1.OnboardingJourney, len(journeys))
	copy(sorted, journeys)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Spec.StartDate != sorted[j].Spec.StartDate {
			return sorted[i].Spec.StartDate > sorted[j].Spec.StartDate
		}
		return sorted[i].Name < sorted[j].Name
	})
	for _, j := range sorted {
		tasks := tasksByJourney[string(j.UID)]
		if len(tasks) == 0 {
			tasks = tasksByJourney[j.Name]
		}
		metrics := SummarizeTasks(tasks, today)
		base := []string{
			SanitizeCSVField(j.Name),
			SanitizeCSVField(j.Spec.PlanRef),
			SanitizeCSVField(j.Spec.SubjectName),
			SanitizeCSVField(j.Spec.SubjectEmail),
			SanitizeCSVField(j.Spec.Kind),
			SanitizeCSVField(j.Spec.Department),
			SanitizeCSVField(j.Spec.ManagerEmail),
			SanitizeCSVField(j.Spec.BuddyEmail),
			SanitizeCSVField(j.Spec.State),
			SanitizeCSVField(j.Spec.StartDate),
			SanitizeCSVField(j.Spec.TargetDate),
			strconv.FormatInt(int64(metrics.TotalTasks), 10),
			strconv.FormatInt(int64(metrics.CompletedTasks), 10),
			strconv.FormatInt(int64(metrics.SkippedTasks), 10),
			strconv.FormatInt(int64(metrics.PendingTasks), 10),
			strconv.FormatInt(int64(metrics.OverdueTasks), 10),
			strconv.FormatInt(int64(metrics.RequiredRemaining), 10),
			strconv.FormatInt(metrics.ProgressBps, 10),
		}
		if len(tasks) == 0 {
			row := append(append([]string{}, base...), "", "", "", "", "", "", "", "", "0", "")
			if err := w.Write(row); err != nil {
				return nil, err
			}
			continue
		}
		for _, t := range tasks {
			tc := t
			EnrichTaskOverdue(&tc, today)
			reqStr := "false"
			if tc.Required {
				reqStr = "true"
			}
			row := append(append([]string{}, base...),
				SanitizeCSVField(tc.TaskKey),
				SanitizeCSVField(tc.Phase),
				SanitizeCSVField(tc.Title),
				SanitizeCSVField(tc.OwnerRole),
				SanitizeCSVField(tc.AssigneeEmail),
				SanitizeCSVField(tc.DueDate),
				reqStr,
				SanitizeCSVField(tc.Status),
				strconv.FormatInt(int64(tc.DaysOverdue), 10),
				SanitizeCSVField(tc.Note),
			)
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
