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

// Package approvals implements the multi-stage quorum evaluation engine, SLA
// and currency helpers, summary projections, and workspace-scoped PostgreSQL
// persistence for the approvals add-on.
package approvals

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Decision type constants matching the CHECK constraint in approval_decisions.
const (
	DecisionApproved  = "approved"
	DecisionRejected  = "rejected"
	DecisionEscalated = "escalated"
	DecisionCancelled = "cancelled"
	DecisionCommented = "commented"
)

// Sentinel domain errors returned by validation and voting checks.
var (
	ErrDuplicateVote    = errors.New("actor has already approved this stage")
	ErrNotPending       = errors.New("request is not in pending state")
	ErrCommentRequired  = errors.New("a rejection reason comment is required")
	ErrInvalidStage     = errors.New("request stage index is out of range for policy")
	ErrPolicyMissing    = errors.New("referenced approval policy was not found")
	ErrInvalidDecision  = errors.New("decision must be approve, reject, escalate, or cancel")
)

// ValidCategories lists accepted approval categories.
var ValidCategories = map[string]bool{
	"purchase":  true,
	"access":    true,
	"security":  true,
	"legal":     true,
	"headcount": true,
}

// ValidPriorities lists accepted request priorities.
var ValidPriorities = map[string]bool{
	approvalsv1alpha1.PriorityLow:    true,
	approvalsv1alpha1.PriorityNormal: true,
	approvalsv1alpha1.PriorityHigh:   true,
	approvalsv1alpha1.PriorityUrgent: true,
}

// ValidStates lists accepted request lifecycle states.
var ValidStates = map[string]bool{
	approvalsv1alpha1.StatePending:   true,
	approvalsv1alpha1.StateApproved:  true,
	approvalsv1alpha1.StateRejected:  true,
	approvalsv1alpha1.StateCancelled: true,
}

// Decision is one immutable row in approval_decisions.
type Decision struct {
	ID          string    `json:"id"`
	RequestUID  string    `json:"requestUid"`
	RequestName string    `json:"requestName"`
	StageKey    string    `json:"stageKey"`
	StageLabel  string    `json:"stageLabel"`
	Actor       string    `json:"actor"`
	Decision    string    `json:"decision"`
	Comment     string    `json:"comment"`
	CreatedAt   time.Time `json:"createdAt"`
}

// StageEvaluation summarizes quorum progress for a single policy stage.
type StageEvaluation struct {
	StageKey      string   `json:"stageKey"`
	StageLabel    string   `json:"stageLabel"`
	Approvals     int      `json:"approvals"`
	Required      int      `json:"required"`
	ApprovedBy    []string `json:"approvedBy"`
	RejectedBy    string   `json:"rejectedBy,omitempty"`
	QuorumReached bool     `json:"quorumReached"`
	Rejected      bool     `json:"rejected"`
}

// StageDecisionOutcome captures the state transition after evaluating a decision.
type StageDecisionOutcome struct {
	NextState      string          `json:"nextState"`
	NextStageIndex int             `json:"nextStageIndex"`
	Advanced       bool            `json:"advanced"`
	Completed      bool            `json:"completed"`
	Evaluation     StageEvaluation `json:"evaluation"`
}

// normalizeActor canonicalizes an actor identifier for duplicate vote checks.
func normalizeActor(actor string) string {
	return strings.ToLower(strings.TrimSpace(actor))
}

// HasActorApprovedStage reports whether actor already recorded an approved vote
// on the given stage key for the request.
func HasActorApprovedStage(decisions []Decision, stageKey, actor string) bool {
	target := normalizeActor(actor)
	if target == "" {
		return false
	}
	for _, d := range decisions {
		if d.StageKey == stageKey && d.Decision == DecisionApproved && normalizeActor(d.Actor) == target {
			return true
		}
	}
	return false
}

