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

package experiments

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

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// MaxBatchEvents caps the number of events accepted in a single record-event request.
const MaxBatchEvents = 500

// SRMWarningThreshold flags an SRM warning banner at p < 0.01 (in addition to
// the strict DefaultSRMPThreshold = 0.001 critical threshold).
const SRMWarningThreshold = 0.01

// EventInput represents a single exposure or conversion event to record.
type EventInput struct {
	ID         string  `json:"id,omitempty"`
	SubjectID  string  `json:"subjectId"`
	VariantKey string  `json:"variantKey,omitempty"`
	EventType  string  `json:"eventType"` // exposure | conversion
	MetricName string  `json:"metricName,omitempty"`
	Segment    string  `json:"segment,omitempty"`
	Value      float64 `json:"value,omitempty"`
	OccurredAt string  `json:"occurredAt,omitempty"` // RFC 3339 optional
}

// VariantCounts aggregates exposures, conversions, and value sum for one variant.
type VariantCounts struct {
	Exposures   int64   `json:"exposures"`
	Conversions int64   `json:"conversions"`
	ValueSum    float64 `json:"valueSum"`
}

// DailyPoint captures daily exposures, conversions, and conversion rate for one variant.
type DailyPoint struct {
	Day               string  `json:"day"` // YYYY-MM-DD
	VariantKey        string  `json:"variantKey"`
	Exposures         int64   `json:"exposures"`
	Conversions       int64   `json:"conversions"`
	ConversionRatePct float64 `json:"conversionRatePct"`
}

// CumulativePoint captures sequential/cumulative conversion rate, lift, CI, and
// p-value progression through each day of an experiment.
type CumulativePoint struct {
	Day                   string  `json:"day"`
	VariantKey            string  `json:"variantKey"`
	CumulativeExposures   int64   `json:"cumulativeExposures"`
	CumulativeConversions int64   `json:"cumulativeConversions"`
	CumulativeRatePct     float64 `json:"cumulativeRatePct"`
	RelativeLiftPct       float64 `json:"relativeLiftPct"`
	PValue                float64 `json:"pValue"`
	CILower               float64 `json:"ciLower"`
	CIUpper               float64 `json:"ciUpper"`
}

// SegmentVariantStat summarizes one variant within a dimension/segment cohort.
type SegmentVariantStat struct {
	Key               string  `json:"key"`
	Name              string  `json:"name"`
	IsControl         bool    `json:"isControl"`
	Exposures         int64   `json:"exposures"`
	Conversions       int64   `json:"conversions"`
	ConversionRatePct float64 `json:"conversionRatePct"`
	RelativeLiftPct   float64 `json:"relativeLiftPct"`
	CILower           float64 `json:"ciLower"`
	CIUpper           float64 `json:"ciUpper"`
	PValue            float64 `json:"pValue"`
	Significant       bool    `json:"significant"`
}

// SegmentResult captures dimension/segment breakdown across variants.
type SegmentResult struct {
	Segment        string               `json:"segment"`
	TotalExposures int64                `json:"totalExposures"`
	BestLiftPct    string               `json:"bestLiftPct"`
	BestLiftValue  float64              `json:"bestLiftValue"`
	PValue         string               `json:"pValue"`
	Significant    bool                 `json:"significant"`
	Variants       []SegmentVariantStat `json:"variants"`
}

// MetricVariantPulse summarizes treatment-vs-control pulse statistics for one
// metric (primary, guardrail, or secondary), powering the Forest Plot & Pulse cards.
type MetricVariantPulse struct {
	VariantKey      string  `json:"variantKey"`
	VariantName     string  `json:"variantName"`
	Exposures       int64   `json:"exposures"`
	Conversions     int64   `json:"conversions"`
	ControlRatePct  float64 `json:"controlRatePct"`
	TreatRatePct    float64 `json:"treatRatePct"`
	RelativeLiftPct float64 `json:"relativeLiftPct"`
	AbsoluteLiftPct float64 `json:"absoluteLiftPct"`
	CILower         float64 `json:"ciLower"`
	CIUpper         float64 `json:"ciUpper"`
	ZScore          float64 `json:"zScore"`
	PValue          float64 `json:"pValue"`
	ObservedPower   float64 `json:"observedPower"`
	Significant     bool    `json:"significant"`
	Outcome         string  `json:"outcome"` // win | regression | neutral
}

// MetricPulseResult holds pulse stats for one primary or guardrail metric.
type MetricPulseResult struct {
	MetricRef   string               `json:"metricRef"`
	DisplayName string               `json:"displayName"`
	Role        string               `json:"role"`      // primary | guardrail | secondary
	Direction   string               `json:"direction"` // higher_is_better | lower_is_better
	Unit        string               `json:"unit"`
	SourceType  string               `json:"sourceType"`
	Variants    []MetricVariantPulse `json:"variants"`
}

