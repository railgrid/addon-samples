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

// Package crm holds the CRM add-on's domain logic, pipeline calculations,
// validation rules, unified search, and every SQL statement against
// crm_activities. Every database operation runs through database.Workspace so
// $1 is always the workspace.
package crm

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

	"github.com/lib/pq"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

const (
	EntityKindAccount = "Account"
	EntityKindDeal    = "Deal"

	StageLead        = "lead"
	StageQualified   = "qualified"
	StageProposal    = "proposal"
	StageNegotiation = "negotiation"
	StageClosedWon   = "closed-won"
	StageClosedLost  = "closed-lost"

	ActivityNote        = "note"
	ActivityCall        = "call"
	ActivityEmail       = "email"
	ActivityMeeting     = "meeting"
	ActivityStageChange = "stage_change"
)

// Stages lists every pipeline stage in canonical funnel order.
var Stages = []string{
	StageLead,
	StageQualified,
	StageProposal,
	StageNegotiation,
	StageClosedWon,
	StageClosedLost,
}

var stageLabels = map[string]string{
	StageLead:        "Lead",
	StageQualified:   "Qualified",
	StageProposal:    "Proposal",
	StageNegotiation: "Negotiation",
	StageClosedWon:   "Closed Won",
	StageClosedLost:  "Closed Lost",
}

var stageDefaultProb = map[string]int{
	StageLead:        10,
	StageQualified:   25,
	StageProposal:    50,
	StageNegotiation: 75,
	StageClosedWon:   100,
	StageClosedLost:  0,
}

// ActivityTypes lists valid user-logged activity types.
var ActivityTypes = []string{
	ActivityNote,
	ActivityCall,
	ActivityEmail,
	ActivityMeeting,
	ActivityStageChange,
}

// IsValidStage reports whether stage is a known pipeline stage.
func IsValidStage(stage string) bool {
	_, ok := stageLabels[stage]
	return ok
}

// StageLabel returns the display label for a stage.
func StageLabel(stage string) string {
	if label, ok := stageLabels[stage]; ok {
		return label
	}
	return stage
}

// DefaultProbabilityForStage returns the standard win probability for stage.
func DefaultProbabilityForStage(stage string) int {
	if p, ok := stageDefaultProb[stage]; ok {
		return p
	}
	return 0
}

// EffectiveProbability returns the deal's explicit probability or the stage default.
func EffectiveProbability(deal crmv1alpha1.Deal) int {
	if deal.Spec.Probability != nil {
		return *deal.Spec.Probability
	}
	return DefaultProbabilityForStage(deal.Spec.Stage)
}

// IsClosedStage reports whether stage is terminal (closed-won or closed-lost).
func IsClosedStage(stage string) bool {
	return stage == StageClosedWon || stage == StageClosedLost
}

// IsValidEntityKind reports whether kind can own rows in crm_activities.
func IsValidEntityKind(kind string) bool {
	return kind == EntityKindAccount || kind == EntityKindDeal
}

// IsValidActivityType reports whether t is a valid crm_activities.activity_type.
func IsValidActivityType(t string) bool {
	switch t {
	case ActivityNote, ActivityCall, ActivityEmail, ActivityMeeting, ActivityStageChange:
		return true
	default:
		return false
	}
}

// IsValidUserActivityType reports whether t can be submitted via log-activity.
func IsValidUserActivityType(t string) bool {
	switch t {
	case ActivityNote, ActivityCall, ActivityEmail, ActivityMeeting:
		return true
	default:
		return false
	}
}

// ValidateStageTransition validates moving a deal to target stage.
func ValidateStageTransition(current, target, lossReason string) error {
	if !IsValidStage(target) {
		return fmt.Errorf("invalid stage %q: must be one of %s", target, strings.Join(Stages, ", "))
	}
	if target == current {
		return fmt.Errorf("deal is already in stage %q", target)
	}
	if target == StageClosedLost && strings.TrimSpace(lossReason) == "" {
		return errors.New("lossReason is required when moving a deal to closed-lost")
	}
	return nil
}

// DaysSince returns whole days elapsed between t and now, floored at 0.
func DaysSince(t *time.Time, now time.Time) int {
	if t == nil || t.IsZero() {
		return 0
	}
	if now.Before(*t) {
		return 0
	}
	return int(now.Sub(*t) / (24 * time.Hour))
}

// NewID generates a random 16-byte hex identifier for crm_activities rows.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "act_" + hex.EncodeToString(b)
}

// Activity is a single row of crm_activities.
type Activity struct {
	EntityKind   string    `json:"entityKind"`
	EntityUID    string    `json:"entityUID"`
	EntityName   string    `json:"entityName"`
	ID           string    `json:"id"`
	ActivityType string    `json:"activityType"`
	Subject      string    `json:"subject"`
	Body         string    `json:"body"`
	Actor        string    `json:"actor"`
	OccurredAt   time.Time `json:"occurredAt"`
}

