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

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/uptime"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "get_uptime_overview",
			Description: "Get workspace-wide uptime KPIs (avg 30d uptime, monitors up/degraded/down/paused, avg p95 latency, firing alerts) and monitor summaries with recent check bars.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := mayAccess(ctx, call, monitorsGVR, "list", ""); err != nil {
					return nil, err
				}
				monitors, err := listMonitors(ctx, call)
				if err != nil {
					return nil, err
				}
				windows, err := listWindows(ctx, call)
				if err != nil {
					return nil, err
				}
				return uptime.BuildOverview(ctx, db.Workspace(call.Cluster), monitors, windows, time.Now().UTC())
			},
		},
		{
			Name:        "list_monitors",
			Description: "List all UptimeMonitors in this workspace with optional state or checkType filtering.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":     map[string]any{"type": "string", "description": "Optional filter: up, degraded, down, paused, unknown."},
					"checkType": map[string]any{"type": "string", "description": "Optional filter: http, tcp, dns, ssl, heartbeat."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					State     string `json:"state"`
					CheckType string `json:"checkType"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, monitorsGVR, "list", ""); err != nil {
					return nil, err
				}
				all, err := listMonitors(ctx, call)
				if err != nil {
					return nil, err
				}
				stateFilter := strings.ToLower(strings.TrimSpace(in.State))
				typeFilter := strings.ToLower(strings.TrimSpace(in.CheckType))
				filtered := make([]uptimev1alpha1.UptimeMonitor, 0, len(all))
				for _, m := range all {
					if stateFilter != "" && strings.ToLower(string(m.Status.State)) != stateFilter {
						continue
					}
					if typeFilter != "" && strings.ToLower(string(m.Spec.CheckType)) != typeFilter {
						continue
					}
					filtered = append(filtered, m)
				}
				return map[string]any{"monitors": filtered}, nil
			},
		},
		{
			Name:        "create_monitor",
			Description: "Create a new UptimeMonitor in this workspace (http, tcp, dns, ssl, or heartbeat).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":            map[string]any{"type": "string", "description": "DNS-safe object name."},
					"displayName":     map[string]any{"type": "string", "description": "Human-readable monitor name."},
					"checkType":       map[string]any{"type": "string", "description": "http, tcp, dns, ssl, or heartbeat."},
					"target":          map[string]any{"type": "string", "description": "URL, host:port, domain, or heartbeat key."},
					"method":          map[string]any{"type": "string", "description": "Optional HTTP method (default GET)."},
					"expectedStatus":  map[string]any{"type": "integer", "description": "Optional expected HTTP status code."},
					"timeoutSeconds":  map[string]any{"type": "integer", "description": "Timeout budget in seconds (default 10)."},
					"intervalSeconds": map[string]any{"type": "integer", "description": "Check interval in seconds (default 60)."},
					"region":          map[string]any{"type": "string", "description": "Probe region label."},
					"alertPolicyRef":  map[string]any{"type": "string", "description": "Optional AlertPolicy name."},
					"tags":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required":             []string{"name", "displayName", "checkType", "target"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name            string   `json:"name"`
					DisplayName     string   `json:"displayName"`
					CheckType       string   `json:"checkType"`
					Target          string   `json:"target"`
					Method          string   `json:"method"`
					ExpectedStatus  int      `json:"expectedStatus"`
					TimeoutSeconds  int      `json:"timeoutSeconds"`
					IntervalSeconds int      `json:"intervalSeconds"`
					Region          string   `json:"region"`
					AlertPolicyRef  string   `json:"alertPolicyRef"`
					Tags            []string `json:"tags"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, monitorsGVR, "create", ""); err != nil {
					return nil, err
				}
				ct := uptimev1alpha1.CheckType(strings.ToLower(strings.TrimSpace(in.CheckType)))
				if err := uptime.ValidateCheckType(ct); err != nil {
					return nil, err
				}
				mon := &uptimev1alpha1.UptimeMonitor{
					ObjectMeta: metav1.ObjectMeta{Name: strings.TrimSpace(in.Name)},
					Spec: uptimev1alpha1.UptimeMonitorSpec{
						DisplayName:     strings.TrimSpace(in.DisplayName),
						CheckType:       ct,
						Target:          strings.TrimSpace(in.Target),
						Method:          strings.TrimSpace(in.Method),
						ExpectedStatus:  in.ExpectedStatus,
						TimeoutSeconds:  in.TimeoutSeconds,
						IntervalSeconds: in.IntervalSeconds,
						Region:          strings.TrimSpace(in.Region),
						AlertPolicyRef:  strings.TrimSpace(in.AlertPolicyRef),
						Tags:            in.Tags,
					},
				}
				created, err := createMonitorObj(ctx, call, mon)
				if err != nil {
					return nil, err
				}
				return map[string]any{"monitor": created}, nil
			},
		},
		{
			Name:        "record_check_result",
			Description: "Record a synthetic probe or heartbeat check result for an UptimeMonitor and recalculate its rolling availability and latency metrics.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"monitor":          map[string]any{"type": "string", "description": "UptimeMonitor object name."},
					"status":           map[string]any{"type": "string", "description": "up, degraded, or down."},
					"statusCode":       map[string]any{"type": "integer", "description": "Optional HTTP or protocol status code."},
					"latencyMs":        map[string]any{"type": "integer", "description": "Response latency in milliseconds (>= 0)."},
					"region":           map[string]any{"type": "string", "description": "Optional probe region."},
					"sslDaysRemaining": map[string]any{"type": "integer", "description": "Optional TLS certificate days remaining."},
					"errorMessage":     map[string]any{"type": "string", "description": "Optional failure or degradation note."},
					"checkedAt":        map[string]any{"type": "string", "description": "Optional RFC 3339 check timestamp."},
				},
				"required":             []string{"monitor", "status"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Monitor string `json:"monitor"`
					recordCheckInput
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Monitor)
				if name == "" {
					return nil, fmt.Errorf("monitor is required")
				}
				if err := mayAccess(ctx, call, monitorsGVR, "update", name); err != nil {
					return nil, err
				}
				check, mon, err := recordCheckAndRecompute(ctx, db, call, name, in.recordCheckInput)
				if err != nil {
					return nil, err
				}
				return map[string]any{"check": check, "monitor": mon}, nil
			},
		},
		{
			Name:        "get_monitor_checks",
			Description: "Fetch recent check-run history for a monitor (or across the workspace), with optional escaped text search.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"monitor":    map[string]any{"type": "string", "description": "Optional UptimeMonitor object name."},
					"monitorUID": map[string]any{"type": "string", "description": "Optional UptimeMonitor UID."},
					"search":     map[string]any{"type": "string", "description": "Optional literal search across error message, region, status, or monitor name."},
					"limit":      map[string]any{"type": "integer", "description": "Max checks to return (default 50, max 500)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Monitor    string `json:"monitor"`
					MonitorUID string `json:"monitorUID"`
					Search     string `json:"search"`
					Limit      int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, monitorsGVR, "list", ""); err != nil {
					return nil, err
				}
				if in.Monitor != "" && in.MonitorUID != "" {
					mon, err := getMonitor(ctx, call, in.Monitor)
					if err != nil {
						return nil, err
					}
					if string(mon.UID) != in.MonitorUID {
						return nil, fmt.Errorf("monitorUID does not match monitor name")
					}
				}
				limit := in.Limit
				if limit <= 0 {
					limit = 50
				}
				checks, err := uptime.ListChecks(ctx, db.Workspace(call.Cluster), uptime.CheckFilter{
					MonitorUID:  in.MonitorUID,
					MonitorName: in.Monitor,
					Search:      in.Search,
					Limit:       limit,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"checks": checks}, nil
			},
		},
		{
			Name:        "pause_monitor",
			Description: "Pause or resume an UptimeMonitor in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"monitor": map[string]any{"type": "string", "description": "UptimeMonitor object name."},
					"paused":  map[string]any{"type": "boolean", "description": "True to pause (default), false to resume."},
				},
				"required":             []string{"monitor"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Monitor string `json:"monitor"`
					Paused  *bool  `json:"paused"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Monitor)
				if name == "" {
					return nil, fmt.Errorf("monitor is required")
				}
				if err := mayAccess(ctx, call, monitorsGVR, "update", name); err != nil {
					return nil, err
				}
				paused := true
				if in.Paused != nil {
					paused = *in.Paused
				}
				mon, err := setMonitorPaused(ctx, db, call, name, paused)
				if err != nil {
					return nil, err
				}
				return map[string]any{"monitor": mon}, nil
			},
		},
		{
			Name:        "get_sla_report",
			Description: "Generate an SLA availability and latency percentile report across all monitors over the requested window in days (default 30).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"days": map[string]any{"type": "integer", "description": "Number of days to aggregate (1..365, default 30)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Days int `json:"days"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, monitorsGVR, "list", ""); err != nil {
					return nil, err
				}
				days := in.Days
				if days <= 0 {
					days = 30
				}
				if days > 365 {
					return nil, fmt.Errorf("days must be between 1 and 365")
				}
				return uptime.BuildSLAReport(ctx, db.Workspace(call.Cluster), days, time.Now().UTC())
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect optional Railgrid platform integrations (Edges, Infrastructure, Worksuite, Factory, Agents) in this workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := mayAccess(ctx, call, monitorsGVR, "list", ""); err != nil {
					return nil, err
				}
				return gatherIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_sla_report",
			Description: "Generate a Markdown SLA report for a monitor and publish it to Worksuite (documentlibraries/default/create-document), returning a Markdown preview if Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"monitor": map[string]any{"type": "string", "description": "UptimeMonitor object name."},
					"library": map[string]any{"type": "string", "description": "Optional Worksuite library name (defaults to first library or virtual default)."},
					"title":   map[string]any{"type": "string", "description": "Optional document title."},
					"days":    map[string]any{"type": "integer", "description": "SLA window in days (1..365, default 30)."},
					"notes":   map[string]any{"type": "string", "description": "Optional executive notes."},
				},
				"required":             []string{"monitor"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Monitor string `json:"monitor"`
					publishSLAReportRequest
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Monitor)
				if name == "" {
					return nil, fmt.Errorf("monitor is required")
				}
				if err := mayAccess(ctx, call, monitorsGVR, "update", name); err != nil {
					return nil, err
				}
				return performPublishSLAReport(ctx, db, call, name, in.publishSLAReportRequest)
			},
		},
		{
			Name:        "create_remediation_workitem",
			Description: "Create a Factory remediation WorkItem for a monitor strictly in state Draft (never Active). Returns a copyable Draft manifest if Factory is unavailable or has Draft enum schema lag.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"monitor":            map[string]any{"type": "string", "description": "UptimeMonitor object name."},
					"pipelineRef":        map[string]any{"type": "string", "description": "Optional Factory Pipeline name."},
					"title":              map[string]any{"type": "string", "description": "Optional WorkItem title."},
					"description":        map[string]any{"type": "string", "description": "Optional scope/description."},
					"acceptanceCriteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"priority":           map[string]any{"type": "integer", "description": "Optional priority integer."},
				},
				"required":             []string{"monitor"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Monitor string `json:"monitor"`
					createRemediationWorkItemRequest
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Monitor)
				if name == "" {
					return nil, fmt.Errorf("monitor is required")
				}
				if err := mayAccess(ctx, call, monitorsGVR, "update", name); err != nil {
					return nil, err
				}
				return performCreateRemediationWorkItem(ctx, db, call, name, in.createRemediationWorkItemRequest)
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