// EvaluateStage counts unique approved actors in stage and detects any rejection.
// If requestName is non-empty, only decisions matching that requestName are considered.
func EvaluateStage(stage approvalsv1alpha1.PolicyStage, decisions []Decision, requestName string) StageEvaluation {
	required := stage.Quorum
	if required < 1 {
		required = 1
	}
	eval := StageEvaluation{
		StageKey:   stage.Key,
		StageLabel: stage.Label,
		Required:   required,
		ApprovedBy: []string{},
	}
	seen := make(map[string]bool)
	for _, d := range decisions {
		if requestName != "" && d.RequestName != "" && d.RequestName != requestName {
			continue
		}
		if d.Decision == DecisionRejected && !eval.Rejected {
			eval.Rejected = true
			eval.RejectedBy = d.Actor
		}
		if d.StageKey != stage.Key || d.Decision != DecisionApproved {
			continue
		}
		key := normalizeActor(d.Actor)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		eval.ApprovedBy = append(eval.ApprovedBy, d.Actor)
	}
	sort.Strings(eval.ApprovedBy)
	eval.Approvals = len(eval.ApprovedBy)
	eval.QuorumReached = !eval.Rejected && eval.Approvals >= eval.Required
	return eval
}

// ResolveStageTransition computes the resulting request state and stage index
// given the policy stages, current stage index, and evaluated current stage.
func ResolveStageTransition(stages []approvalsv1alpha1.PolicyStage, currentStageIndex int, eval StageEvaluation) StageDecisionOutcome {
	out := StageDecisionOutcome{
		NextState:      approvalsv1alpha1.StatePending,
		NextStageIndex: currentStageIndex,
		Evaluation:     eval,
	}
	if eval.Rejected {
		out.NextState = approvalsv1alpha1.StateRejected
		out.Completed = true
		return out
	}
	if !eval.QuorumReached {
		return out
	}
	if currentStageIndex+1 < len(stages) {
		out.NextStageIndex = currentStageIndex + 1
		out.Advanced = true
		return out
	}
	out.NextState = approvalsv1alpha1.StateApproved
	out.Completed = true
	return out
}

