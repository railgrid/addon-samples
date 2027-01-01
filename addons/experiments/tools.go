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

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/experiments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// tools exposes the experiments add-on to AI assistants via MCP. Every tool
// verifies the caller's Kubernetes RBAC via call.Allowed before acting.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_experiments",
			Description: "List experiments in this workspace along with live exposure counts, relative lift, 95% CI, p-value, significance, linked repo/doc/workitem, and SRM alerts.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state": map[string]any{"type": "string", "description": "Optional filter: draft, running, paused, or concluded."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					State string `json:"state"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadExperiments(ctx, call, ""); err != nil {
					return nil, err
				}
				overview, err := buildOverview(ctx, db.Workspace(call.Cluster), call)
				if err != nil {
					return nil, err
				}
				if st := strings.TrimSpace(in.State); st != "" {
					filtered := make([]experimentSummary, 0, len(overview.Experiments))
					for _, e := range overview.Experiments {
						if e.State == st {
							filtered = append(filtered, e)
						}
					}
					overview.Experiments = filtered
				}
				return overview, nil
			},
		},
		{
			Name:        "get_experiment_results",
			Description: "Return detailed primary + guardrail metric pulse stats, 95% confidence intervals (ciLower/ciUpper), statistical power, SRM check, segment breakdown, and cumulative conversion & p-value trends for one experiment.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"experiment": map[string]any{"type": "string", "description": "Experiment object name."},
				},
				"required":             []string{"experiment"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Experiment string `json:"experiment"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Experiment)
				if name == "" {
					return nil, fmt.Errorf("experiment is required")
				}
				if err := mayReadExperiments(ctx, call, name); err != nil {
					return nil, err
				}
				exp, err := getExperiment(ctx, call, name)
				if err != nil {
					return nil, err
				}
				metricsMap := loadMetricsMap(ctx, call)
				return experiments.ComputeResultsWithMetrics(ctx, db.Workspace(call.Cluster), exp, metricsMap)
			},
		},
		{
			Name:        "create_experiment",
			Description: "Create a new draft A/B or multivariate experiment in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":                 map[string]any{"type": "string", "description": "DNS-safe object name (e.g. checkout-button-color)."},
					"displayName":          map[string]any{"type": "string"},
					"hypothesis":           map[string]any{"type": "string"},
					"owner":                map[string]any{"type": "string"},
					"primaryMetricRef":     map[string]any{"type": "string"},
					"guardrailMetricRefs":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"repositoryRef":        map[string]any{"type": "string"},
					"featureFlagKey":       map[string]any{"type": "string"},
					"tags":                 map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"trafficAllocationPct": map[string]any{"type": "integer"},
					"targetSampleSize":     map[string]any{"type": "integer"},
					"confidenceLevel":      map[string]any{"type": "number"},
					"variants": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"key":       map[string]any{"type": "string"},
								"name":      map[string]any{"type": "string"},
								"weight":    map[string]any{"type": "integer"},
								"isControl": map[string]any{"type": "boolean"},
							},
							"required": []string{"key", "name", "weight"},
						},
					},
				},
				"required":             []string{"name", "displayName", "primaryMetricRef", "variants"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name                 string                            `json:"name"`
					DisplayName          string                            `json:"displayName"`
					Hypothesis           string                            `json:"hypothesis"`
					Owner                string                            `json:"owner"`
					PrimaryMetricRef     string                            `json:"primaryMetricRef"`
					GuardrailMetricRefs  []string                          `json:"guardrailMetricRefs"`
					RepositoryRef        string                            `json:"repositoryRef"`
					FeatureFlagKey       string                            `json:"featureFlagKey"`
					Tags                 []string                          `json:"tags"`
					TrafficAllocationPct int                               `json:"trafficAllocationPct"`
					TargetSampleSize     int                               `json:"targetSampleSize"`
					ConfidenceLevel      float64                           `json:"confidenceLevel"`
					Variants             []experimentsv1alpha1.VariantSpec `json:"variants"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayCreateExperiment(ctx, call); err != nil {
					return nil, err
				}
				if err := experiments.ValidateVariants(in.Variants); err != nil {
					return nil, err
				}
				alloc := experiments.EffectiveAllocation(in.TrafficAllocationPct)
				conf := experiments.EffectiveConfidence(in.ConfidenceLevel)
				exp := &experimentsv1alpha1.Experiment{
					TypeMeta: metav1.TypeMeta{
						APIVersion: experimentsv1alpha1.SchemeGroupVersion.String(),
						Kind:       "Experiment",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name: strings.TrimSpace(in.Name),
					},
					Spec: experimentsv1alpha1.ExperimentSpec{
						DisplayName:          strings.TrimSpace(in.DisplayName),
						Hypothesis:           strings.TrimSpace(in.Hypothesis),
						Owner:                strings.TrimSpace(in.Owner),
						PrimaryMetricRef:     strings.TrimSpace(in.PrimaryMetricRef),
						GuardrailMetricRefs:  in.GuardrailMetricRefs,
						RepositoryRef:        strings.TrimSpace(in.RepositoryRef),
						FeatureFlagKey:       strings.TrimSpace(in.FeatureFlagKey),
						Tags:                 in.Tags,
						State:                experimentsv1alpha1.StateDraft,
						HashSalt:             strings.TrimSpace(in.Name) + "-salt",
						TrafficAllocationPct: alloc,
						TargetSampleSize:     in.TargetSampleSize,
						ConfidenceLevel:      conf,
						Variants:             in.Variants,
					},
				}
				obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(exp)
				if err != nil {
					return nil, err
				}
				created, err := call.Workspace.Resource(experimentsRes).Create(ctx, &unstructured.Unstructured{Object: obj}, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				return created.Object, nil
			},
		},
		{
			Name:        "assign_variant",
			Description: "Deterministically assign a subjectId to an experiment variant using SHA-256 bucketing.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"experiment": map[string]any{"type": "string"},
					"subjectId":  map[string]any{"type": "string"},
				},
				"required":             []string{"experiment", "subjectId"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Experiment string `json:"experiment"`
					SubjectID  string `json:"subjectId"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Experiment)
				if name == "" || strings.TrimSpace(in.SubjectID) == "" {
					return nil, fmt.Errorf("experiment and subjectId are required")
				}
				if err := mayReadExperiments(ctx, call, name); err != nil {
					return nil, err
				}
				exp, err := getExperiment(ctx, call, name)
				if err != nil {
					return nil, err
				}
				alloc := experiments.EffectiveAllocation(exp.Spec.TrafficAllocationPct)
				return experiments.AssignVariant(exp.Spec.HashSalt, exp.Name, strings.TrimSpace(in.SubjectID), alloc, exp.Spec.Variants), nil
			},
		},
		{
			Name:        "record_experiment_event",
			Description: "Record an exposure or conversion event (with optional segment and metricName) for an experiment and return updated statistical results.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"experiment": map[string]any{"type": "string"},
					"subjectId":  map[string]any{"type": "string"},
					"variantKey": map[string]any{"type": "string", "description": "Optional; deterministically assigned when omitted."},
					"eventType":  map[string]any{"type": "string", "enum": []string{"exposure", "conversion"}},
					"metricName": map[string]any{"type": "string"},
					"segment":    map[string]any{"type": "string", "description": "Optional dimension/segment tag (e.g. web, mobile, enterprise)."},
					"value":      map[string]any{"type": "number"},
				},
				"required":             []string{"experiment", "subjectId", "eventType"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Experiment string  `json:"experiment"`
					SubjectID  string  `json:"subjectId"`
					VariantKey string  `json:"variantKey"`
					EventType  string  `json:"eventType"`
					MetricName string  `json:"metricName"`
					Segment    string  `json:"segment"`
					Value      float64 `json:"value"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Experiment)
				if err := mayUpdateExperiment(ctx, call, name); err != nil {
					return nil, err
				}
				exp, err := getExperiment(ctx, call, name)
				if err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				recorded, err := experiments.RecordEvents(ctx, ws, exp, []experiments.EventInput{{
					SubjectID:  in.SubjectID,
					VariantKey: in.VariantKey,
					EventType:  in.EventType,
					MetricName: in.MetricName,
					Segment:    in.Segment,
					Value:      in.Value,
				}})
				if err != nil {
					return nil, err
				}
				metricsMap := loadMetricsMap(ctx, call)
				results, err := experiments.ComputeResultsWithMetrics(ctx, ws, exp, metricsMap)
				if err != nil {
					return nil, err
				}
				return map[string]any{"recorded": recorded, "results": results}, nil
			},
		},
		{
			Name:        "update_experiment_state",
			Description: "Transition an experiment lifecycle state (start, pause, or conclude).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"experiment":      map[string]any{"type": "string"},
					"state":           map[string]any{"type": "string", "enum": []string{"running", "paused", "concluded"}},
					"winningVariant":  map[string]any{"type": "string"},
					"conclusionNotes": map[string]any{"type": "string"},
				},
				"required":             []string{"experiment", "state"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Experiment      string `json:"experiment"`
					State           string `json:"state"`
					WinningVariant  string `json:"winningVariant"`
					ConclusionNotes string `json:"conclusionNotes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Experiment)
				if err := mayUpdateExperiment(ctx, call, name); err != nil {
					return nil, err
				}
				exp, err := getExperiment(ctx, call, name)
				if err != nil {
					return nil, err
				}
				current := experiments.EffectiveState(exp.Spec.State)
				if err := experiments.ValidateTransition(current, in.State); err != nil {
					return nil, err
				}
				now := metav1.NewTime(time.Now().UTC())
				exp.Spec.State = in.State
				if in.State == experimentsv1alpha1.StateRunning && exp.Spec.StartedAt == nil {
					exp.Spec.StartedAt = &now
				}
				if in.State == experimentsv1alpha1.StateConcluded {
					winner := strings.TrimSpace(in.WinningVariant)
					if winner != "" && !hasVariant(exp.Spec.Variants, winner) {
						return nil, fmt.Errorf("unknown winning variant %q", winner)
					}
					exp.Spec.ConcludedAt = &now
					exp.Spec.WinningVariant = winner
					exp.Spec.ConclusionNotes = strings.TrimSpace(in.ConclusionNotes)
				}
				return updateExperiment(ctx, call, exp)
			},
		},
		{
			Name:        "list_metrics",
			Description: "List all reusable MetricDefinitions in this workspace (including sourceType, SemanticModel/Table bindings, and experiment counts).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayReadMetrics(ctx, call); err != nil {
					return nil, err
				}
				metrics, err := listMetrics(ctx, call)
				if err != nil {
					return nil, err
				}
				return map[string]any{"metrics": metrics}, nil
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect live availability and brief resource lists for optional Railgrid platform integrations (code, worksuite, factory, agents, semantic-ai, data-warehouse).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayReadExperiments(ctx, call, ""); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "calculate_sample_size",
			Description: "Compute required sample size per arm, total sample size, and estimated run duration from baseline conversion rate, MDE (%), confidence level, and statistical power.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"baselineRate":    map[string]any{"type": "number", "description": "Baseline conversion rate as decimal (0.12) or percent (12)."},
					"mdePct":          map[string]any{"type": "number", "description": "Minimum detectable relative lift percentage (e.g. 10 for +10% relative)."},
					"confidenceLevel": map[string]any{"type": "number", "description": "Confidence level (e.g. 0.95)."},
					"power":           map[string]any{"type": "number", "description": "Target statistical power (e.g. 0.80)."},
					"variants":        map[string]any{"type": "integer", "description": "Number of experiment variants (>= 2)."},
					"dailyTraffic":    map[string]any{"type": "integer", "description": "Optional daily eligible traffic for duration estimate."},
					"allocationPct":   map[string]any{"type": "integer", "description": "Traffic allocation percentage (1..100)."},
				},
				"required":             []string{"baselineRate", "mdePct"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					BaselineRate    float64 `json:"baselineRate"`
					MDEPct          float64 `json:"mdePct"`
					ConfidenceLevel float64 `json:"confidenceLevel"`
					Power           float64 `json:"power"`
					Variants        int     `json:"variants"`
					DailyTraffic    int     `json:"dailyTraffic"`
					AllocationPct   int     `json:"allocationPct"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadExperiments(ctx, call, ""); err != nil {
					return nil, err
				}
				return experiments.ComputeSampleSize(in.BaselineRate, in.MDEPct, in.ConfidenceLevel, in.Power, in.Variants, in.DailyTraffic, in.AllocationPct), nil
			},
		},
		{
			Name:        "sync_warehouse_metrics",
			Description: "Compile metric SQL via Semantic AI and/or execute warehouse SQL via Data Warehouse to ingest exposures and conversions; returns structured preview SQL when optional add-ons are unbound.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"experiment":       map[string]any{"type": "string"},
					"metricRef":        map[string]any{"type": "string"},
					"semanticModelRef": map[string]any{"type": "string"},
					"semanticDataset":  map[string]any{"type": "string"},
					"semanticMetric":   map[string]any{"type": "string"},
					"tableRef":         map[string]any{"type": "string"},
					"sqlTemplate":      map[string]any{"type": "string"},
					"dryRun":           map[string]any{"type": "boolean"},
				},
				"required":             []string{"experiment"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Experiment string `json:"experiment"`
					SyncWarehouseInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Experiment)
				if name == "" {
					return nil, fmt.Errorf("experiment is required")
				}
				if err := mayUpdateExperiment(ctx, call, name); err != nil {
					return nil, err
				}
				exp, err := getExperiment(ctx, call, name)
				if err != nil {
					return nil, err
				}
				return syncWarehouseMetrics(ctx, db, call, exp, in.SyncWarehouseInput)
			},
		},
		{
			Name:        "publish_experiment_readout",
			Description: "Compile a Statsig-style Markdown Experiment Readout (hypothesis, SRM check, primary + guardrail lifts, 95% CI, p-value, recommendation) and publish it as a Worksuite Document.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"experiment":  map[string]any{"type": "string"},
					"title":       map[string]any{"type": "string"},
					"libraryName": map[string]any{"type": "string"},
					"notes":       map[string]any{"type": "string"},
				},
				"required":             []string{"experiment"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Experiment string `json:"experiment"`
					PublishReadoutInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Experiment)
				if name == "" {
					return nil, fmt.Errorf("experiment is required")
				}
				if err := mayUpdateExperiment(ctx, call, name); err != nil {
					return nil, err
				}
				exp, err := getExperiment(ctx, call, name)
				if err != nil {
					return nil, err
				}
				return publishExperimentReadout(ctx, db, call, exp, in.PublishReadoutInput)
			},
		},
		{
			Name:        "create_rollout_workitem",
			Description: "Create a Draft Factory WorkItem on a chosen Pipeline with rollout or feature-flag cleanup instructions and acceptance criteria (always state: Draft).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"experiment":     map[string]any{"type": "string"},
					"pipelineRef":    map[string]any{"type": "string"},
					"title":          map[string]any{"type": "string"},
					"featureFlagKey": map[string]any{"type": "string"},
					"winningVariant": map[string]any{"type": "string"},
					"action":         map[string]any{"type": "string", "enum": []string{"rollout", "cleanup", "rollback"}},
					"notes":          map[string]any{"type": "string"},
				},
				"required":             []string{"experiment"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Experiment string `json:"experiment"`
					CreateRolloutWorkItemInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Experiment)
				if name == "" {
					return nil, fmt.Errorf("experiment is required")
				}
				if err := mayUpdateExperiment(ctx, call, name); err != nil {
					return nil, err
				}
				exp, err := getExperiment(ctx, call, name)
				if err != nil {
					return nil, err
				}
				return createRolloutWorkItem(ctx, db, call, exp, in.CreateRolloutWorkItemInput)
			},
		},
	}
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
