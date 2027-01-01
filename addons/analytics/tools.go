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

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/analytics/controllers"
	"github.com/railgrid/addon-samples/addons/analytics/insights"
	"github.com/railgrid/addon-samples/addons/analytics/providers"
)

// tools registers the add-on's MCP tools. Every tool verifies caller RBAC
// through call.Allowed before acting as the add-on.
func tools(db *database.DB, store insights.Store) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "run_analytics_query",
			Description: "Run a trend, funnel, or retention analytics query against an AnalyticsSource in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"source":         map[string]any{"type": "string", "description": "AnalyticsSource object name."},
					"insightType":    map[string]any{"type": "string", "enum": []string{"trend", "funnel", "retention"}, "description": "Query type."},
					"events":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Event names to query."},
					"rangeDays":      map[string]any{"type": "integer", "description": "Lookback window in days (default 14)."},
					"breakdownBy":    map[string]any{"type": "string", "description": "Optional property to break down trend results by."},
					"featureFlagKey": map[string]any{"type": "string", "description": "Optional feature flag key to compare variant conversion lift."},
				},
				"required":             []string{"source", "insightType", "events"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Source         string   `json:"source"`
					InsightType    string   `json:"insightType"`
					Events         []string `json:"events"`
					RangeDays      int      `json:"rangeDays"`
					BreakdownBy    string   `json:"breakdownBy"`
					FeatureFlagKey string   `json:"featureFlagKey"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Source == "" {
					return nil, fmt.Errorf("source is required")
				}
				if err := mayAccess(ctx, call, analyticsSources.Resource, in.Source, "get"); err != nil {
					return nil, err
				}
				valid, err := providers.ValidateQuery(providers.QueryInput{
					InsightType:    in.InsightType,
					Events:         in.Events,
					RangeDays:      in.RangeDays,
					BreakdownBy:    in.BreakdownBy,
					FeatureFlagKey: in.FeatureFlagKey,
				})
				if err != nil {
					return nil, err
				}
				src, err := controllers.GetAnalyticsSource(ctx, call.Workspace, in.Source)
				if err != nil {
					return nil, fmt.Errorf("loading AnalyticsSource %q: %w", in.Source, err)
				}
				provider, err := controllers.BuildProvider(ctx, call.Workspace, src)
				if err != nil {
					return nil, err
				}
				return provider.RunQuery(ctx, valid)
			},
		},
		{
			Name:        "list_insights_summary",
			Description: "List the latest computed KPI snapshot summary for every SavedInsight in this workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := mayAccess(ctx, call, savedInsights.Resource, "", "list"); err != nil {
					return nil, err
				}
				found, err := store.Summary(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, fmt.Errorf("reading insights summary failed: %w", err)
				}
				return map[string]any{"insights": found}, nil
			},
		},
		{
			Name:        "refresh_insight",
			Description: "Recompute a SavedInsight now and persist a new snapshot to the add-on database.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"insight": map[string]any{"type": "string", "description": "SavedInsight object name."},
				},
				"required":             []string{"insight"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Insight string `json:"insight"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Insight == "" {
					return nil, fmt.Errorf("insight is required")
				}
				if err := mayAccess(ctx, call, savedInsights.Resource, in.Insight, "get"); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, savedInsights.Resource, in.Insight, "update"); err != nil {
					return nil, err
				}
				snap, err := controllers.RefreshInsightDynamic(ctx, call.Workspace, db.Workspace(call.Cluster), in.Insight)
				if err != nil {
					return nil, err
				}
				return snap, nil
			},
		},
	}
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}