// ParseTimestamp parses an RFC 3339 or RFC 3339 Nano timestamp string.
func ParseTimestamp(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// FormatTimestamp formats a timestamp as canonical UTC RFC 3339.
func FormatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// IsSLABreached returns true when a request is still pending past its dueAt timestamp.
func IsSLABreached(state, dueAt string, now time.Time) bool {
	if state != "" && state != approvalsv1alpha1.StatePending {
		return false
	}
	due, ok := ParseTimestamp(dueAt)
	if !ok {
		return false
	}
	return now.UTC().After(due)
}

// FormatCents formats an integer minor-unit currency value without floating-point math.
func FormatCents(cents int64, currency string) string {
	code := strings.ToUpper(strings.TrimSpace(currency))
	if code == "" {
		code = "USD"
	}
	neg := cents < 0
	abs := cents
	if neg {
		abs = -abs
	}
	symbol := ""
	switch code {
	case "USD":
		symbol = "$"
	case "EUR":
		symbol = "€"
	case "GBP":
		symbol = "£"
	}
	whole := abs / 100
	frac := abs % 100
	wholeStr := formatWithCommas(whole)
	sign := ""
	if neg {
		sign = "-"
	}
	if code == "JPY" {
		return fmt.Sprintf("%s¥%s", sign, formatWithCommas(abs))
	}
	if symbol != "" {
		return fmt.Sprintf("%s%s%s.%02d", sign, symbol, wholeStr, frac)
	}
	return fmt.Sprintf("%s%s.%02d %s", sign, wholeStr, frac, code)
}

func formatWithCommas(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// AverageTurnaroundHours computes average resolution time in hours (rounded to 1 decimal)
// across resolved (approved or rejected) requests that have valid submittedAt and resolvedAt timestamps.
func AverageTurnaroundHours(requests []approvalsv1alpha1.ApprovalRequest) float64 {
	var totalSeconds int64
	var count int64
	for _, req := range requests {
		if req.Spec.State != approvalsv1alpha1.StateApproved && req.Spec.State != approvalsv1alpha1.StateRejected {
			continue
		}
		start, ok1 := ParseTimestamp(req.Spec.SubmittedAt)
		end, ok2 := ParseTimestamp(req.Spec.ResolvedAt)
		if !ok1 || !ok2 || end.Before(start) {
			continue
		}
		totalSeconds += int64(end.Sub(start).Seconds())
		count++
	}
	if count == 0 {
		return 0
	}
	hours := float64(totalSeconds) / float64(count) / 3600.0
	return math.Round(hours*10) / 10
}

// NewDecisionID returns a unique time-sortable random identifier for a decision row.
func NewDecisionID(now time.Time) string {
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("dec-%d-%s", now.UTC().UnixMilli(), hex.EncodeToString(buf))
}

// RequestMetrics aggregates decision data derived from PostgreSQL for one request.
type RequestMetrics struct {
	DecisionCount int
	Escalated     bool
	Decisions     []Decision
}

// SummarizeDecisions groups decision rows by request_uid.
func SummarizeDecisions(all []Decision) map[string]RequestMetrics {
	out := make(map[string]RequestMetrics)
	for _, d := range all {
		m := out[d.RequestUID]
		m.DecisionCount++
		if d.Decision == DecisionEscalated {
			m.Escalated = true
		}
		m.Decisions = append(m.Decisions, d)
		out[d.RequestUID] = m
	}
	return out
}

// InsertDecision appends one immutable decision row inside the caller's workspace.
func InsertDecision(ctx context.Context, ws database.Workspace, d Decision) error {
	if d.ID == "" {
		d.ID = NewDecisionID(time.Now())
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	_, err := ws.Exec(ctx, `INSERT INTO approval_decisions
		(workspace, id, request_uid, request_name, stage_key, stage_label, actor, decision, comment, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		d.ID, d.RequestUID, d.RequestName, d.StageKey, d.StageLabel, d.Actor, d.Decision, d.Comment, d.CreatedAt.UTC())
	return err
}

// ListDecisionsForRequest returns all immutable decisions for a single request UID, oldest first.
func ListDecisionsForRequest(ctx context.Context, ws database.Workspace, requestUID string) ([]Decision, error) {
	rows, err := ws.Query(ctx, `SELECT id, request_uid, request_name, stage_key, stage_label, actor, decision, comment, created_at
		FROM approval_decisions
		WHERE workspace = $1 AND request_uid = $2
		ORDER BY created_at ASC, id ASC`, requestUID)
	if err != nil {
		return nil, err
	}
	return scanDecisions(rows)
}

// EscapeLike escapes SQL LIKE pattern wildcards (\, %, _) using backslash.
func EscapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// SanitizeCSVCell neutralizes spreadsheet formula injection triggers (=, +, -, @,
// tab, CR, LF, and leading whitespace followed by any trigger character).
func SanitizeCSVCell(raw string) string {
	if raw == "" {
		return ""
	}
	first := raw[0]
	if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' || first == '\n' {
		return "'" + raw
	}
	trimmed := strings.TrimLeft(raw, " \t\r\n")
	if trimmed != "" && len(trimmed) < len(raw) {
		tf := trimmed[0]
		if tf == '=' || tf == '+' || tf == '-' || tf == '@' || tf == '\t' || tf == '\r' || tf == '\n' {
			return "'" + raw
		}
	}
	return raw
}

// EscapeCSVCell applies formula sanitization and RFC 4180 quoting.
func EscapeCSVCell(raw string) string {
	s := SanitizeCSVCell(raw)
	if strings.ContainsAny(s, ",\"\r\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// ListDecisions returns the workspace decision audit trail.
// When requestName is set, results are returned oldest first (ASC) for timeline display.
// Otherwise, results are returned newest first (DESC) up to limit (default 100, max 500).
func ListDecisions(ctx context.Context, ws database.Workspace, requestName string, limit int) ([]Decision, error) {
	return SearchDecisions(ctx, ws, requestName, "", limit)
}

// SearchDecisions returns the workspace decision audit trail optionally filtered
// by requestName and a case-insensitive LIKE substring match across actor,
// decision, stage_label, request_name, and comment. LIKE wildcards are escaped.
func SearchDecisions(ctx context.Context, ws database.Workspace, requestName, query string, limit int) ([]Decision, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	reqName := strings.TrimSpace(requestName)
	q := strings.TrimSpace(query)
	hasQ := q != ""
	pattern := "%" + EscapeLike(strings.ToLower(q)) + "%"

	switch {
	case reqName != "" && hasQ:
		rows, err := ws.Query(ctx, `SELECT id, request_uid, request_name, stage_key, stage_label, actor, decision, comment, created_at
			FROM approval_decisions
			WHERE workspace = $1 AND request_name = $2
				AND (LOWER(actor) LIKE $3 ESCAPE '\'
					OR LOWER(decision) LIKE $3 ESCAPE '\'
					OR LOWER(stage_label) LIKE $3 ESCAPE '\'
					OR LOWER(comment) LIKE $3 ESCAPE '\')
			ORDER BY created_at ASC, id ASC
			LIMIT $4`, reqName, pattern, limit)
		if err != nil {
			return nil, err
		}
		return scanDecisions(rows)
	case reqName != "":
		rows, err := ws.Query(ctx, `SELECT id, request_uid, request_name, stage_key, stage_label, actor, decision, comment, created_at
			FROM approval_decisions
			WHERE workspace = $1 AND request_name = $2
			ORDER BY created_at ASC, id ASC
			LIMIT $3`, reqName, limit)
		if err != nil {
			return nil, err
		}
		return scanDecisions(rows)
	case hasQ:
		rows, err := ws.Query(ctx, `SELECT id, request_uid, request_name, stage_key, stage_label, actor, decision, comment, created_at
			FROM approval_decisions
			WHERE workspace = $1
				AND (LOWER(request_name) LIKE $2 ESCAPE '\'
					OR LOWER(actor) LIKE $2 ESCAPE '\'
					OR LOWER(decision) LIKE $2 ESCAPE '\'
					OR LOWER(stage_label) LIKE $2 ESCAPE '\'
					OR LOWER(comment) LIKE $2 ESCAPE '\')
			ORDER BY created_at DESC, id DESC
			LIMIT $3`, pattern, limit)
		if err != nil {
			return nil, err
		}
		return scanDecisions(rows)
	default:
		rows, err := ws.Query(ctx, `SELECT id, request_uid, request_name, stage_key, stage_label, actor, decision, comment, created_at
			FROM approval_decisions
			WHERE workspace = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2`, limit)
		if err != nil {
			return nil, err
		}
		return scanDecisions(rows)
	}
}

// ListAllDecisions returns all decision rows in the workspace, oldest first.
func ListAllDecisions(ctx context.Context, ws database.Workspace) ([]Decision, error) {
	rows, err := ws.Query(ctx, `SELECT id, request_uid, request_name, stage_key, stage_label, actor, decision, comment, created_at
		FROM approval_decisions
		WHERE workspace = $1
		ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	return scanDecisions(rows)
}

// DeleteRequestRows removes all decision rows owned by requestUID before finalizer release.
func DeleteRequestRows(ctx context.Context, ws database.Workspace, requestUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM approval_decisions WHERE workspace = $1 AND request_uid = $2`, requestUID)
	return err
}

func scanDecisions(rows interface {
	Next() bool
	Scan(dest ...any) error
	Close() error
	Err() error
}) ([]Decision, error) {
	defer func() { _ = rows.Close() }()
	out := []Decision{}
	for rows.Next() {
		var d Decision
		if err := rows.Scan(&d.ID, &d.RequestUID, &d.RequestName, &d.StageKey, &d.StageLabel, &d.Actor, &d.Decision, &d.Comment, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.CreatedAt = d.CreatedAt.UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}

// InboxItem is an enriched view of an ApprovalRequest used by /inbox and /overview.
type InboxItem struct {
	Name              string   `json:"name"`
	UID               string   `json:"uid"`
	Title             string   `json:"title"`
	Description       string   `json:"description,omitempty"`
	Category          string   `json:"category"`
	PolicyRef         string   `json:"policyRef"`
	PolicyDisplayName string   `json:"policyDisplayName,omitempty"`
	Requester         string   `json:"requester"`
	Team              string   `json:"team,omitempty"`
	AmountCents       int64    `json:"amountCents"`
	Currency          string   `json:"currency"`
	Priority          string   `json:"priority"`
	State             string   `json:"state"`
	CurrentStageIndex int      `json:"currentStageIndex"`
	StageKey          string   `json:"stageKey,omitempty"`
	StageLabel        string   `json:"stageLabel,omitempty"`
	StageCount        int      `json:"stageCount"`
	ApprovalsInStage  int      `json:"approvalsInStage"`
	RequiredInStage   int      `json:"requiredInStage"`
	StageApprovers    []string `json:"stageApprovers,omitempty"`
	DecisionCount     int      `json:"decisionCount"`
	SLABreached       bool     `json:"slaBreached"`
	Escalated         bool     `json:"escalated"`
	SubmittedAt       string   `json:"submittedAt,omitempty"`
	DueAt             string   `json:"dueAt,omitempty"`
	ResolvedAt        string   `json:"resolvedAt,omitempty"`
}

// CategoryBreakdown summarizes counts and approved value for one category.
type CategoryBreakdown struct {
	Category      string  `json:"category"`
	Count         int     `json:"count"`
	PendingCount  int     `json:"pendingCount"`
	ApprovedCents int64   `json:"approvedCents"`
	AvgHours      float64 `json:"avgHours"`
	AvgSLAHours   float64 `json:"avgSLAHours"`
	ResolvedCount int     `json:"resolvedCount"`
}

// SLABucket counts resolved and active requests grouped by turnaround duration bucket.
type SLABucket struct {
	Label         string `json:"label"`
	ResolvedCount int    `json:"resolvedCount"`
	PendingCount  int    `json:"pendingCount"`
	BreachedCount int    `json:"breachedCount"`
}

// PolicySummary summarizes a policy and its live request counts.
type PolicySummary struct {
	Name          string `json:"name"`
	DisplayName   string `json:"displayName"`
	Category      string `json:"category"`
	SLAHours      int    `json:"slaHours"`
	StageCount    int    `json:"stageCount"`
	RequestCount  int    `json:"requestCount"`
	PendingCount  int    `json:"pendingCount"`
	BreachedCount int    `json:"breachedCount"`
}

// Overview holds the workspace dashboard KPIs, breakdowns, SLA turnaround metrics, policies, and recent requests.
type Overview struct {
	PendingCount       int                 `json:"pendingCount"`
	BreachedCount      int                 `json:"breachedCount"`
	ApprovedCount      int                 `json:"approvedCount"`
	RejectedCount      int                 `json:"rejectedCount"`
	CancelledCount     int                 `json:"cancelledCount"`
	TotalRequests      int                 `json:"totalRequests"`
	ApprovedValueCents int64               `json:"approvedValueCents"`
	AvgTurnaroundHours float64             `json:"avgTurnaroundHours"`
	SLAMetCount        int                 `json:"slaMetCount"`
	SLAMissedCount     int                 `json:"slaMissedCount"`
	SLAMetRatePct      int                 `json:"slaMetRatePct"`
	EscalatedCount     int                 `json:"escalatedCount"`
	DecisionTotal      int                 `json:"decisionTotal"`
	SLABuckets         []SLABucket         `json:"slaBuckets"`
	Categories         []CategoryBreakdown `json:"categories"`
	Policies           []PolicySummary     `json:"policies"`
	RecentRequests     []InboxItem         `json:"recentRequests"`
}

// EnrichRequest builds an InboxItem using the referenced policy and request decisions.
func EnrichRequest(req approvalsv1alpha1.ApprovalRequest, policy *approvalsv1alpha1.ApprovalPolicy, decisions []Decision, now time.Time) InboxItem {
	state := req.Spec.State
	if state == "" {
		state = approvalsv1alpha1.StatePending
	}
	currency := req.Spec.Currency
	if currency == "" {
		currency = "USD"
	}
	priority := req.Spec.Priority
	if priority == "" {
		priority = approvalsv1alpha1.PriorityNormal
	}
	item := InboxItem{
		Name:              req.Name,
		UID:               string(req.UID),
		Title:             req.Spec.Title,
		Description:       req.Spec.Description,
		Category:          req.Spec.Category,
		PolicyRef:         req.Spec.PolicyRef,
		Requester:         req.Spec.Requester,
		Team:              req.Spec.Team,
		AmountCents:       req.Spec.AmountCents,
		Currency:          currency,
		Priority:          priority,
		State:             state,
		CurrentStageIndex: req.Spec.CurrentStageIndex,
		DecisionCount:     len(decisions),
		SLABreached:       IsSLABreached(state, req.Spec.DueAt, now),
		SubmittedAt:       req.Spec.SubmittedAt,
		DueAt:             req.Spec.DueAt,
		ResolvedAt:        req.Spec.ResolvedAt,
	}
	for _, d := range decisions {
		if d.Decision == DecisionEscalated {
			item.Escalated = true
			break
		}
	}
	if policy != nil {
		item.PolicyDisplayName = policy.Spec.DisplayName
		item.StageCount = len(policy.Spec.Stages)
		if len(policy.Spec.Stages) > 0 {
			idx := req.Spec.CurrentStageIndex
			if idx < 0 {
				idx = 0
			}
			if idx >= len(policy.Spec.Stages) {
				idx = len(policy.Spec.Stages) - 1
			}
			stage := policy.Spec.Stages[idx]
			eval := EvaluateStage(stage, decisions, req.Name)
			item.StageKey = stage.Key
			item.StageLabel = stage.Label
			item.ApprovalsInStage = eval.Approvals
			item.RequiredInStage = eval.Required
			item.StageApprovers = append([]string{}, stage.Approvers...)
		}
	}
	return item
}

func priorityRank(priority string) int {
	switch priority {
	case approvalsv1alpha1.PriorityUrgent:
		return 0
	case approvalsv1alpha1.PriorityHigh:
		return 1
	case approvalsv1alpha1.PriorityNormal:
		return 2
	default:
		return 3
	}
}

// SortBySLAUrgency orders pending breached requests first, then pending by earliest dueAt,
// then priority, and finally non-pending requests by newest resolved/submitted timestamp.
func SortBySLAUrgency(items []InboxItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		aPending := a.State == approvalsv1alpha1.StatePending
		bPending := b.State == approvalsv1alpha1.StatePending
		if aPending != bPending {
			return aPending
		}
		if aPending && bPending {
			if a.SLABreached != b.SLABreached {
				return a.SLABreached
			}
			da, okA := ParseTimestamp(a.DueAt)
			db, okB := ParseTimestamp(b.DueAt)
			if okA && okB && !da.Equal(db) {
				return da.Before(db)
			}
			if okA != okB {
				return okA
			}
			ra, rb := priorityRank(a.Priority), priorityRank(b.Priority)
			if ra != rb {
				return ra < rb
			}
		}
		ta, okA := ParseTimestamp(firstNonEmpty(a.ResolvedAt, a.SubmittedAt))
		tb, okB := ParseTimestamp(firstNonEmpty(b.ResolvedAt, b.SubmittedAt))
		if okA && okB && !ta.Equal(tb) {
			return ta.After(tb)
		}
		return a.Name < b.Name
	})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// BuildOverview aggregates KPIs, category breakdown, policy summaries, and recent requests.
func BuildOverview(policies []approvalsv1alpha1.ApprovalPolicy, requests []approvalsv1alpha1.ApprovalRequest, decisionsByUID map[string]RequestMetrics, now time.Time) Overview {
	policyMap := make(map[string]*approvalsv1alpha1.ApprovalPolicy, len(policies))
	policyCounts := make(map[string]*PolicySummary, len(policies))
	for i := range policies {
		p := &policies[i]
		policyMap[p.Name] = p
		policyCounts[p.Name] = &PolicySummary{
			Name:        p.Name,
			DisplayName: p.Spec.DisplayName,
			Category:    p.Spec.Category,
			SLAHours:    p.Spec.SLAHours,
			StageCount:  len(p.Spec.Stages),
		}
	}

	catOrder := []string{"purchase", "access", "security", "legal", "headcount"}
	catMap := make(map[string]*CategoryBreakdown, len(catOrder))
	catTurnaroundSec := make(map[string]float64, len(catOrder))
	catSLASum := make(map[string]float64, len(catOrder))
	catSLACount := make(map[string]int, len(catOrder))
	for _, c := range catOrder {
		catMap[c] = &CategoryBreakdown{Category: c}
	}

	buckets := []SLABucket{
		{Label: "<4h"},
		{Label: "4-12h"},
		{Label: "12-24h"},
		{Label: "24-48h"},
		{Label: ">48h"},
	}
	bucketIndex := func(hours float64) int {
		switch {
		case hours < 4:
			return 0
		case hours < 12:
			return 1
		case hours < 24:
			return 2
		case hours < 48:
			return 3
		default:
			return 4
		}
	}

	ov := Overview{
		TotalRequests:      len(requests),
		AvgTurnaroundHours: AverageTurnaroundHours(requests),
		SLABuckets:         buckets,
		Categories:         make([]CategoryBreakdown, 0, len(catOrder)),
		Policies:           make([]PolicySummary, 0, len(policies)),
		RecentRequests:     make([]InboxItem, 0, len(requests)),
	}

	for _, m := range decisionsByUID {
		ov.DecisionTotal += m.DecisionCount
		if m.Escalated {
			ov.EscalatedCount++
		}
	}

	enriched := make([]InboxItem, 0, len(requests))
	for _, req := range requests {
		state := req.Spec.State
		if state == "" {
			state = approvalsv1alpha1.StatePending
		}
		breached := IsSLABreached(state, req.Spec.DueAt, now)
		submitted, hasSub := ParseTimestamp(req.Spec.SubmittedAt)
		resolved, hasRes := ParseTimestamp(req.Spec.ResolvedAt)
		due, hasDue := ParseTimestamp(req.Spec.DueAt)
		pol := policyMap[req.Spec.PolicyRef]

		switch state {
		case approvalsv1alpha1.StatePending:
			ov.PendingCount++
			if breached {
				ov.BreachedCount++
				ov.SLAMissedCount++
			}
			if hasSub {
				elapsedH := now.Sub(submitted).Hours()
				if elapsedH < 0 {
					elapsedH = 0
				}
				bi := bucketIndex(elapsedH)
				ov.SLABuckets[bi].PendingCount++
				if breached {
					ov.SLABuckets[bi].BreachedCount++
				}
			}
		case approvalsv1alpha1.StateApproved:
			ov.ApprovedCount++
			ov.ApprovedValueCents += req.Spec.AmountCents
			if hasDue && hasRes {
				if !resolved.After(due) {
					ov.SLAMetCount++
				} else {
					ov.SLAMissedCount++
				}
			} else {
				ov.SLAMetCount++
			}
		case approvalsv1alpha1.StateRejected:
			ov.RejectedCount++
			if hasDue && hasRes {
				if !resolved.After(due) {
					ov.SLAMetCount++
				} else {
					ov.SLAMissedCount++
				}
			}
		case approvalsv1alpha1.StateCancelled:
			ov.CancelledCount++
		}
		if (state == approvalsv1alpha1.StateApproved || state == approvalsv1alpha1.StateRejected) && hasSub && hasRes && !resolved.Before(submitted) {
			durSec := resolved.Sub(submitted).Seconds()
			bi := bucketIndex(durSec / 3600.0)
			ov.SLABuckets[bi].ResolvedCount++
			if cb, ok := catMap[req.Spec.Category]; ok {
				cb.ResolvedCount++
				catTurnaroundSec[req.Spec.Category] += durSec
			}
		}
		if cb, ok := catMap[req.Spec.Category]; ok {
			cb.Count++
			if state == approvalsv1alpha1.StatePending {
				cb.PendingCount++
			}
			if state == approvalsv1alpha1.StateApproved {
				cb.ApprovedCents += req.Spec.AmountCents
			}
			if pol != nil && pol.Spec.SLAHours > 0 {
				catSLASum[req.Spec.Category] += float64(pol.Spec.SLAHours)
				catSLACount[req.Spec.Category]++
			}
		}
		if ps, ok := policyCounts[req.Spec.PolicyRef]; ok {
			ps.RequestCount++
			if state == approvalsv1alpha1.StatePending {
				ps.PendingCount++
			}
			if breached {
				ps.BreachedCount++
			}
		}
		metrics := decisionsByUID[string(req.UID)]
		enriched = append(enriched, EnrichRequest(req, pol, metrics.Decisions, now))
	}

	if totalEvaluated := ov.SLAMetCount + ov.SLAMissedCount; totalEvaluated > 0 {
		ov.SLAMetRatePct = int(math.Round(float64(ov.SLAMetCount) * 100.0 / float64(totalEvaluated)))
	} else {
		ov.SLAMetRatePct = 100
	}

	for _, c := range catOrder {
		cb := *catMap[c]
		if cb.ResolvedCount > 0 {
			cb.AvgHours = math.Round((catTurnaroundSec[c]/float64(cb.ResolvedCount)/3600.0)*10) / 10
		}
		if catSLACount[c] > 0 {
			cb.AvgSLAHours = math.Round((catSLASum[c]/float64(catSLACount[c]))*10) / 10
		}
		ov.Categories = append(ov.Categories, cb)
	}
	for _, p := range policies {
		ov.Policies = append(ov.Policies, *policyCounts[p.Name])
	}
	SortBySLAUrgency(enriched)
	if len(enriched) > 10 {
		enriched = enriched[:10]
	}
	ov.RecentRequests = enriched
	return ov
}

// ActorInList reports whether actor matches any approver string (case-insensitive).
func ActorInList(actor string, approvers []string) bool {
	target := normalizeActor(actor)
	if target == "" {
		return false
	}
	for _, a := range approvers {
		if normalizeActor(a) == target {
			return true
		}
	}
	return false
}