// VariantResult combines variant configuration, observed counts, and statistical
// comparison against the control arm.
type VariantResult struct {
	Key                 string             `json:"key"`
	Name                string             `json:"name"`
	Weight              int                `json:"weight"`
	ExpectedSharePct    float64            `json:"expectedSharePct"`
	ObservedSharePct    float64            `json:"observedSharePct"`
	IsControl           bool               `json:"isControl"`
	Exposures           int64              `json:"exposures"`
	Conversions         int64              `json:"conversions"`
	ValueSum            float64            `json:"valueSum"`
	ConversionRate      float64            `json:"conversionRate"`
	ConversionRatePct   float64            `json:"conversionRatePct"`
	Comparison          *VariantComparison `json:"comparison,omitempty"`
	SampleRatioMismatch bool               `json:"sampleRatioMismatch"`
}

// ExperimentResults is the full analytical readout served by /results and MCP tools.
type ExperimentResults struct {
	ExperimentName      string              `json:"experimentName"`
	DisplayName         string              `json:"displayName"`
	State               string              `json:"state"`
	PrimaryMetricRef    string              `json:"primaryMetricRef"`
	ConfidenceLevel     float64             `json:"confidenceLevel"`
	TrafficAllocation   int                 `json:"trafficAllocationPct"`
	TargetSampleSize    int                 `json:"targetSampleSize"`
	TotalExposures      int64               `json:"totalExposures"`
	TotalConversions    int64               `json:"totalConversions"`
	OverallRatePct      float64             `json:"overallRatePct"`
	BestVariantKey      string              `json:"bestVariantKey,omitempty"`
	BestLiftPct         string              `json:"bestLiftPct"`
	BestLiftValue       float64             `json:"bestLiftValue"`
	BestCILower         float64             `json:"bestCiLower"`
	BestCIUpper         float64             `json:"bestCiUpper"`
	BestPower           float64             `json:"bestPower"`
	PValue              string              `json:"pValue"`
	PValueFloat         float64             `json:"pValueFloat"`
	Significant         bool                `json:"significant"`
	SampleRatioMismatch bool                `json:"sampleRatioMismatch"`
	SRMWarning          bool                `json:"srmWarning"`
	SRMChiSquared       float64             `json:"srmChiSquared"`
	SRMPValue           float64             `json:"srmPValue"`
	Variants            []VariantResult     `json:"variants"`
	DailyTrend          []DailyPoint        `json:"dailyTrend"`
	CumulativeTrend     []CumulativePoint   `json:"cumulativeTrend"`
	Segments            []SegmentResult     `json:"segments"`
	MetricResults       []MetricPulseResult `json:"metricResults"`
	SampleSize          *SampleSizeEstimate `json:"sampleSize,omitempty"`
}

