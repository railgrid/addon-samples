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

	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_vendors",
			Description: "List SaaS vendors in this workspace with risk scores, spend, and compliance status. Optionally filter by category, riskTier, status, or search text.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"category": map[string]any{"type": "string", "description": "Filter by category (infrastructure, security, data, productivity, finance, devtools, other)."},
					"riskTier": map[string]any{"type": "string", "description": "Filter by risk tier (critical, high, medium, low)."},
					"status":   map[string]any{"type": "string", "description": "Filter by status (active, under_review, deprecated, blocked)."},
					"search":   map[string]any{"type": "string", "description": "Case-insensitive substring match against name, displayName, domain, or department."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Category string `json:"category"`
					RiskTier string `json:"riskTier"`
					Status   string `json:"status"`
					Search   string `json:"search"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, vendorsRes.Resource, "", "list"); err != nil {
					return nil, err
				}
				vendors, err := listVendors(ctx, call)
				if err != nil {
					return nil, err
				}
				allRows, err := assessments.ListAll(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, err
				}
				byVendor := groupAssessmentsByVendor(allRows)
				now := time.Now().UTC()
				q := strings.ToLower(strings.TrimSpace(in.Search))

				out := []map[string]any{}
				for i := range vendors {
					v := &vendors[i]
					if in.Category != "" && v.Spec.Category != in.Category {
						continue
					}
					if in.RiskTier != "" && v.Spec.RiskTier != in.RiskTier {
						continue
					}
					if in.Status != "" && v.Spec.Status != in.Status {
						continue
					}
					if q != "" {
						hay := strings.ToLower(strings.Join([]string{v.Name, v.Spec.DisplayName, v.Spec.Domain, v.Spec.Department}, " "))
						if !strings.Contains(hay, q) {
							continue
						}
					}
					rb := assessments.ComputeRiskScore(v, byVendor[string(v.UID)], now)
					exp := assessments.ComputeExpiryStatus(&v.Spec, now)
					out = append(out, map[string]any{
						"name":               v.Name,
						"displayName":        v.Spec.DisplayName,
						"domain":             v.Spec.Domain,
						"category":           v.Spec.Category,
						"department":         v.Spec.Department,
						"status":             v.Spec.Status,
						"riskTier":           v.Spec.RiskTier,
						"riskScore":          rb.Total,
						"annualSpendCents":   v.Spec.AnnualSpendCents,
						"renewalDate":        v.Spec.RenewalDate,
						"soc2ExpiresAt":      v.Spec.SOC2ExpiresAt,
						"soc2Expired":        exp.SOC2Expired,
						"soc2ExpiringSoon":   exp.SOC2ExpiringSoon,
						"dpaSigned":          v.Spec.DPASigned,
						"ssoEnabled":         v.Spec.SSOEnabled,
						"subprocessor":       v.Spec.Subprocessor,
						"dataClassification": v.Spec.DataClassification,
					})
				}
				return map[string]any{"count": len(out), "vendors": out}, nil
			},
		},
		{
			Name:        "get_vendor_risk",
			Description: "Get a vendor's full deterministic risk score breakdown, compliance expiry flags, security reviews, and open findings.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"vendorName": map[string]any{"type": "string", "description": "Vendor object name."},
				},
				"required":             []string{"vendorName"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					VendorName string `json:"vendorName"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.VendorName) == "" {
					return nil, fmt.Errorf("vendorName is required")
				}
				if err := checkAllowed(ctx, call, vendorsRes.Resource, in.VendorName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, securityReviewsRes.Resource, "", "list"); err != nil {
					return nil, err
				}
				return buildVendorDetail(ctx, db.Workspace(call.Cluster), call, in.VendorName, time.Now().UTC())
			},
		},
		{
			Name:        "start_security_review",
			Description: "Start a new SecurityReview for a vendor and atomically seed its 8 default SOC2/DPA/SSO/DR control checklist items.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"vendorName":    map[string]any{"type": "string", "description": "Target Vendor object name."},
					"title":         map[string]any{"type": "string", "description": "Review title (optional)."},
					"reviewType":    map[string]any{"type": "string", "description": "onboarding, annual, incident, or renewal."},
					"reviewerEmail": map[string]any{"type": "string", "description": "Assigned reviewer email."},
					"targetDate":    map[string]any{"type": "string", "description": "Target completion date (YYYY-MM-DD)."},
				},
				"required":             []string{"vendorName"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					VendorName    string `json:"vendorName"`
					Title         string `json:"title"`
					ReviewType    string `json:"reviewType"`
					ReviewerEmail string `json:"reviewerEmail"`
					TargetDate    string `json:"targetDate"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.VendorName) == "" {
					return nil, fmt.Errorf("vendorName is required")
				}
				if err := checkAllowed(ctx, call, vendorsRes.Resource, in.VendorName, "get"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, securityReviewsRes.Resource, "", "create"); err != nil {
					return nil, err
				}
				return startReviewAction(ctx, db.Workspace(call.Cluster), call, in.VendorName, startReviewInput{
					Title:         in.Title,
					ReviewType:    in.ReviewType,
					ReviewerEmail: in.ReviewerEmail,
					TargetDate:    in.TargetDate,
				})
			},
		},
		{
			Name:        "record_vendor_assessment",
			Description: "Record the result (pending, pass, fail, na), severity, finding note, and remediation info for a control item in a SecurityReview.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reviewName":        map[string]any{"type": "string", "description": "SecurityReview object name."},
					"controlCode":       map[string]any{"type": "string", "description": "Control code (e.g. ACC-01, ENC-01, CMP-01)."},
					"result":            map[string]any{"type": "string", "description": "pending, pass, fail, or na."},
					"severity":          map[string]any{"type": "string", "description": "critical, high, medium, or low."},
					"findingNote":       map[string]any{"type": "string", "description": "Evidence or finding details."},
					"remediationDue":    map[string]any{"type": "string", "description": "Remediation due date (YYYY-MM-DD)."},
					"remediationStatus": map[string]any{"type": "string", "description": "none, open, mitigated, or accepted."},
				},
				"required":             []string{"reviewName", "controlCode", "result"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					ReviewName        string `json:"reviewName"`
					ControlCode       string `json:"controlCode"`
					Result            string `json:"result"`
					Severity          string `json:"severity"`
					FindingNote       string `json:"findingNote"`
					RemediationDue    string `json:"remediationDue"`
					RemediationStatus string `json:"remediationStatus"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.ReviewName) == "" {
					return nil, fmt.Errorf("reviewName is required")
				}
				if err := checkAllowed(ctx, call, securityReviewsRes.Resource, in.ReviewName, "update"); err != nil {
					return nil, err
				}
				return recordAssessmentAction(ctx, db.Workspace(call.Cluster), call, in.ReviewName, recordAssessmentInput{
					ControlCode:       in.ControlCode,
					Result:            in.Result,
					Severity:          in.Severity,
					FindingNote:       in.FindingNote,
					RemediationDue:    in.RemediationDue,
					RemediationStatus: in.RemediationStatus,
				})
			},
		},
		{
			Name:        "complete_security_review",
			Description: "Finalize a SecurityReview as approved, conditional, or rejected. Blocks approval with open critical findings unless overrideReason is provided.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reviewName":     map[string]any{"type": "string", "description": "SecurityReview object name."},
					"status":         map[string]any{"type": "string", "description": "approved, conditional, or rejected."},
					"summary":        map[string]any{"type": "string", "description": "Decision summary."},
					"conditionsNote": map[string]any{"type": "string", "description": "Conditions required for conditional approval."},
					"overrideReason": map[string]any{"type": "string", "description": "Required to approve with unresolved critical findings."},
				},
				"required":             []string{"reviewName", "status"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					ReviewName     string `json:"reviewName"`
					Status         string `json:"status"`
					Summary        string `json:"summary"`
					ConditionsNote string `json:"conditionsNote"`
					OverrideReason string `json:"overrideReason"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.ReviewName) == "" {
					return nil, fmt.Errorf("reviewName is required")
				}
				if err := checkAllowed(ctx, call, securityReviewsRes.Resource, in.ReviewName, "update"); err != nil {
					return nil, err
				}
				return completeReviewAction(ctx, db.Workspace(call.Cluster), call, in.ReviewName, completeReviewInput{
					Status:         in.Status,
					Summary:        in.Summary,
					ConditionsNote: in.ConditionsNote,
					OverrideReason: in.OverrideReason,
				})
			},
		},
		{
			Name:        "get_expiring_compliance",
			Description: "List expired or upcoming SOC 2 attestations, DPAs, and contract renewals within a day window (default 45 days).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"withinDays": map[string]any{"type": "integer", "description": "Window in days (default 45)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					WithinDays int `json:"withinDays"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, vendorsRes.Resource, "", "list"); err != nil {
					return nil, err
				}
				vendors, err := listVendors(ctx, call)
				if err != nil {
					return nil, err
				}
				days := in.WithinDays
				if days <= 0 {
					days = assessments.ExpiringSoonDays
				}
				items := assessments.BuildWatchlist(vendors, time.Now().UTC(), days)
				return map[string]any{"withinDays": days, "count": len(items), "items": items}, nil
			},
		},
		{
			Name:        "get_spend_summary",
			Description: "Get exact integer annual and monthly SaaS spend rollups in USD cents by category, department, and risk tier.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := checkAllowed(ctx, call, vendorsRes.Resource, "", "list"); err != nil {
					return nil, err
				}
				vendors, err := listVendors(ctx, call)
				if err != nil {
					return nil, err
				}
				return assessments.ComputeSpendRollups(vendors), nil
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect availability of optional Railgrid platform integrations (worksuite, code, agents) in the current workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := checkAllowed(ctx, call, vendorsRes.Resource, "", "list"); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_risk_memo",
			Description: "Publish an executive Risk Memo Markdown Document for a SecurityReview to Worksuite (documentlibraries/default/create-document), returning previewMarkdown if Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reviewName":  map[string]any{"type": "string", "description": "SecurityReview object name."},
					"title":       map[string]any{"type": "string", "description": "Optional document title."},
					"libraryName": map[string]any{"type": "string", "description": "Optional Worksuite library name (defaults to default)."},
					"notes":       map[string]any{"type": "string", "description": "Optional analyst notes appended to the Risk Memo."},
				},
				"required":             []string{"reviewName"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					ReviewName  string `json:"reviewName"`
					Title       string `json:"title"`
					LibraryName string `json:"libraryName"`
					Notes       string `json:"notes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.ReviewName) == "" {
					return nil, fmt.Errorf("reviewName is required")
				}
				if err := checkAllowed(ctx, call, securityReviewsRes.Resource, in.ReviewName, "get"); err != nil {
					return nil, err
				}
				return publishRiskMemoAction(ctx, db, call, in.ReviewName, PublishRiskMemoInput{
					Title:       in.Title,
					LibraryName: in.LibraryName,
					Notes:       in.Notes,
				})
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
