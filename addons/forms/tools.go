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
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	formsv1alpha1 "github.com/railgrid/addon-samples/addons/forms/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/forms/forms"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// tools registers the add-on's MCP tools. Every tool enforces call.Allowed
// before reading or mutating any workspace object or database row.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_forms",
			Description: "List forms in this workspace with status, category, field count, and submission count.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status": map[string]any{"type": "string", "enum": []string{"draft", "published", "closed"}, "description": "Optional status filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Status string `json:"status"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccessForm(ctx, call, "", "list"); err != nil {
					return nil, err
				}
				allForms, err := listForms(ctx, call.Workspace)
				if err != nil {
					return nil, err
				}
				statsMap, err := forms.AllStats(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, fmt.Errorf("reading submission counts: %w", err)
				}
				sort.Slice(allForms, func(i, j int) bool { return allForms[i].Name < allForms[j].Name })
				out := make([]forms.FormSummary, 0, len(allForms))
				filterStatus := strings.TrimSpace(in.Status)
				for _, f := range allForms {
					st := forms.EffectiveStatus(f.Spec.Status)
					if filterStatus != "" && st != filterStatus {
						continue
					}
					stat := statsMap[string(f.UID)]
					condCount := 0
					for _, fld := range f.Spec.Fields {
						if fld.ShowIfField != "" {
							condCount++
						}
					}
					out = append(out, forms.FormSummary{
						Name:                f.Name,
						UID:                 string(f.UID),
						Title:               f.Spec.Title,
						Description:         f.Spec.Description,
						Status:              st,
						Category:            f.Spec.Category,
						FieldCount:          len(f.Spec.Fields),
						AllowAnonymous:      f.Spec.AllowAnonymous,
						Tags:                f.Spec.Tags,
						SubmissionCount:     stat.SubmissionCount,
						LastSubmissionAt:    stat.LastSubmissionAt,
						CompletionRate:      f.Status.CompletionRate,
						ConditionalFieldCnt: condCount,
					})
				}
				return map[string]any{"forms": out, "count": len(out)}, nil
			},
		},
		{
			Name:        "get_form_schema",
			Description: "Get the full field schema, conditional display rules, and status of a form by name.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"form": map[string]any{"type": "string", "description": "Form object name."},
				},
				"required":             []string{"form"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Form string `json:"form"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Form) == "" {
					return nil, fmt.Errorf("form is required")
				}
				if err := mayAccessForm(ctx, call, in.Form, "get"); err != nil {
					return nil, err
				}
				form, err := getForm(ctx, call.Workspace, in.Form)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"name":   form.Name,
					"uid":    string(form.UID),
					"spec":   form.Spec,
					"status": form.Status,
				}, nil
			},
		},
		{
			Name:        "create_form",
			Description: "Create a new Form object in this workspace with validated fields and optional conditional rules.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":                map[string]any{"type": "string", "description": "DNS-safe object name (e.g. customer-feedback)."},
					"title":               map[string]any{"type": "string", "description": "Human-readable title."},
					"description":         map[string]any{"type": "string"},
					"category":            map[string]any{"type": "string"},
					"status":              map[string]any{"type": "string", "enum": []string{"draft", "published", "closed"}},
					"allowAnonymous":      map[string]any{"type": "boolean"},
					"confirmationMessage": map[string]any{"type": "string"},
					"tags":                map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"fields": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"key":          map[string]any{"type": "string"},
								"label":        map[string]any{"type": "string"},
								"type":         map[string]any{"type": "string", "enum": []string{"text", "textarea", "email", "number", "select", "boolean", "rating"}},
								"required":     map[string]any{"type": "boolean"},
								"options":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
								"placeholder":  map[string]any{"type": "string"},
								"showIfField":  map[string]any{"type": "string"},
								"showIfEquals": map[string]any{"type": "string"},
							},
							"required": []string{"key", "label", "type"},
						},
					},
				},
				"required":             []string{"name", "title", "fields"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name                string                    `json:"name"`
					Title               string                    `json:"title"`
					Description         string                    `json:"description"`
					Category            string                    `json:"category"`
					Status              string                    `json:"status"`
					AllowAnonymous      bool                      `json:"allowAnonymous"`
					ConfirmationMessage string                    `json:"confirmationMessage"`
					Tags                []string                  `json:"tags"`
					Fields              []formsv1alpha1.FormField `json:"fields"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccessForm(ctx, call, "", "create"); err != nil {
					return nil, err
				}
				spec := formsv1alpha1.FormSpec{
					Title:               strings.TrimSpace(in.Title),
					Description:         strings.TrimSpace(in.Description),
					Category:            strings.TrimSpace(in.Category),
					Status:              forms.EffectiveStatus(in.Status),
					AllowAnonymous:      in.AllowAnonymous,
					ConfirmationMessage: strings.TrimSpace(in.ConfirmationMessage),
					Tags:                in.Tags,
					Fields:              in.Fields,
				}
				if err := forms.ValidateSpec(&spec); err != nil {
					return nil, err
				}
				form := &formsv1alpha1.Form{
					ObjectMeta: metav1.ObjectMeta{Name: strings.TrimSpace(in.Name)},
					Spec:       spec,
				}
				created, err := createForm(ctx, call.Workspace, form)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"name":   created.Name,
					"uid":    string(created.UID),
					"status": created.Spec.Status,
					"fields": len(created.Spec.Fields),
				}, nil
			},
		},
		{
			Name:        "submit_form",
			Description: "Validate answers against a published form's schema (including conditional visibility) and record a submission.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"form":            map[string]any{"type": "string", "description": "Form object name."},
					"answers":         map[string]any{"type": "object", "description": "Map of field key to answer value."},
					"submittedBy":     map[string]any{"type": "string"},
					"source":          map[string]any{"type": "string"},
					"durationSeconds": map[string]any{"type": "integer", "minimum": 0},
				},
				"required":             []string{"form", "answers"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Form            string         `json:"form"`
					Answers         map[string]any `json:"answers"`
					SubmittedBy     string         `json:"submittedBy"`
					Source          string         `json:"source"`
					DurationSeconds int            `json:"durationSeconds"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Form) == "" {
					return nil, fmt.Errorf("form is required")
				}
				if err := mayAccessForm(ctx, call, in.Form, "get"); err != nil {
					return nil, err
				}
				form, err := getForm(ctx, call.Workspace, in.Form)
				if err != nil {
					return nil, err
				}
				if forms.EffectiveStatus(form.Spec.Status) != formsv1alpha1.FormStatePublished {
					return nil, fmt.Errorf("form %q is %s and does not accept submissions", form.Name, forms.EffectiveStatus(form.Spec.Status))
				}
				answers, err := forms.ValidateAnswers(form.Spec.Fields, in.Answers)
				if err != nil {
					return nil, err
				}
				submittedBy := strings.TrimSpace(in.SubmittedBy)
				if submittedBy == "" && call.Caller != nil {
					submittedBy = strings.TrimSpace(call.Caller.GetName())
				}
				if submittedBy == "" {
					if !form.Spec.AllowAnonymous {
						return nil, fmt.Errorf("this form requires an authenticated submitter")
					}
					submittedBy = "anonymous"
				}
				source := strings.TrimSpace(in.Source)
				if source == "" {
					source = "mcp"
				}
				sub := forms.Submission{
					ID:              forms.NewID(),
					FormUID:         string(form.UID),
					FormName:        form.Name,
					SubmittedBy:     submittedBy,
					Answers:         answers,
					Source:          source,
					DurationSeconds: max(0, in.DurationSeconds),
					SubmittedAt:     time.Now().UTC(),
				}
				ws := db.Workspace(call.Cluster)
				if err := forms.Insert(ctx, ws, sub); err != nil {
					return nil, fmt.Errorf("storing submission: %w", err)
				}
				count := refreshFormStatus(ctx, call.Workspace, ws, form)
				return map[string]any{"submission": sub, "submissionCount": count}, nil
			},
		},
		{
			Name:        "get_form_analytics",
			Description: "Get submission analytics for a form: completion rate, average duration, option distributions, rating averages, and numeric stats.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"form": map[string]any{"type": "string", "description": "Form object name."},
				},
				"required":             []string{"form"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Form string `json:"form"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Form) == "" {
					return nil, fmt.Errorf("form is required")
				}
				if err := mayAccessForm(ctx, call, in.Form, "get"); err != nil {
					return nil, err
				}
				form, err := getForm(ctx, call.Workspace, in.Form)
				if err != nil {
					return nil, err
				}
				subs, err := forms.List(ctx, db.Workspace(call.Cluster), forms.Filter{FormUID: string(form.UID), Limit: 1000})
				if err != nil {
					return nil, fmt.Errorf("reading submissions: %w", err)
				}
				return forms.ComputeAnalytics(form, subs), nil
			},
		},
		{
			Name:        "list_submissions",
			Description: "List recent form submissions ordered newest-first, optionally filtered by form name or formUID.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"form":    map[string]any{"type": "string"},
					"formUID": map[string]any{"type": "string"},
					"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 1000},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Form    string `json:"form"`
					FormUID string `json:"formUID"`
					Limit   int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				verb := "list"
				if strings.TrimSpace(in.Form) != "" {
					verb = "get"
				}
				if err := mayAccessForm(ctx, call, strings.TrimSpace(in.Form), verb); err != nil {
					return nil, err
				}
				subs, err := forms.List(ctx, db.Workspace(call.Cluster), forms.Filter{
					FormName: strings.TrimSpace(in.Form),
					FormUID:  strings.TrimSpace(in.FormUID),
					Limit:    in.Limit,
				})
				if err != nil {
					return nil, fmt.Errorf("reading submissions: %w", err)
				}
				return map[string]any{"submissions": subs, "count": len(subs)}, nil
			},
		},
		{
			Name:        "export_submissions_csv",
			Description: "Export all submissions for a form as RFC-4180 CSV with suggested filename.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"form": map[string]any{"type": "string", "description": "Form object name."},
				},
				"required":             []string{"form"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Form string `json:"form"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Form) == "" {
					return nil, fmt.Errorf("form is required")
				}
				if err := mayAccessForm(ctx, call, in.Form, "get"); err != nil {
					return nil, err
				}
				form, err := getForm(ctx, call.Workspace, in.Form)
				if err != nil {
					return nil, err
				}
				subs, err := forms.List(ctx, db.Workspace(call.Cluster), forms.Filter{FormUID: string(form.UID), Limit: 1000})
				if err != nil {
					return nil, fmt.Errorf("reading submissions: %w", err)
				}
				return forms.BuildCSV(form, subs), nil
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