// RecordEvents inserts one or more events into experiment_events and atomically
// increments experiment_daily_rollups in a single workspace-scoped transaction.
// Missing variant keys are deterministically assigned via AssignVariant.
func RecordEvents(ctx context.Context, ws database.Workspace, exp *experimentsv1alpha1.Experiment, inputs []EventInput) (int, error) {
	if len(inputs) == 0 {
		return 0, errors.New("at least one event is required")
	}
	if len(inputs) > MaxBatchEvents {
		return 0, fmt.Errorf("batch size %d exceeds maximum of %d events", len(inputs), MaxBatchEvents)
	}

	validVariants := make(map[string]struct{}, len(exp.Spec.Variants))
	for _, v := range exp.Spec.Variants {
		validVariants[v.Key] = struct{}{}
	}
	allocPct := EffectiveAllocation(exp.Spec.TrafficAllocationPct)
	defaultMetric := exp.Spec.PrimaryMetricRef

	type preparedEvent struct {
		id         string
		subjectID  string
		variantKey string
		eventType  string
		metricName string
		segment    string
		value      float64
		occurredAt time.Time
	}

	prepared := make([]preparedEvent, 0, len(inputs))
	now := time.Now().UTC()

	for i, in := range inputs {
		subjectID := strings.TrimSpace(in.SubjectID)
		if subjectID == "" {
			return 0, fmt.Errorf("event[%d]: subjectId is required", i)
		}
		eventType := strings.ToLower(strings.TrimSpace(in.EventType))
		if eventType != "exposure" && eventType != "conversion" {
			return 0, fmt.Errorf("event[%d]: eventType must be 'exposure' or 'conversion'", i)
		}
		variantKey := strings.TrimSpace(in.VariantKey)
		if variantKey == "" {
			assigned := AssignVariant(exp.Spec.HashSalt, exp.Name, subjectID, allocPct, exp.Spec.Variants)
			if !assigned.InExperiment {
				return 0, fmt.Errorf("event[%d]: subject %q is outside the %d%% traffic allocation", i, subjectID, allocPct)
			}
			variantKey = assigned.VariantKey
		} else if _, ok := validVariants[variantKey]; !ok {
			return 0, fmt.Errorf("event[%d]: unknown variant key %q", i, variantKey)
		}

		metricName := strings.TrimSpace(in.MetricName)
		if metricName == "" {
			metricName = defaultMetric
		}
		segment := strings.ToLower(strings.TrimSpace(in.Segment))
		if segment == "" {
			segment = "all"
		}
		if len(segment) > 64 {
			segment = segment[:64]
		}
		val := in.Value
		if val == 0 {
			val = 1
		}
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return 0, fmt.Errorf("event[%d]: value must be finite", i)
		}

		ts := now
		if raw := strings.TrimSpace(in.OccurredAt); raw != "" {
			parsed, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return 0, fmt.Errorf("event[%d]: occurredAt must be RFC 3339: %w", i, err)
			}
			ts = parsed.UTC()
		}

		id := strings.TrimSpace(in.ID)
		if id == "" {
			id = generateEventID()
		}

		prepared = append(prepared, preparedEvent{
			id:         id,
			subjectID:  subjectID,
			variantKey: variantKey,
			eventType:  eventType,
			metricName: metricName,
			segment:    segment,
			value:      val,
			occurredAt: ts,
		})
	}

	uid := string(exp.UID)
	if uid == "" {
		uid = exp.Name
	}

	var insertedCount int
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		ids := make([]string, len(prepared))
		uids := make([]string, len(prepared))
		names := make([]string, len(prepared))
		subjects := make([]string, len(prepared))
		variants := make([]string, len(prepared))
		types := make([]string, len(prepared))
		metrics := make([]string, len(prepared))
		segments := make([]string, len(prepared))
		values := make([]float64, len(prepared))
		times := make([]time.Time, len(prepared))

		for i, ev := range prepared {
			ids[i] = ev.id
			uids[i] = uid
			names[i] = exp.Name
			subjects[i] = ev.subjectID
			variants[i] = ev.variantKey
			types[i] = ev.eventType
			metrics[i] = ev.metricName
			segments[i] = ev.segment
			values[i] = ev.value
			times[i] = ev.occurredAt
		}

		// Atomic idempotent CTE: only rows actually inserted (not skipped by
		// ON CONFLICT DO NOTHING) increment experiment_daily_rollups.
		if err := tx.QueryRow(ctx, `
			WITH inserted AS (
				INSERT INTO experiment_events (
					workspace, id, experiment_uid, experiment_name, subject_id,
					variant_key, event_type, metric_name, segment, value, occurred_at
				)
				SELECT $1, id, uid, name, subject, variant, etype, metric, seg, val, ts
				FROM unnest(
					$2::text[], $3::text[], $4::text[], $5::text[],
					$6::text[], $7::text[], $8::text[], $9::text[], $10::double precision[], $11::timestamptz[]
				) AS t(id, uid, name, subject, variant, etype, metric, seg, val, ts)
				ON CONFLICT (workspace, id) DO NOTHING
				RETURNING
					workspace,
					experiment_uid,
					(occurred_at AT TIME ZONE 'UTC')::date AS day,
					variant_key,
					metric_name,
					event_type,
					value
			),
			upserted AS (
				INSERT INTO experiment_daily_rollups (
					workspace, experiment_uid, day, variant_key, metric_name,
					exposures, conversions, value_sum
				)
				SELECT
					workspace,
					experiment_uid,
					day,
					variant_key,
					metric_name,
					SUM(CASE WHEN event_type = 'exposure' THEN 1 ELSE 0 END),
					SUM(CASE WHEN event_type = 'conversion' THEN 1 ELSE 0 END),
					SUM(CASE WHEN event_type = 'conversion' THEN value ELSE 0 END)
				FROM inserted
				GROUP BY workspace, experiment_uid, day, variant_key, metric_name
				ON CONFLICT (workspace, experiment_uid, day, variant_key, metric_name)
				DO UPDATE SET
					exposures = experiment_daily_rollups.exposures + EXCLUDED.exposures,
					conversions = experiment_daily_rollups.conversions + EXCLUDED.conversions,
					value_sum = experiment_daily_rollups.value_sum + EXCLUDED.value_sum
			)
			SELECT count(*) FROM inserted`,
			pq.Array(ids), pq.Array(uids), pq.Array(names), pq.Array(subjects),
			pq.Array(variants), pq.Array(types), pq.Array(metrics), pq.Array(segments), pq.Array(values), pq.Array(times),
		).Scan(&insertedCount); err != nil {
			return fmt.Errorf("inserting experiment events and rollups: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return insertedCount, nil
}

// GetVariantCounts aggregates total exposures, conversions, and value_sum per
// variant for one experiment from experiment_daily_rollups.
func GetVariantCounts(ctx context.Context, ws database.Workspace, experimentUID string) (map[string]VariantCounts, error) {
	rows, err := ws.Query(ctx, `
		SELECT variant_key, COALESCE(SUM(exposures), 0), COALESCE(SUM(conversions), 0), COALESCE(SUM(value_sum), 0)
		FROM experiment_daily_rollups
		WHERE workspace = $1 AND experiment_uid = $2
		GROUP BY variant_key`, experimentUID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]VariantCounts)
	for rows.Next() {
		var key string
		var c VariantCounts
		if err := rows.Scan(&key, &c.Exposures, &c.Conversions, &c.ValueSum); err != nil {
			return nil, err
		}
		out[key] = c
	}
	return out, rows.Err()
}

