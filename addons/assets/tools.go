/*
Copyright 2026 The Railgrid Contrib Authors.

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

	"github.com/railgrid/addon-samples/addons/assets/assets"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_assets",
			Description: "List and search hardware assets, SaaS license pools, cloud devices, and peripherals with book value and seat counts.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"assetType": map[string]any{"type": "string", "description": "Filter by type: hardware, saas_license, cloud_device, peripheral."},
					"state":     map[string]any{"type": "string", "description": "Filter by state: in_stock, assigned, maintenance, retired."},
					"category":  map[string]any{"type": "string", "description": "Filter by AssetCategory name."},
					"search":    map[string]any{"type": "string", "description": "Substring match on tag, name, vendor, serial, or assignee."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ AssetType, State, Category, Search string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, assetsGVR, "", "list"); err != nil {
					return nil, err
				}
				all, err := listAssets(ctx, call.Workspace)
				if err != nil {
					return nil, err
				}
				allCats, err := listCategories(ctx, call.Workspace)
				if err != nil {
					return nil, err
				}
				cats := categoryMap(allCats)
				countsMap, err := assets.AllAssetCounts(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, err
				}
				q := strings.ToLower(strings.TrimSpace(in.Search))
				now := time.Now().UTC()
				items := []assetSummary{}
				for _, a := range all {
					if in.AssetType != "" && a.Spec.AssetType != in.AssetType {
						continue
					}
					if in.State != "" && a.Spec.State != in.State {
						continue
					}
					if in.Category != "" && a.Spec.CategoryRef != in.Category {
						continue
					}
					if q != "" {
						hay := strings.ToLower(strings.Join([]string{a.Name, a.Spec.AssetTag, a.Spec.DisplayName, a.Spec.Vendor, a.Spec.SerialNumber, a.Spec.AssignedTo}, " "))
						if !strings.Contains(hay, q) {
							continue
						}
					}
					items = append(items, summarizeAsset(a, cats, countsMap[string(a.UID)], now))
				}
				return map[string]any{"count": len(items), "assets": items}, nil
			},
		},
		{
			Name:        "get_asset_detail",
			Description: "Get full metadata, category depreciation policy, assignments history, and maintenance log for a single asset.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Asset object name."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Name string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, assetsGVR, in.Name, "get"); err != nil {
					return nil, err
				}
				out, _, _, _, err := buildAssetDetail(ctx, db, call, in.Name)
				if err != nil {
					return nil, err
				}
				return out, nil
			},
		},
		{
			Name:        "checkout_asset",
			Description: "Check out a hardware asset or assign SaaS license seat(s) with advisory-lock capacity enforcement.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "assigneeName"},
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "Asset object name."},
					"assigneeName":  map[string]any{"type": "string", "description": "Full name of assignee."},
					"assigneeEmail": map[string]any{"type": "string", "description": "Email of assignee."},
					"department":    map[string]any{"type": "string", "description": "Department or team."},
					"seatCount":     map[string]any{"type": "integer", "description": "Seats to assign (default 1)."},
					"dueReturnAt":   map[string]any{"type": "string", "description": "Optional return date (YYYY-MM-DD or RFC 3339)."},
					"note":          map[string]any{"type": "string", "description": "Optional assignment note."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
					checkoutReq
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, assetsGVR, in.Name, "update"); err != nil {
					return nil, err
				}
				res, _, _, err := performCheckout(ctx, db, call, in.Name, in.checkoutReq)
				return res, err
			},
		},
		{
			Name:        "checkin_asset",
			Description: "Return an active asset checkout or SaaS seat assignment.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":         map[string]any{"type": "string", "description": "Asset object name."},
					"assignmentId": map[string]any{"type": "string", "description": "Specific assignment ID; omits to return latest active."},
					"note":         map[string]any{"type": "string", "description": "Optional return note."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
					checkinReq
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, assetsGVR, in.Name, "update"); err != nil {
					return nil, err
				}
				res, _, _, err := performCheckin(ctx, db, call, in.Name, in.checkinReq)
				return res, err
			},
		},
		{
			Name:        "log_asset_maintenance",
			Description: "Log a repair, inspection, firmware update, renewal, or incident event for an asset.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "kind", "summary"},
				"properties": map[string]any{
					"name":        map[string]any{"type": "string", "description": "Asset object name."},
					"kind":        map[string]any{"type": "string", "description": "Event kind: repair, inspection, firmware, renewal, incident."},
					"summary":     map[string]any{"type": "string", "description": "Short description of work performed."},
					"costCents":   map[string]any{"type": "integer", "description": "Cost in exact integer cents."},
					"performedBy": map[string]any{"type": "string", "description": "Person or vendor who performed the work."},
					"nextDueAt":   map[string]any{"type": "string", "description": "Next audit/renewal date (YYYY-MM-DD or RFC 3339)."},
					"setState":    map[string]any{"type": "string", "description": "Optional state transition (e.g. maintenance or in_stock)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
					maintenanceReq
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, assetsGVR, in.Name, "update"); err != nil {
					return nil, err
				}
				res, _, _, err := performLogMaintenance(ctx, db, call, in.Name, in.maintenanceReq)
				return res, err
			},
		},
		{
			Name:        "get_license_utilization",
			Description: "Summarize SaaS seat utilization, cost per seat, annual run-rate, and underutilized or oversubscribed pools.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"onlyAlerts": map[string]any{"type": "boolean", "description": "If true, return only non-healthy license pools."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ OnlyAlerts bool }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, assetsGVR, "", "list"); err != nil {
					return nil, err
				}
				return buildLicenses(ctx, db, call, in.OnlyAlerts)
			},
		},
		{
			Name:        "get_warranty_alerts",
			Description: "List non-retired assets whose warranty or SaaS renewal is expired or due within N days (default 30).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"days": map[string]any{"type": "integer", "description": "Look-ahead horizon in days (default 30, max 365)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Days int }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if in.Days <= 0 || in.Days > 365 {
					in.Days = 30
				}
				if err := checkAllowed(ctx, call, assetsGVR, "", "list"); err != nil {
					return nil, err
				}
				all, err := listAssets(ctx, call.Workspace)
				if err != nil {
					return nil, err
				}
				allCats, err := listCategories(ctx, call.Workspace)
				if err != nil {
					return nil, err
				}
				cats := categoryMap(allCats)
				countsMap, err := assets.AllAssetCounts(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, err
				}
				now := time.Now().UTC()
				alerts := []assetSummary{}
				for _, a := range all {
					s := summarizeAsset(a, cats, countsMap[string(a.UID)], now)
					if s.State == "retired" || !s.HasWarrantyDate {
						continue
					}
					if s.DaysUntilWarranty <= in.Days {
						alerts = append(alerts, s)
					}
				}
				return map[string]any{"horizonDays": in.Days, "count": len(alerts), "alerts": alerts}, nil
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
