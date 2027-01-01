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
	"errors"
	"fmt"
	"strings"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/webhook-router/deliveries"
)

// tools registers the add-on's MCP tools for assistants in bound workspaces.
// Every tool checks caller RBAC with call.Allowed before acting.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_recent_deliveries",
			Description: "List recent webhook deliveries in this workspace, optionally filtered by endpoint name, eventType, verified status, and limit (default 50).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"endpoint":  map[string]any{"type": "string", "description": "Filter by WebhookEndpoint object name."},
					"eventType": map[string]any{"type": "string", "description": "Filter by exact event type (e.g. invoice.paid, push)."},
					"verified":  map[string]any{"type": "boolean", "description": "Filter by signature verification status."},
					"limit":     map[string]any{"type": "integer", "description": "Maximum rows to return (1-500, default 50)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Endpoint  string `json:"endpoint"`
					EventType string `json:"eventType"`
					Verified  *bool  `json:"verified"`
					Limit     int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				in.Endpoint = strings.TrimSpace(in.Endpoint)
				verb := "list"
				if in.Endpoint != "" {
					verb = "get"
				}
				if err := checkWebhookPermission(ctx, call, verb, webhookEndpoints.Resource, in.Endpoint); err != nil {
					return nil, err
				}
				found, err := deliveries.List(ctx, db.Workspace(call.Cluster), deliveries.Filter{
					Endpoint:  in.Endpoint,
					EventType: strings.TrimSpace(in.EventType),
					Verified:  in.Verified,
					Limit:     in.Limit,
				})
				if err != nil {
					return nil, fmt.Errorf("reading deliveries failed: %w", err)
				}
				return map[string]any{"deliveries": found}, nil
			},
		},
		{
			Name:        "inspect_delivery",
			Description: "Inspect a single webhook delivery by ID, including its sanitized headers, formatted payload JSON, verification status, error message, and replay count.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"deliveryID": map[string]any{"type": "string", "description": "The delivery ID (e.g. dlv_...)."},
				},
				"required":             []string{"deliveryID"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					DeliveryID string `json:"deliveryID"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				in.DeliveryID = strings.TrimSpace(in.DeliveryID)
				if in.DeliveryID == "" {
					return nil, errors.New("deliveryID is required")
				}
				if err := checkWebhookPermission(ctx, call, "list", webhookEndpoints.Resource, ""); err != nil {
					return nil, err
				}
				d, err := deliveries.Get(ctx, db.Workspace(call.Cluster), in.DeliveryID)
				if err != nil {
					if errors.Is(err, deliveries.ErrNotFound) {
						return nil, fmt.Errorf("delivery %q was not found in this workspace", in.DeliveryID)
					}
					return nil, fmt.Errorf("reading delivery failed: %w", err)
				}
				return map[string]any{"delivery": d}, nil
			},
		},
		{
			Name:        "replay_delivery",
			Description: "Replay a stored webhook delivery against its WebhookEndpoint, incrementing replayedCount and returning the replay receipt.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"endpoint":   map[string]any{"type": "string", "description": "WebhookEndpoint object name."},
					"deliveryID": map[string]any{"type": "string", "description": "Stored delivery ID to replay."},
				},
				"required":             []string{"endpoint", "deliveryID"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Endpoint   string `json:"endpoint"`
					DeliveryID string `json:"deliveryID"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				in.Endpoint = strings.TrimSpace(in.Endpoint)
				in.DeliveryID = strings.TrimSpace(in.DeliveryID)
				if in.Endpoint == "" || in.DeliveryID == "" {
					return nil, errors.New("endpoint and deliveryID are required")
				}
				if err := checkWebhookPermission(ctx, call, "get", webhookEndpoints.Resource, in.Endpoint); err != nil {
					return nil, err
				}
				if err := checkWebhookPermission(ctx, call, "create", webhookEndpoints.Resource+"/replay", in.Endpoint); err != nil {
					return nil, err
				}
				receipt, err := replayDelivery(ctx, call.Workspace, db.Workspace(call.Cluster), in.Endpoint, in.DeliveryID)
				if err != nil {
					if errors.Is(err, deliveries.ErrNotFound) {
						return nil, fmt.Errorf("delivery %q was not found for endpoint %q", in.DeliveryID, in.Endpoint)
					}
					return nil, fmt.Errorf("replay failed: %w", err)
				}
				return receipt, nil
			},
		},
		{
			Name:        "simulate_webhook",
			Description: "Generate and deliver a realistic signed sample webhook event to a WebhookEndpoint for demos and verification testing.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"endpoint":  map[string]any{"type": "string", "description": "WebhookEndpoint object name."},
					"eventType": map[string]any{"type": "string", "description": "Optional event type override (defaults based on endpoint source)."},
				},
				"required":             []string{"endpoint"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Endpoint  string `json:"endpoint"`
					EventType string `json:"eventType"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				in.Endpoint = strings.TrimSpace(in.Endpoint)
				if in.Endpoint == "" {
					return nil, errors.New("endpoint is required")
				}
				if err := checkWebhookPermission(ctx, call, "get", webhookEndpoints.Resource, in.Endpoint); err != nil {
					return nil, err
				}
				if err := checkWebhookPermission(ctx, call, "create", webhookEndpoints.Resource+"/simulate", in.Endpoint); err != nil {
					return nil, err
				}
				d, err := simulateDelivery(ctx, call.Workspace, db.Workspace(call.Cluster), in.Endpoint, in.EventType)
				if err != nil {
					return nil, fmt.Errorf("simulation failed: %w", err)
				}
				return map[string]any{"delivery": d, "simulated": true, "verified": d.Verified, "status": d.Status}, nil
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