// ActivityFilter narrows ListActivities results.
type ActivityFilter struct {
	EntityKind   string
	EntityUID    string
	EntityUIDs   []string
	ActivityType string
	AllowedKinds []string
	Limit        int
}

// LogActivity validates and inserts an activity into crm_activities for ws.
func LogActivity(ctx context.Context, ws database.Workspace, act Activity) (Activity, error) {
	if !IsValidEntityKind(act.EntityKind) {
		return Activity{}, fmt.Errorf("invalid entityKind %q: must be Account or Deal", act.EntityKind)
	}
	if strings.TrimSpace(act.EntityUID) == "" || strings.TrimSpace(act.EntityName) == "" {
		return Activity{}, errors.New("entityUID and entityName are required")
	}
	if !IsValidActivityType(act.ActivityType) {
		return Activity{}, fmt.Errorf("invalid activityType %q: must be one of %s", act.ActivityType, strings.Join(ActivityTypes, ", "))
	}
	act.Subject = strings.TrimSpace(act.Subject)
	if act.Subject == "" {
		return Activity{}, errors.New("subject is required")
	}
	if len(act.Subject) > 300 {
		return Activity{}, errors.New("subject must be 300 characters or fewer")
	}
	act.Body = strings.TrimSpace(act.Body)
	if len(act.Body) > 8000 {
		return Activity{}, errors.New("body must be 8000 characters or fewer")
	}
	if strings.TrimSpace(act.ID) == "" {
		act.ID = NewID()
	}
	if act.OccurredAt.IsZero() {
		act.OccurredAt = time.Now().UTC()
	} else {
		act.OccurredAt = act.OccurredAt.UTC()
	}
	_, err := ws.Exec(ctx, `INSERT INTO crm_activities
		(workspace, entity_kind, entity_uid, entity_name, id, activity_type, subject, body, actor, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		act.EntityKind, act.EntityUID, act.EntityName, act.ID, act.ActivityType, act.Subject, act.Body, act.Actor, act.OccurredAt)
	if err != nil {
		return Activity{}, err
	}
	return act, nil
}

// ListActivities returns matching activities newest first.
func ListActivities(ctx context.Context, ws database.Workspace, f ActivityFilter) ([]Activity, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	// If caller provided explicit entity UIDs list but it's empty, nothing matches.
	if f.EntityUIDs != nil && len(f.EntityUIDs) == 0 {
		return []Activity{}, nil
	}
	if f.AllowedKinds != nil && len(f.AllowedKinds) == 0 {
		return []Activity{}, nil
	}

	clauses := []string{"workspace = $1"}
	args := []any{}
	idx := 2
	if f.EntityKind != "" {
		clauses = append(clauses, fmt.Sprintf("entity_kind = $%d", idx))
		args = append(args, f.EntityKind)
		idx++
	}
	if f.EntityUID != "" {
		clauses = append(clauses, fmt.Sprintf("entity_uid = $%d", idx))
		args = append(args, f.EntityUID)
		idx++
	}
	if len(f.EntityUIDs) > 0 {
		clauses = append(clauses, fmt.Sprintf("entity_uid = ANY($%d)", idx))
		args = append(args, pq.Array(f.EntityUIDs))
		idx++
	}
	if len(f.AllowedKinds) > 0 {
		clauses = append(clauses, fmt.Sprintf("entity_kind = ANY($%d)", idx))
		args = append(args, pq.Array(f.AllowedKinds))
		idx++
	}
	if f.ActivityType != "" {
		clauses = append(clauses, fmt.Sprintf("activity_type = $%d", idx))
		args = append(args, f.ActivityType)
		idx++
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT entity_kind, entity_uid, entity_name, id, activity_type, subject, body, actor, occurred_at
		FROM crm_activities
		WHERE %s
		ORDER BY occurred_at DESC, id DESC
		LIMIT $%d`, strings.Join(clauses, " AND "), idx)
	return queryActivities(ctx, ws, q, args...)
}

