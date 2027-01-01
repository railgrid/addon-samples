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
	"time"

	"github.com/railgrid/addon-samples/addons/standups/standups"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_standup_teams",
			Description: "List all standup teams with today's check-in counts, 7-day participation rate, average mood, and active blocker counts.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := checkAllowed(ctx, call, standupTeamsGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				return buildOverview(ctx, db.Workspace(call.Cluster), call, "", time.Now().UTC())
			},
		},
		{
			Name:        "get_team_standups",
			Description: "Get a team's prompts, member streaks and participation leaderboard, recent check-ins, and active blockers.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"team": map[string]any{"type": "string", "description": "StandupTeam object name."},
					"date": map[string]any{"type": "string", "description": "Optional YYYY-MM-DD date; defaults to today in the team timezone."},
					"days": map[string]any{"type": "integer", "description": "Number of recent days of entries to include (default 14)."},
				},
				"required":             []string{"team"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Team string `json:"team"`
					Date string `json:"date"`
					Days int    `json:"days"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Team == "" {
					return nil, fmt.Errorf("team is required")
				}
				if err := checkAllowed(ctx, call, standupTeamsGVR.Resource, in.Team, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, checkinPromptsGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				return buildTeamDetail(ctx, db.Workspace(call.Cluster), call, in.Team, in.Date, in.Days, time.Now().UTC())
			},
		},
		{
			Name:        "submit_standup_checkin",
			Description: "Submit or idempotently update a daily standup check-in for a team member.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"team":        map[string]any{"type": "string", "description": "StandupTeam object name."},
					"promptName":  map[string]any{"type": "string", "description": "CheckinPrompt object name (optional if the team has one active prompt)."},
					"entryDate":   map[string]any{"type": "string", "description": "Entry date YYYY-MM-DD (defaults to today in the team timezone)."},
					"authorName":  map[string]any{"type": "string", "description": "Display name of the check-in author."},
					"authorEmail": map[string]any{"type": "string", "description": "Email address of the check-in author."},
					"yesterday":   map[string]any{"type": "string", "description": "What was completed yesterday."},
					"today":       map[string]any{"type": "string", "description": "What is planned for today."},
					"blockerText": map[string]any{"type": "string", "description": "Optional blocker description."},
					"mood":        map[string]any{"type": "integer", "minimum": 1, "maximum": 5, "description": "Mood score from 1 (struggling) to 5 (thriving)."},
					"answers":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				},
				"required":             []string{"team", "authorEmail", "mood"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Team string `json:"team"`
					submitCheckinInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Team == "" {
					return nil, fmt.Errorf("team is required")
				}
				if err := checkAllowed(ctx, call, standupTeamsGVR.Resource, in.Team, "update"); err != nil {
					return nil, err
				}
				entry, err := performSubmitCheckin(ctx, db.Workspace(call.Cluster), call, in.Team, in.submitCheckinInput)
				if err != nil {
					return nil, err
				}
				return map[string]any{"entry": entry}, nil
			},
		},
		{
			Name:        "list_open_blockers",
			Description: "List blockers across the workspace (defaults to active open and escalated blockers).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status": map[string]any{"type": "string", "enum": []string{"active", "open", "escalated", "resolved", "all"}},
					"team":   map[string]any{"type": "string", "description": "Optional StandupTeam name filter."},
					"limit":  map[string]any{"type": "integer", "description": "Max items to return (default 200)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Status string `json:"status"`
					Team   string `json:"team"`
					Limit  int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, standupTeamsGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				if in.Status == "" {
					in.Status = "active"
				}
				return standups.ListBlockers(ctx, db.Workspace(call.Cluster), standups.BlockerFilter{
					Status: in.Status,
					Team:   in.Team,
					Limit:  in.Limit,
				}, time.Now().UTC())
			},
		},
		{
			Name:        "escalate_standup_blocker",
			Description: "Escalate an open blocker entry and optionally assign an owner.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"team":    map[string]any{"type": "string", "description": "StandupTeam object name."},
					"entryId": map[string]any{"type": "string", "description": "Check-in entry ID containing the blocker."},
					"owner":   map[string]any{"type": "string", "description": "Optional email or name of the escalation owner."},
				},
				"required":             []string{"team", "entryId"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Team string `json:"team"`
					escalateBlockerInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Team == "" {
					return nil, fmt.Errorf("team is required")
				}
				if err := checkAllowed(ctx, call, standupTeamsGVR.Resource, in.Team, "update"); err != nil {
					return nil, err
				}
				entry, err := performEscalateBlocker(ctx, db.Workspace(call.Cluster), call, in.Team, in.escalateBlockerInput)
				if err != nil {
					return nil, err
				}
				return map[string]any{"entry": entry}, nil
			},
		},
		{
			Name:        "resolve_standup_blocker",
			Description: "Mark a standup blocker entry as resolved with a resolution note.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"team":       map[string]any{"type": "string", "description": "StandupTeam object name."},
					"entryId":    map[string]any{"type": "string", "description": "Check-in entry ID containing the blocker."},
					"resolution": map[string]any{"type": "string", "description": "Summary of how the blocker was resolved."},
				},
				"required":             []string{"team", "entryId"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Team string `json:"team"`
					resolveBlockerInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Team == "" {
					return nil, fmt.Errorf("team is required")
				}
				if err := checkAllowed(ctx, call, standupTeamsGVR.Resource, in.Team, "update"); err != nil {
					return nil, err
				}
				entry, err := performResolveBlocker(ctx, db.Workspace(call.Cluster), call, in.Team, in.resolveBlockerInput)
				if err != nil {
					return nil, err
				}
				return map[string]any{"entry": entry}, nil
			},
		},
		{
			Name:        "generate_standup_digest",
			Description: "Generate a Markdown standup digest across teams for a date range.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"from": map[string]any{"type": "string", "description": "Start date YYYY-MM-DD (defaults to 6 days before to)."},
					"to":   map[string]any{"type": "string", "description": "End date YYYY-MM-DD (defaults to today UTC)."},
					"team": map[string]any{"type": "string", "description": "Optional StandupTeam name filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					From string `json:"from"`
					To   string `json:"to"`
					Team string `json:"team"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, standupTeamsGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				return buildDigest(ctx, db.Workspace(call.Cluster), call, in.From, in.To, in.Team, time.Now().UTC())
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
