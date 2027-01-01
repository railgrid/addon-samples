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
	"net/url"
	"strconv"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/market-radar/radar"
)

// tools are the add-on's MCP tools. Every tool enforces call.Allowed before
// reading from Postgres or polling a WatchSource.
func tools(db *database.DB, fetcher *radar.Fetcher) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "search_radar",
			Description: "Search discovered market radar items across WatchSources in this workspace by category, source, keyword, and lookback window.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"category":  map[string]any{"type": "string", "enum": []string{"competitor", "ecosystem", "release", "industry"}, "description": "Optional category filter."},
					"source":    map[string]any{"type": "string", "description": "Optional WatchSource name filter."},
					"q":         map[string]any{"type": "string", "description": "Optional case-insensitive keyword filter matching title, summary, or source name."},
					"sinceDays": map[string]any{"type": "integer", "minimum": 1, "maximum": 365, "description": "Lookback window in days (default 7)."},
					"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 500, "description": "Maximum number of items to return (default 100)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Category  string `json:"category"`
					Source    string `json:"source"`
					Q         string `json:"q"`
					SinceDays int    `json:"sinceDays"`
					Limit     int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				vals := url.Values{}
				if in.Category != "" {
					vals.Set("category", in.Category)
				}
				if in.Source != "" {
					vals.Set("source", in.Source)
				}
				if in.Q != "" {
					vals.Set("q", in.Q)
				}
				if in.SinceDays != 0 {
					vals.Set("sinceDays", strconv.Itoa(in.SinceDays))
				}
				if in.Limit != 0 {
					vals.Set("limit", strconv.Itoa(in.Limit))
				}
				filter, err := parseItemFilter(vals)
				if err != nil {
					return nil, err
				}
				if err := mayReadWatchSources(ctx, call, ""); err != nil {
					return nil, err
				}
				items, err := radar.Search(ctx, db.Workspace(call.Cluster), filter)
				if err != nil {
					return nil, fmt.Errorf("searching radar items failed: %w", err)
				}
				return map[string]any{
					"sinceDays": filter.SinceDays,
					"category":  filter.Category,
					"source":    filter.Source,
					"q":         filter.Query,
					"items":     items,
				}, nil
			},
		},
		{
			Name:        "get_market_digest",
			Description: "Return grouped counts by category and WatchSource plus the newest discovered market radar items in the lookback window.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sinceDays": map[string]any{"type": "integer", "minimum": 1, "maximum": 365, "description": "Lookback window in days (default 7)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					SinceDays int `json:"sinceDays"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				vals := url.Values{}
				if in.SinceDays != 0 {
					vals.Set("sinceDays", strconv.Itoa(in.SinceDays))
				}
				days, err := parseSinceDays(vals)
				if err != nil {
					return nil, err
				}
				if err := mayReadWatchSources(ctx, call, ""); err != nil {
					return nil, err
				}
				digest, err := radar.BuildDigest(ctx, db.Workspace(call.Cluster), days, 12)
				if err != nil {
					return nil, fmt.Errorf("building market digest failed: %w", err)
				}
				return digest, nil
			},
		},
		{
			Name:        "poll_source",
			Description: "Trigger an immediate poll of a named WatchSource and return newItems, totalItems, contentHash, and lastPolledAt.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "WatchSource object name to poll immediately."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Name == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := mayPollWatchSource(ctx, call, in.Name); err != nil {
					return nil, err
				}
				res, err := pollWatchSourceNow(ctx, db, fetcher, call, in.Name)
				if err != nil {
					return nil, fmt.Errorf("polling watchsource %q failed: %w", in.Name, err)
				}
				return res, nil
			},
		},
	}
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("the arguments are not what the tool's input schema says: %w", err)
	}
	return nil
}