// SearchActivities performs case-insensitive substring search across subject,
// body, actor, and entity_name in crm_activities.
func SearchActivities(ctx context.Context, ws database.Workspace, query string, allowedKinds []string, limit int) ([]Activity, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return ListActivities(ctx, ws, ActivityFilter{AllowedKinds: allowedKinds, Limit: limit})
	}
	if allowedKinds != nil && len(allowedKinds) == 0 {
		return []Activity{}, nil
	}
	pattern := "%" + escapeLike(trimmed) + "%"
	if len(allowedKinds) > 0 {
		return queryActivities(ctx, ws, `SELECT entity_kind, entity_uid, entity_name, id, activity_type, subject, body, actor, occurred_at
			FROM crm_activities
			WHERE workspace = $1
			  AND entity_kind = ANY($2)
			  AND (subject ILIKE $3 ESCAPE '\' OR body ILIKE $3 ESCAPE '\' OR entity_name ILIKE $3 ESCAPE '\' OR actor ILIKE $3 ESCAPE '\')
			ORDER BY occurred_at DESC, id DESC
			LIMIT $4`, pq.Array(allowedKinds), pattern, limit)
	}
	return queryActivities(ctx, ws, `SELECT entity_kind, entity_uid, entity_name, id, activity_type, subject, body, actor, occurred_at
		FROM crm_activities
		WHERE workspace = $1
		  AND (subject ILIKE $2 ESCAPE '\' OR body ILIKE $2 ESCAPE '\' OR entity_name ILIKE $2 ESCAPE '\' OR actor ILIKE $2 ESCAPE '\')
		ORDER BY occurred_at DESC, id DESC
		LIMIT $3`, pattern, limit)
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// CountActivities returns the count and most recent timestamp of activities
// attached directly to (entityKind, entityUID).
func CountActivities(ctx context.Context, ws database.Workspace, entityKind, entityUID string) (int, *time.Time, error) {
	var count int
	var last *time.Time
	err := ws.QueryRow(ctx, `SELECT count(*), max(occurred_at)
		FROM crm_activities
		WHERE workspace = $1 AND entity_kind = $2 AND entity_uid = $3`,
		entityKind, entityUID).Scan(&count, &last)
	if err != nil {
		return 0, nil, err
	}
	if last != nil {
		utc := last.UTC()
		last = &utc
	}
	return count, last, nil
}

// CountAccountActivities returns the count and most recent timestamp of
// activities attached to an Account or any of its Deals.
func CountAccountActivities(ctx context.Context, ws database.Workspace, accountUID string, dealUIDs []string) (int, *time.Time, error) {
	var count int
	var last *time.Time
	if len(dealUIDs) == 0 {
		return CountActivities(ctx, ws, EntityKindAccount, accountUID)
	}
	err := ws.QueryRow(ctx, `SELECT count(*), max(occurred_at)
		FROM crm_activities
		WHERE workspace = $1
		  AND ((entity_kind = 'Account' AND entity_uid = $2)
		       OR (entity_kind = 'Deal' AND entity_uid = ANY($3)))`,
		accountUID, pq.Array(dealUIDs)).Scan(&count, &last)
	if err != nil {
		return 0, nil, err
	}
	if last != nil {
		utc := last.UTC()
		last = &utc
	}
	return count, last, nil
}