// GetVariantCountsByMetric aggregates exposures, conversions, and value_sum
// keyed by metric_name -> variant_key.
func GetVariantCountsByMetric(ctx context.Context, ws database.Workspace, experimentUID string) (map[string]map[string]VariantCounts, error) {
	rows, err := ws.Query(ctx, `
		SELECT metric_name, variant_key, COALESCE(SUM(exposures), 0), COALESCE(SUM(conversions), 0), COALESCE(SUM(value_sum), 0)
		FROM experiment_daily_rollups
		WHERE workspace = $1 AND experiment_uid = $2
		GROUP BY metric_name, variant_key`, experimentUID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]map[string]VariantCounts)
	for rows.Next() {
		var metricName, variantKey string
		var c VariantCounts
		if err := rows.Scan(&metricName, &variantKey, &c.Exposures, &c.Conversions, &c.ValueSum); err != nil {
			return nil, err
		}
		m := out[metricName]
		if m == nil {
			m = make(map[string]VariantCounts)
			out[metricName] = m
		}
		m[variantKey] = c
	}
	return out, rows.Err()
}

// GetAllExperimentTotals returns total exposures and conversions keyed by experiment_uid.
func GetAllExperimentTotals(ctx context.Context, ws database.Workspace) (map[string]VariantCounts, error) {
	rows, err := ws.Query(ctx, `
		SELECT experiment_uid, COALESCE(SUM(exposures), 0), COALESCE(SUM(conversions), 0), COALESCE(SUM(value_sum), 0)
		FROM experiment_daily_rollups
		WHERE workspace = $1
		GROUP BY experiment_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]VariantCounts)
	for rows.Next() {
		var uid string
		var c VariantCounts
		if err := rows.Scan(&uid, &c.Exposures, &c.Conversions, &c.ValueSum); err != nil {
			return nil, err
		}
		out[uid] = c
	}
	return out, rows.Err()
}

// GetDailyTrend returns chronological daily exposures and conversions per variant.
func GetDailyTrend(ctx context.Context, ws database.Workspace, experimentUID string) ([]DailyPoint, error) {
	return GetDailyTrendForMetric(ctx, ws, experimentUID, "")
}

// GetDailyTrendForMetric returns chronological daily exposures and conversions
// per variant filtered to primaryMetric (when non-empty; also includes empty metric_name).
func GetDailyTrendForMetric(ctx context.Context, ws database.Workspace, experimentUID, primaryMetric string) ([]DailyPoint, error) {
	var (
		rows interface {
			Next() bool
			Scan(dest ...any) error
			Close() error
			Err() error
		}
		err error
	)
	if strings.TrimSpace(primaryMetric) != "" {
		rows, err = ws.Query(ctx, `
			SELECT to_char(day, 'YYYY-MM-DD'), variant_key,
			       COALESCE(SUM(exposures), 0), COALESCE(SUM(conversions), 0)
			FROM experiment_daily_rollups
			WHERE workspace = $1 AND experiment_uid = $2
			  AND (metric_name = '' OR metric_name = $3)
			GROUP BY day, variant_key
			ORDER BY day ASC, variant_key ASC`, experimentUID, primaryMetric)
	} else {
		rows, err = ws.Query(ctx, `
			SELECT to_char(day, 'YYYY-MM-DD'), variant_key,
			       COALESCE(SUM(exposures), 0), COALESCE(SUM(conversions), 0)
			FROM experiment_daily_rollups
			WHERE workspace = $1 AND experiment_uid = $2
			GROUP BY day, variant_key
			ORDER BY day ASC, variant_key ASC`, experimentUID)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []DailyPoint{}
	for rows.Next() {
		var pt DailyPoint
		if err := rows.Scan(&pt.Day, &pt.VariantKey, &pt.Exposures, &pt.Conversions); err != nil {
			return nil, err
		}
		if pt.Exposures > 0 {
			pt.ConversionRatePct = (float64(pt.Conversions) / float64(pt.Exposures)) * 100
		}
		out = append(out, pt)
	}
	return out, rows.Err()
}

// GetSegmentCounts queries experiment_events grouped by segment and variant_key
// for the experiment's primary metric.
func GetSegmentCounts(ctx context.Context, ws database.Workspace, experimentUID, primaryMetric string) (map[string]map[string]VariantCounts, error) {
	rows, err := ws.Query(ctx, `
		SELECT segment, variant_key,
		       COALESCE(SUM(CASE WHEN event_type = 'exposure' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN event_type = 'conversion' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN event_type = 'conversion' THEN value ELSE 0 END), 0)
		FROM experiment_events
		WHERE workspace = $1 AND experiment_uid = $2
		  AND ($3 = '' OR metric_name = '' OR metric_name = $3)
		GROUP BY segment, variant_key
		ORDER BY segment ASC, variant_key ASC`, experimentUID, primaryMetric)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]map[string]VariantCounts)
	for rows.Next() {
		var seg, vKey string
		var c VariantCounts
		if err := rows.Scan(&seg, &vKey, &c.Exposures, &c.Conversions, &c.ValueSum); err != nil {
			return nil, err
		}
		m := out[seg]
		if m == nil {
			m = make(map[string]VariantCounts)
			out[seg] = m
		}
		m[vKey] = c
	}
	return out, rows.Err()
}

// ComputeResults loads rollups, daily trends, and segments for exp and
// calculates full frequentist statistics, confidence intervals, power, and SRM checks.
func ComputeResults(ctx context.Context, ws database.Workspace, exp *experimentsv1alpha1.Experiment) (*ExperimentResults, error) {
	return ComputeResultsWithMetrics(ctx, ws, exp, nil)
}

// ComputeResultsWithMetrics behaves like ComputeResults and enriches primary
// and guardrail metric pulse cards with MetricDefinition metadata.
func ComputeResultsWithMetrics(ctx context.Context, ws database.Workspace, exp *experimentsv1alpha1.Experiment, metricDefs map[string]experimentsv1alpha1.MetricDefinition) (*ExperimentResults, error) {
	uid := string(exp.UID)
	if uid == "" {
		uid = exp.Name
	}
	countsByMetric, err := GetVariantCountsByMetric(ctx, ws, uid)
	if err != nil {
		return nil, err
	}
	primaryMetric := strings.TrimSpace(exp.Spec.PrimaryMetricRef)
	counts := extractPrimaryCounts(countsByMetric, primaryMetric)

	trend, err := GetDailyTrendForMetric(ctx, ws, uid, primaryMetric)
	if err != nil {
		return nil, err
	}
	if len(trend) == 0 && primaryMetric != "" {
		trend, err = GetDailyTrend(ctx, ws, uid)
		if err != nil {
			return nil, err
		}
	}

	segCounts, err := GetSegmentCounts(ctx, ws, uid, primaryMetric)
	if err != nil {
		return nil, err
	}

	conf := EffectiveConfidence(exp.Spec.ConfidenceLevel)
	alloc := EffectiveAllocation(exp.Spec.TrafficAllocationPct)
	control, _ := FindControl(exp.Spec.Variants)
	controlCount := counts[control.Key]

	var totalExp, totalConv int64
	var totalWeight float64
	observed := make([]int64, len(exp.Spec.Variants))
	weights := make([]int, len(exp.Spec.Variants))

	for i, v := range exp.Spec.Variants {
		c := counts[v.Key]
		totalExp += c.Exposures
		totalConv += c.Conversions
		observed[i] = c.Exposures
		w := v.Weight
		if w <= 0 {
			w = 1
		}
		weights[i] = w
		totalWeight += float64(w)
	}

	srmMismatch, srmChiSq, srmP := CheckSRM(observed, weights)
	srmWarn := totalExp >= DefaultSRMMinSample && srmP < SRMWarningThreshold

	res := &ExperimentResults{
		ExperimentName:      exp.Name,
		DisplayName:         exp.Spec.DisplayName,
		State:               EffectiveState(exp.Spec.State),
		PrimaryMetricRef:    exp.Spec.PrimaryMetricRef,
		ConfidenceLevel:     conf,
		TrafficAllocation:   alloc,
		TargetSampleSize:    exp.Spec.TargetSampleSize,
		TotalExposures:      totalExp,
		TotalConversions:    totalConv,
		BestLiftPct:         "0.0%",
		PValue:              "1.0000",
		PValueFloat:         1,
		SampleRatioMismatch: srmMismatch,
		SRMWarning:          srmWarn,
		SRMChiSquared:       srmChiSq,
		SRMPValue:           srmP,
		Variants:            make([]VariantResult, 0, len(exp.Spec.Variants)),
		DailyTrend:          trend,
	}
	if totalExp > 0 {
		res.OverallRatePct = (float64(totalConv) / float64(totalExp)) * 100
	}

	bestSet := false
	var bestLift, bestCILow, bestCIHigh, bestPower float64
	bestP := 1.0
	anySig := false
	bestKey := ""

	for i, v := range exp.Spec.Variants {
		c := counts[v.Key]
		vr := VariantResult{
			Key:                 v.Key,
			Name:                v.Name,
			Weight:              weights[i],
			IsControl:           v.Key == control.Key,
			Exposures:           c.Exposures,
			Conversions:         c.Conversions,
			ValueSum:            c.ValueSum,
			SampleRatioMismatch: srmMismatch,
		}
		if totalWeight > 0 {
			vr.ExpectedSharePct = (float64(weights[i]) / totalWeight) * 100
		}
		if totalExp > 0 {
			vr.ObservedSharePct = (float64(c.Exposures) / float64(totalExp)) * 100
		}
		if c.Exposures > 0 {
			vr.ConversionRate = clampRate(float64(c.Conversions) / float64(c.Exposures))
			vr.ConversionRatePct = vr.ConversionRate * 100
		}

		if v.Key != control.Key {
			comp := ComputeVariantStats(controlCount.Exposures, controlCount.Conversions, c.Exposures, c.Conversions, conf)
			comp.SampleRatioMismatch = srmMismatch
			comp.SRMPValue = srmP
			vr.Comparison = &comp
			if comp.Significant {
				anySig = true
			}
			if !bestSet || comp.RelativeLiftPct > bestLift {
				bestSet = true
				bestLift = comp.RelativeLiftPct
				bestP = comp.PValue
				bestCILow = comp.CILower
				bestCIHigh = comp.CIUpper
				bestPower = comp.ObservedPower
				bestKey = v.Key
			}
		}
		res.Variants = append(res.Variants, vr)
	}

	if bestSet {
		res.BestVariantKey = bestKey
		res.BestLiftValue = bestLift
		res.BestLiftPct = FormatLiftPct(bestLift)
		res.BestCILower = bestCILow
		res.BestCIUpper = bestCIHigh
		res.BestPower = bestPower
		res.PValueFloat = bestP
		res.PValue = FormatPValue(bestP)
		res.Significant = anySig
	}

	res.CumulativeTrend = buildCumulativeTrend(trend, exp.Spec.Variants, control.Key, conf)
	res.Segments = buildSegments(segCounts, exp.Spec.Variants, control.Key, conf)
	res.MetricResults = buildMetricPulseResults(exp, counts, countsByMetric, metricDefs, control.Key, conf)

	// Estimate required sample size using control baseline rate (or 10% default) and metric MDE.
	baseline := 0.10
	if controlCount.Exposures > 0 && controlCount.Conversions > 0 {
		baseline = clampRate(float64(controlCount.Conversions) / float64(controlCount.Exposures))
	}
	mde := 10.0
	if md, ok := metricDefs[primaryMetric]; ok && md.Spec.MinimumDetectableEffectPct > 0 {
		mde = md.Spec.MinimumDetectableEffectPct
	}
	ss := ComputeSampleSize(baseline, mde, conf, 0.80, len(exp.Spec.Variants), 0, alloc)
	res.SampleSize = &ss

	return res, nil
}

func extractPrimaryCounts(byMetric map[string]map[string]VariantCounts, primaryMetric string) map[string]VariantCounts {
	out := make(map[string]VariantCounts)
	addFrom := func(m map[string]VariantCounts) {
		for vk, c := range m {
			cur := out[vk]
			cur.Exposures += c.Exposures
			cur.Conversions += c.Conversions
			cur.ValueSum += c.ValueSum
			out[vk] = cur
		}
	}
	if primaryMetric == "" {
		for _, m := range byMetric {
			addFrom(m)
		}
		return out
	}
	addFrom(byMetric[primaryMetric])
	addFrom(byMetric[""])
	// Fallback if events were stored under a different metric name and primary had zero rows.
	if len(out) == 0 {
		for _, m := range byMetric {
			addFrom(m)
		}
	}
	return out
}

func buildCumulativeTrend(daily []DailyPoint, variants []experimentsv1alpha1.VariantSpec, controlKey string, conf float64) []CumulativePoint {
	if len(daily) == 0 {
		return []CumulativePoint{}
	}
	daysSet := make(map[string]struct{})
	byDay := make(map[string]map[string]DailyPoint)
	for _, pt := range daily {
		daysSet[pt.Day] = struct{}{}
		m := byDay[pt.Day]
		if m == nil {
			m = make(map[string]DailyPoint)
			byDay[pt.Day] = m
		}
		m[pt.VariantKey] = pt
	}
	days := make([]string, 0, len(daysSet))
	for d := range daysSet {
		days = append(days, d)
	}
	sort.Strings(days)

	cumExp := make(map[string]int64, len(variants))
	cumConv := make(map[string]int64, len(variants))
	out := make([]CumulativePoint, 0, len(days)*len(variants))

	for _, day := range days {
		dm := byDay[day]
		for _, v := range variants {
			if pt, ok := dm[v.Key]; ok {
				cumExp[v.Key] += pt.Exposures
				cumConv[v.Key] += pt.Conversions
			}
		}
		cExp := cumExp[controlKey]
		cConv := cumConv[controlKey]
		for _, v := range variants {
			e := cumExp[v.Key]
			c := cumConv[v.Key]
			var ratePct float64
			if e > 0 {
				ratePct = (float64(c) / float64(e)) * 100
			}
			cp := CumulativePoint{
				Day:                   day,
				VariantKey:            v.Key,
				CumulativeExposures:   e,
				CumulativeConversions: c,
				CumulativeRatePct:     ratePct,
				PValue:                1,
			}
			if v.Key != controlKey && cExp > 0 && e > 0 {
				comp := ComputeVariantStats(cExp, cConv, e, c, conf)
				cp.RelativeLiftPct = comp.RelativeLiftPct
				cp.PValue = comp.PValue
				cp.CILower = comp.CILower
				cp.CIUpper = comp.CIUpper
			}
			out = append(out, cp)
		}
	}
	return out
}

func buildSegments(segCounts map[string]map[string]VariantCounts, variants []experimentsv1alpha1.VariantSpec, controlKey string, conf float64) []SegmentResult {
	if len(segCounts) == 0 {
		return []SegmentResult{}
	}
	keys := make([]string, 0, len(segCounts))
	hasNamed := false
	for k := range segCounts {
		if k != "" && k != "all" {
			hasNamed = true
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]SegmentResult, 0, len(keys))
	for _, seg := range keys {
		if hasNamed && seg == "all" {
			continue
		}
		vm := segCounts[seg]
		ctrlC := vm[controlKey]
		var totalExp int64
		var stats []SegmentVariantStat
		bestSet := false
		var bestLift float64
		bestP := 1.0
		anySig := false

		for _, v := range variants {
			c := vm[v.Key]
			totalExp += c.Exposures
			var ratePct float64
			if c.Exposures > 0 {
				ratePct = (float64(c.Conversions) / float64(c.Exposures)) * 100
			}
			sv := SegmentVariantStat{
				Key:               v.Key,
				Name:              v.Name,
				IsControl:         v.Key == controlKey,
				Exposures:         c.Exposures,
				Conversions:       c.Conversions,
				ConversionRatePct: ratePct,
				PValue:            1,
			}
			if v.Key != controlKey && ctrlC.Exposures > 0 && c.Exposures > 0 {
				comp := ComputeVariantStats(ctrlC.Exposures, ctrlC.Conversions, c.Exposures, c.Conversions, conf)
				sv.RelativeLiftPct = comp.RelativeLiftPct
				sv.CILower = comp.CILower
				sv.CIUpper = comp.CIUpper
				sv.PValue = comp.PValue
				sv.Significant = comp.Significant
				if comp.Significant {
					anySig = true
				}
				if !bestSet || comp.RelativeLiftPct > bestLift {
					bestSet = true
					bestLift = comp.RelativeLiftPct
					bestP = comp.PValue
				}
			}
			stats = append(stats, sv)
		}
		if totalExp == 0 {
			continue
		}
		sr := SegmentResult{
			Segment:        seg,
			TotalExposures: totalExp,
			BestLiftPct:    "0.0%",
			PValue:         "1.0000",
			Significant:    anySig,
			Variants:       stats,
		}
		if bestSet {
			sr.BestLiftPct = FormatLiftPct(bestLift)
			sr.BestLiftValue = bestLift
			sr.PValue = FormatPValue(bestP)
		}
		out = append(out, sr)
	}
	return out
}

func buildMetricPulseResults(
	exp *experimentsv1alpha1.Experiment,
	primaryCounts map[string]VariantCounts,
	countsByMetric map[string]map[string]VariantCounts,
	metricDefs map[string]experimentsv1alpha1.MetricDefinition,
	controlKey string,
	conf float64,
) []MetricPulseResult {
	type metricEntry struct {
		ref  string
		role string
	}
	seen := make(map[string]bool)
	entries := make([]metricEntry, 0, 1+len(exp.Spec.GuardrailMetricRefs)+len(exp.Spec.SecondaryMetricRefs))
	addEntry := func(ref, role string) {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] {
			return
		}
		seen[ref] = true
		entries = append(entries, metricEntry{ref: ref, role: role})
	}
	addEntry(exp.Spec.PrimaryMetricRef, "primary")
	for _, g := range exp.Spec.GuardrailMetricRefs {
		addEntry(g, "guardrail")
	}
	for _, s := range exp.Spec.SecondaryMetricRefs {
		addEntry(s, "secondary")
	}

	out := make([]MetricPulseResult, 0, len(entries))
	for _, entry := range entries {
		displayName := entry.ref
		direction := experimentsv1alpha1.DirectionHigherIsBetter
		unit := experimentsv1alpha1.UnitPercent
		sourceType := experimentsv1alpha1.MetricSourceNative
		if md, ok := metricDefs[entry.ref]; ok {
			if md.Spec.DisplayName != "" {
				displayName = md.Spec.DisplayName
			}
			if md.Spec.Direction != "" {
				direction = md.Spec.Direction
			}
			if md.Spec.Unit != "" {
				unit = md.Spec.Unit
			}
			if md.Spec.SourceType != "" {
				sourceType = md.Spec.SourceType
			}
		}

		var mCounts map[string]VariantCounts
		if entry.role == "primary" {
			mCounts = primaryCounts
		} else {
			mCounts = countsByMetric[entry.ref]
		}

		ctrlExp := mCounts[controlKey].Exposures
		if ctrlExp == 0 {
			ctrlExp = primaryCounts[controlKey].Exposures
		}
		ctrlConv := mCounts[controlKey].Conversions

		pulses := make([]MetricVariantPulse, 0, len(exp.Spec.Variants))
		for _, v := range exp.Spec.Variants {
			if v.Key == controlKey {
				continue
			}
			tExp := mCounts[v.Key].Exposures
			if tExp == 0 {
				tExp = primaryCounts[v.Key].Exposures
			}
			tConv := mCounts[v.Key].Conversions
			comp := ComputeVariantStats(ctrlExp, ctrlConv, tExp, tConv, conf)
			pulses = append(pulses, MetricVariantPulse{
				VariantKey:      v.Key,
				VariantName:     v.Name,
				Exposures:       tExp,
				Conversions:     tConv,
				ControlRatePct:  comp.ControlRatePct,
				TreatRatePct:    comp.TreatRatePct,
				RelativeLiftPct: comp.RelativeLiftPct,
				AbsoluteLiftPct: comp.AbsoluteLiftPct,
				CILower:         comp.CILower,
				CIUpper:         comp.CIUpper,
				ZScore:          comp.ZScore,
				PValue:          comp.PValue,
				ObservedPower:   comp.ObservedPower,
				Significant:     comp.Significant,
				Outcome:         MetricOutcome(comp.RelativeLiftPct, comp.Significant, direction),
			})
		}

		out = append(out, MetricPulseResult{
			MetricRef:   entry.ref,
			DisplayName: displayName,
			Role:        entry.role,
			Direction:   direction,
			Unit:        unit,
			SourceType:  sourceType,
			Variants:    pulses,
		})
	}
	return out
}

// DeleteExperimentRows removes all raw events and daily rollups for an
// experiment UID inside the given workspace. Called by the finalizer before
// allowing a deleted Experiment CR to disappear.
func DeleteExperimentRows(ctx context.Context, ws database.Workspace, experimentUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM experiment_events WHERE workspace = $1 AND experiment_uid = $2`, experimentUID); err != nil {
			return fmt.Errorf("deleting experiment events: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM experiment_daily_rollups WHERE workspace = $1 AND experiment_uid = $2`, experimentUID); err != nil {
			return fmt.Errorf("deleting experiment daily rollups: %w", err)
		}
		return nil
	})
}

func generateEventID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "evt_" + hex.EncodeToString(b)
}