// DeleteEntityActivities deletes all activity rows owned by (entityKind, entityUID).
// Called by Account and Deal reconcilers before releasing their finalizers.
func DeleteEntityActivities(ctx context.Context, ws database.Workspace, entityKind, entityUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM crm_activities
		WHERE workspace = $1 AND entity_kind = $2 AND entity_uid = $3`,
		entityKind, entityUID)
	return err
}

func queryActivities(ctx context.Context, ws database.Workspace, statement string, args ...any) ([]Activity, error) {
	rows, err := ws.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Activity{}
	for rows.Next() {
		var a Activity
		if err := rows.Scan(&a.EntityKind, &a.EntityUID, &a.EntityName, &a.ID, &a.ActivityType, &a.Subject, &a.Body, &a.Actor, &a.OccurredAt); err != nil {
			return nil, err
		}
		a.OccurredAt = a.OccurredAt.UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}

// AccountMetrics holds computed rollups for an Account's status.
type AccountMetrics struct {
	DealCount         int
	OpenPipelineCents int64
	WonRevenueCents   int64
	ContactCount      int
	DealUIDs          []string
}

// ComputeAccountMetrics aggregates linked deals and contacts for accountName.
func ComputeAccountMetrics(accountName string, deals []crmv1alpha1.Deal, contacts []crmv1alpha1.Contact) AccountMetrics {
	var m AccountMetrics
	for _, d := range deals {
		if d.Spec.AccountRef != accountName || !d.DeletionTimestamp.IsZero() {
			continue
		}
		m.DealCount++
		if d.UID != "" {
			m.DealUIDs = append(m.DealUIDs, string(d.UID))
		}
		switch d.Spec.Stage {
		case StageClosedWon:
			m.WonRevenueCents += d.Spec.AmountCents
		case StageClosedLost:
			// Excluded from open pipeline and won revenue.
		default:
			m.OpenPipelineCents += d.Spec.AmountCents
		}
	}
	for _, c := range contacts {
		if c.Spec.AccountRef != accountName || !c.DeletionTimestamp.IsZero() {
			continue
		}
		m.ContactCount++
	}
	sort.Strings(m.DealUIDs)
	return m
}

var stageRottenDays = map[string]int{
	StageLead:        14,
	StageQualified:   21,
	StageProposal:    21,
	StageNegotiation: 14,
}

// RottenThresholdDays returns how many days an open deal may sit in stage
// before being flagged as rotten/stale (0 for closed stages).
func RottenThresholdDays(stage string) int {
	return stageRottenDays[stage]
}

// IsDealRotten reports whether an open deal has exceeded its stage age threshold.
func IsDealRotten(stage string, daysInStage int) bool {
	if IsClosedStage(stage) {
		return false
	}
	threshold := RottenThresholdDays(stage)
	return threshold > 0 && daysInStage >= threshold
}

// DealCard is a compact representation of a Deal inside a pipeline summary.
type DealCard struct {
	Name              string     `json:"name"`
	UID               string     `json:"uid"`
	DisplayName       string     `json:"displayName"`
	AccountRef        string     `json:"accountRef"`
	AccountDisplay    string     `json:"accountDisplayName,omitempty"`
	PrimaryContactRef string     `json:"primaryContactRef,omitempty"`
	AmountCents       int64      `json:"amountCents"`
	Currency          string     `json:"currency"`
	Stage             string     `json:"stage"`
	Probability       int        `json:"probability"`
	WeightedCents     int64      `json:"weightedCents"`
	ExpectedCloseDate string     `json:"expectedCloseDate,omitempty"`
	Owner             string     `json:"owner,omitempty"`
	NextStep          string     `json:"nextStep,omitempty"`
	LossReason        string     `json:"lossReason,omitempty"`
	DaysInStage       int        `json:"daysInStage"`
	IsRotten          bool       `json:"isRotten"`
	ActivityCount     int        `json:"activityCount"`
	LastActivityAt    *time.Time `json:"lastActivityAt,omitempty"`
}

// StageSummary aggregates all Deals in a single pipeline stage.
type StageSummary struct {
	Stage         string     `json:"stage"`
	Label         string     `json:"label"`
	Count         int        `json:"count"`
	RottenCount   int        `json:"rottenCount"`
	TotalCents    int64      `json:"totalCents"`
	WeightedCents int64      `json:"weightedCents"`
	Deals         []DealCard `json:"deals"`
}

// ForecastMonth summarizes open pipeline and closed-won revenue by close month.
type ForecastMonth struct {
	Month          string `json:"month"`
	Label          string `json:"label"`
	DealCount      int    `json:"dealCount"`
	TotalCents     int64  `json:"totalCents"`
	WeightedCents  int64  `json:"weightedCents"`
	WonCents       int64  `json:"wonCents"`
	IsCurrentMonth bool   `json:"isCurrentMonth"`
}

// FunnelStage represents a step in the cumulative win-rate conversion funnel.
type FunnelStage struct {
	Stage           string  `json:"stage"`
	Label           string  `json:"label"`
	Count           int     `json:"count"`
	CumulativeCount int     `json:"cumulativeCount"`
	ConversionRate  float64 `json:"conversionRate"`
	DropOffRate     float64 `json:"dropOffRate"`
	TotalCents      int64   `json:"totalCents"`
	WeightedCents   int64   `json:"weightedCents"`
}

// PipelineSummary is the response for GET /pipeline and get_pipeline_summary.
type PipelineSummary struct {
	Stages                []StageSummary  `json:"stages"`
	ForecastByMonth       []ForecastMonth `json:"forecastByMonth"`
	WinRateFunnel         []FunnelStage   `json:"winRateFunnel"`
	TotalDealCount        int             `json:"totalDealCount"`
	OpenDealCount         int             `json:"openDealCount"`
	WonDealCount          int             `json:"wonDealCount"`
	LostDealCount         int             `json:"lostDealCount"`
	RottenDealCount       int             `json:"rottenDealCount"`
	OpenPipelineCents     int64           `json:"openPipelineCents"`
	WeightedPipelineCents int64           `json:"weightedPipelineCents"`
	WonRevenueCents       int64           `json:"wonRevenueCents"`
	LostRevenueCents      int64           `json:"lostRevenueCents"`
	WinRate               float64         `json:"winRate"`
}

// ComputePipelineSummary groups deals by stage and computes executive KPIs,
// close-month revenue forecast, win-rate funnel, and rotten-deal flags.
func ComputePipelineSummary(deals []crmv1alpha1.Deal, accountNames map[string]string, now time.Time) PipelineSummary {
	byStage := make(map[string]*StageSummary, len(Stages))
	forecastMap := map[string]*ForecastMonth{}
	currentMonth := now.UTC().Format("2006-01")
	out := PipelineSummary{
		Stages:          make([]StageSummary, len(Stages)),
		ForecastByMonth: []ForecastMonth{},
		WinRateFunnel:   []FunnelStage{},
	}
	for i, s := range Stages {
		out.Stages[i] = StageSummary{
			Stage: s,
			Label: StageLabel(s),
			Deals: []DealCard{},
		}
		byStage[s] = &out.Stages[i]
	}

	ensureForecastBucket := func(closeDate string) *ForecastMonth {
		key := "unscheduled"
		label := "Unscheduled"
		if len(closeDate) >= 7 {
			if parsed, err := time.Parse("2006-01", closeDate[:7]); err == nil {
				key = parsed.Format("2006-01")
				label = parsed.Format("Jan 2006")
			}
		}
		fm, ok := forecastMap[key]
		if !ok {
			fm = &ForecastMonth{
				Month:          key,
				Label:          label,
				IsCurrentMonth: key == currentMonth,
			}
			forecastMap[key] = fm
		}
		return fm
	}

	for _, d := range deals {
		if !d.DeletionTimestamp.IsZero() {
			continue
		}
		stage := d.Spec.Stage
		if !IsValidStage(stage) {
			stage = StageLead
		}
		prob := EffectiveProbability(d)
		weighted := int64(math.Round(float64(d.Spec.AmountCents) * float64(prob) / 100.0))
		days := d.Status.DaysInStage
		if d.Status.StageEnteredAt != nil && !d.Status.StageEnteredAt.IsZero() {
			entered := d.Status.StageEnteredAt.Time
			days = DaysSince(&entered, now)
		} else if !d.CreationTimestamp.IsZero() {
			created := d.CreationTimestamp.Time
			days = DaysSince(&created, now)
		}
		rotten := IsDealRotten(stage, days)
		currency := d.Spec.Currency
		if currency == "" {
			currency = "USD"
		}
		var lastAct *time.Time
		if d.Status.LastActivityAt != nil && !d.Status.LastActivityAt.IsZero() {
			t := d.Status.LastActivityAt.UTC()
			lastAct = &t
		}
		card := DealCard{
			Name:              d.Name,
			UID:               string(d.UID),
			DisplayName:       d.Spec.DisplayName,
			AccountRef:        d.Spec.AccountRef,
			AccountDisplay:    accountNames[d.Spec.AccountRef],
			PrimaryContactRef: d.Spec.PrimaryContactRef,
			AmountCents:       d.Spec.AmountCents,
			Currency:          currency,
			Stage:             stage,
			Probability:       prob,
			WeightedCents:     weighted,
			ExpectedCloseDate: d.Spec.ExpectedCloseDate,
			Owner:             d.Spec.Owner,
			NextStep:          d.Spec.NextStep,
			LossReason:        d.Spec.LossReason,
			DaysInStage:       days,
			IsRotten:          rotten,
			ActivityCount:     d.Status.ActivityCount,
			LastActivityAt:    lastAct,
		}
		bucket := byStage[stage]
		bucket.Count++
		if rotten {
			bucket.RottenCount++
			out.RottenDealCount++
		}
		bucket.TotalCents += d.Spec.AmountCents
		bucket.WeightedCents += weighted
		bucket.Deals = append(bucket.Deals, card)

		out.TotalDealCount++
		switch stage {
		case StageClosedWon:
			out.WonDealCount++
			out.WonRevenueCents += d.Spec.AmountCents
			fm := ensureForecastBucket(d.Spec.ExpectedCloseDate)
			fm.DealCount++
			fm.WonCents += d.Spec.AmountCents
		case StageClosedLost:
			out.LostDealCount++
			out.LostRevenueCents += d.Spec.AmountCents
		default:
			out.OpenDealCount++
			out.OpenPipelineCents += d.Spec.AmountCents
			out.WeightedPipelineCents += weighted
			fm := ensureForecastBucket(d.Spec.ExpectedCloseDate)
			fm.DealCount++
			fm.TotalCents += d.Spec.AmountCents
			fm.WeightedCents += weighted
		}
	}

	// Keep highest-value deals first inside each stage for executive scanning.
	for i := range out.Stages {
		sort.Slice(out.Stages[i].Deals, func(a, b int) bool {
			if out.Stages[i].Deals[a].AmountCents != out.Stages[i].Deals[b].AmountCents {
				return out.Stages[i].Deals[a].AmountCents > out.Stages[i].Deals[b].AmountCents
			}
			return out.Stages[i].Deals[a].DisplayName < out.Stages[i].Deals[b].DisplayName
		})
	}

	// Sort close-month forecast chronologically, with "unscheduled" last.
	forecastKeys := make([]string, 0, len(forecastMap))
	for k := range forecastMap {
		forecastKeys = append(forecastKeys, k)
	}
	sort.Slice(forecastKeys, func(i, j int) bool {
		if forecastKeys[i] == "unscheduled" {
			return false
		}
		if forecastKeys[j] == "unscheduled" {
			return true
		}
		return forecastKeys[i] < forecastKeys[j]
	})
	for _, k := range forecastKeys {
		out.ForecastByMonth = append(out.ForecastByMonth, *forecastMap[k])
	}

	// Build cumulative win-rate funnel across progression stages (lead → closed-won).
	progression := []string{StageLead, StageQualified, StageProposal, StageNegotiation, StageClosedWon}
	cumulative := make([]int, len(progression))
	running := 0
	for i := len(progression) - 1; i >= 0; i-- {
		running += byStage[progression[i]].Count
		cumulative[i] = running
	}
	for i, s := range progression {
		b := byStage[s]
		conv := 0.0
		drop := 0.0
		if i == 0 {
			if cumulative[0] > 0 {
				conv = 100.0
			}
		} else if cumulative[i-1] > 0 {
			conv = math.Round(float64(cumulative[i])/float64(cumulative[i-1])*1000) / 10.0
			drop = math.Round((100.0-conv)*10) / 10.0
		}
		out.WinRateFunnel = append(out.WinRateFunnel, FunnelStage{
			Stage:           s,
			Label:           StageLabel(s),
			Count:           b.Count,
			CumulativeCount: cumulative[i],
			ConversionRate:  conv,
			DropOffRate:     drop,
			TotalCents:      b.TotalCents,
			WeightedCents:   b.WeightedCents,
		})
	}

	closed := out.WonDealCount + out.LostDealCount
	if closed > 0 {
		out.WinRate = math.Round(float64(out.WonDealCount)/float64(closed)*1000) / 10.0
	}
	return out
}

// FormatCurrency formats integer cents into a clean USD-style string for Markdown reports.
func FormatCurrency(cents int64, currency string) string {
	if currency == "" {
		currency = "USD"
	}
	dollars := float64(cents) / 100.0
	sign := ""
	if dollars < 0 {
		sign = "-"
		dollars = -dollars
	}
	whole := int64(math.Round(dollars))
	s := fmt.Sprintf("%d", whole)
	var grouped strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(ch)
	}
	if currency == "USD" {
		return sign + "$" + grouped.String()
	}
	return fmt.Sprintf("%s%s %s", sign, grouped.String(), currency)
}

// BuildDealBriefMarkdown generates a formatted Mutual Action Plan / Deal Brief
// suitable for publishing as a Worksuite Document.
func BuildDealBriefMarkdown(deal crmv1alpha1.Deal, account *crmv1alpha1.Account, contacts []crmv1alpha1.Contact, activities []Activity, now time.Time) string {
	var b strings.Builder
	prob := EffectiveProbability(deal)
	weighted := int64(math.Round(float64(deal.Spec.AmountCents) * float64(prob) / 100.0))
	days := deal.Status.DaysInStage
	if deal.Status.StageEnteredAt != nil && !deal.Status.StageEnteredAt.IsZero() {
		t := deal.Status.StageEnteredAt.Time
		days = DaysSince(&t, now)
	}
	title := deal.Spec.DisplayName
	if title == "" {
		title = deal.Name
	}
	acctLabel := deal.Spec.AccountRef
	if account != nil && account.Spec.DisplayName != "" {
		acctLabel = account.Spec.DisplayName
	}

	fmt.Fprintf(&b, "# Deal Brief & Mutual Action Plan: %s\n\n", title)
	fmt.Fprintf(&b, "_Generated %s from Railgrid CRM (`%s`)._\n\n", now.UTC().Format("2006-01-02"), deal.Name)

	b.WriteString("## Executive Summary\n\n")
	b.WriteString("| Metric | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| **Account** | %s |\n", acctLabel)
	fmt.Fprintf(&b, "| **Stage** | %s (%d days in stage) |\n", StageLabel(deal.Spec.Stage), days)
	fmt.Fprintf(&b, "| **Amount** | %s |\n", FormatCurrency(deal.Spec.AmountCents, deal.Spec.Currency))
	fmt.Fprintf(&b, "| **Weighted Value** | %s (%d%% probability) |\n", FormatCurrency(weighted, deal.Spec.Currency), prob)
	fmt.Fprintf(&b, "| **Expected Close** | %s |\n", fallbackDash(deal.Spec.ExpectedCloseDate))
	fmt.Fprintf(&b, "| **Deal Owner** | %s |\n", fallbackDash(deal.Spec.Owner))
	if IsDealRotten(deal.Spec.Stage, days) {
		fmt.Fprintf(&b, "| **Risk Alert** | **Stale deal** — exceeded %d-day stage threshold |\n", RottenThresholdDays(deal.Spec.Stage))
	}
	b.WriteString("\n")

	b.WriteString("## Next Step & Mutual Action Plan\n\n")
	if strings.TrimSpace(deal.Spec.NextStep) != "" {
		fmt.Fprintf(&b, "- [ ] **Immediate next step:** %s\n", strings.TrimSpace(deal.Spec.NextStep))
	}
	b.WriteString("- [ ] Confirm technical success criteria and security review owners\n")
	b.WriteString("- [ ] Align commercial pricing, term length, and procurement timeline\n")
	b.WriteString("- [ ] Complete executive sign-off and prepare customer onboarding handoff\n\n")

	b.WriteString("## Buying Committee\n\n")
	if len(contacts) == 0 {
		b.WriteString("_No contacts linked to this account yet._\n\n")
	} else {
		b.WriteString("| Name | Role | Title | Email |\n| --- | --- | --- | --- |\n")
		for _, c := range contacts {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
				fallbackDash(c.Spec.FullName),
				fallbackDash(c.Spec.Role),
				fallbackDash(c.Spec.Title),
				fallbackDash(c.Spec.Email),
			)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Recent Timeline Activity\n\n")
	if len(activities) == 0 {
		b.WriteString("_No activities recorded yet._\n")
	} else {
		maxItems := min(len(activities), 10)
		for _, a := range activities[:maxItems] {
			fmt.Fprintf(&b, "- **%s** (`%s` · %s): %s", a.OccurredAt.UTC().Format("2006-01-02"), a.ActivityType, fallbackDash(a.Actor), a.Subject)
			if strings.TrimSpace(a.Body) != "" {
				fmt.Fprintf(&b, " — %s", strings.ReplaceAll(strings.TrimSpace(a.Body), "\n", " "))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// BuildAccountQBRMarkdown generates an Account 360 Executive QBR Document
// suitable for publishing in Worksuite.
func BuildAccountQBRMarkdown(account crmv1alpha1.Account, deals []crmv1alpha1.Deal, contacts []crmv1alpha1.Contact, activities []Activity, now time.Time) string {
	var b strings.Builder
	title := account.Spec.DisplayName
	if title == "" {
		title = account.Name
	}
	metrics := ComputeAccountMetrics(account.Name, deals, contacts)
	health := 80
	if account.Spec.HealthScore != nil {
		health = *account.Spec.HealthScore
	}

	fmt.Fprintf(&b, "# Executive QBR: %s\n\n", title)
	fmt.Fprintf(&b, "_Prepared %s from Railgrid CRM (`%s`)._\n\n", now.UTC().Format("2006-01-02"), account.Name)

	b.WriteString("## Account Health & Revenue Snapshot\n\n")
	b.WriteString("| Metric | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| **Tier** | %s |\n", fallbackDash(account.Spec.Tier))
	fmt.Fprintf(&b, "| **Industry** | %s |\n", fallbackDash(account.Spec.Industry))
	fmt.Fprintf(&b, "| **Domain** | %s |\n", fallbackDash(account.Spec.Domain))
	fmt.Fprintf(&b, "| **Account Owner** | %s |\n", fallbackDash(account.Spec.Owner))
	fmt.Fprintf(&b, "| **Current ARR** | %s |\n", FormatCurrency(account.Spec.ArrCents, "USD"))
	fmt.Fprintf(&b, "| **Health Score** | %d / 100 |\n", health)
	fmt.Fprintf(&b, "| **Open Pipeline** | %s (%d deals total) |\n", FormatCurrency(metrics.OpenPipelineCents, "USD"), metrics.DealCount)
	fmt.Fprintf(&b, "| **Won Revenue** | %s |\n", FormatCurrency(metrics.WonRevenueCents, "USD"))
	fmt.Fprintf(&b, "| **Contacts** | %d stakeholders |\n\n", metrics.ContactCount)

	if strings.TrimSpace(account.Spec.Notes) != "" {
		b.WriteString("## Strategic Context\n\n")
		b.WriteString(strings.TrimSpace(account.Spec.Notes) + "\n\n")
	}

	b.WriteString("## Opportunities & Pipeline\n\n")
	if len(deals) == 0 {
		b.WriteString("_No opportunities linked to this account yet._\n\n")
	} else {
		b.WriteString("| Deal | Stage | Amount | Prob. | Close Date | Next Step |\n| --- | --- | --- | --- | --- | --- |\n")
		for _, d := range deals {
			fmt.Fprintf(&b, "| %s | %s | %s | %d%% | %s | %s |\n",
				fallbackDash(d.Spec.DisplayName),
				StageLabel(d.Spec.Stage),
				FormatCurrency(d.Spec.AmountCents, d.Spec.Currency),
				EffectiveProbability(d),
				fallbackDash(d.Spec.ExpectedCloseDate),
				fallbackDash(d.Spec.NextStep),
			)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Key Stakeholders\n\n")
	if len(contacts) == 0 {
		b.WriteString("_No stakeholders linked yet._\n\n")
	} else {
		b.WriteString("| Name | Role | Title | Email |\n| --- | --- | --- | --- |\n")
		for _, c := range contacts {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
				fallbackDash(c.Spec.FullName),
				fallbackDash(c.Spec.Role),
				fallbackDash(c.Spec.Title),
				fallbackDash(c.Spec.Email),
			)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Recent Executive Activity\n\n")
	if len(activities) == 0 {
		b.WriteString("_No activities recorded yet._\n")
	} else {
		maxItems := min(len(activities), 12)
		for _, a := range activities[:maxItems] {
			fmt.Fprintf(&b, "- **%s** (`%s` · %s · %s): %s\n", a.OccurredAt.UTC().Format("2006-01-02"), a.EntityKind, a.ActivityType, fallbackDash(a.Actor), a.Subject)
		}
	}
	b.WriteString("\n## QBR Discussion Agenda\n\n")
	b.WriteString("- [ ] Value realized & adoption highlights from the past quarter\n")
	b.WriteString("- [ ] Open support issues, risks, and SLA review\n")
	b.WriteString("- [ ] Expansion roadmap & next-quarter joint success milestones\n")
	return b.String()
}

func fallbackDash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "—"
	}
	return s
}

// SearchHit describes a matching CRM object or activity.
type SearchHit struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
}

// SearchResponse is returned by GET /search and search_crm.
type SearchResponse struct {
	Query      string      `json:"query"`
	Accounts   []SearchHit `json:"accounts"`
	Contacts   []SearchHit `json:"contacts"`
	Deals      []SearchHit `json:"deals"`
	Activities []Activity  `json:"activities"`
}

// FilterSearchMatches filters accounts, contacts, and deals by query (case-insensitive).
func FilterSearchMatches(query string, accounts []crmv1alpha1.Account, contacts []crmv1alpha1.Contact, deals []crmv1alpha1.Deal, limit int) SearchResponse {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	q := strings.ToLower(strings.TrimSpace(query))
	resp := SearchResponse{
		Query:      strings.TrimSpace(query),
		Accounts:   []SearchHit{},
		Contacts:   []SearchHit{},
		Deals:      []SearchHit{},
		Activities: []Activity{},
	}
	matches := func(fields ...string) bool {
		if q == "" {
			return true
		}
		for _, f := range fields {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
		return false
	}

	for _, a := range accounts {
		if !a.DeletionTimestamp.IsZero() || len(resp.Accounts) >= limit {
			continue
		}
		if matches(a.Name, a.Spec.DisplayName, a.Spec.Domain, a.Spec.Industry, a.Spec.Tier, a.Spec.Owner, a.Spec.Notes, strings.Join(a.Spec.Tags, " ")) {
			sub := strings.TrimSpace(strings.Join(nonEmpty(a.Spec.Industry, a.Spec.Tier, a.Spec.Domain), " · "))
			resp.Accounts = append(resp.Accounts, SearchHit{Kind: "Account", Name: a.Name, Title: a.Spec.DisplayName, Subtitle: sub})
		}
	}
	for _, c := range contacts {
		if !c.DeletionTimestamp.IsZero() || len(resp.Contacts) >= limit {
			continue
		}
		if matches(c.Name, c.Spec.FullName, c.Spec.Email, c.Spec.Title, c.Spec.Role, c.Spec.AccountRef, c.Status.AccountDisplayName, c.Spec.Notes) {
			sub := strings.TrimSpace(strings.Join(nonEmpty(c.Spec.Title, c.Spec.Role, c.Spec.Email), " · "))
			resp.Contacts = append(resp.Contacts, SearchHit{Kind: "Contact", Name: c.Name, Title: c.Spec.FullName, Subtitle: sub})
		}
	}
	for _, d := range deals {
		if !d.DeletionTimestamp.IsZero() || len(resp.Deals) >= limit {
			continue
		}
		if matches(d.Name, d.Spec.DisplayName, d.Spec.AccountRef, d.Spec.Stage, d.Spec.Owner, d.Spec.NextStep, d.Spec.LossReason) {
			sub := strings.TrimSpace(strings.Join(nonEmpty(StageLabel(d.Spec.Stage), d.Spec.AccountRef, d.Spec.Owner), " · "))
			resp.Deals = append(resp.Deals, SearchHit{Kind: "Deal", Name: d.Name, Title: d.Spec.DisplayName, Subtitle: sub})
		}
	}
	return resp
}

func nonEmpty(vals ...string) []string {
	var out []string
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}
