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

	"github.com/modelcontextprotocol/go-sdk/mcp"
	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/surveys/surveys"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func boolPtr(b bool) *bool { return &b }

func readOnlyAnnotations() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
		OpenWorldHint:   boolPtr(false),
	}
}

func mutateAnnotations() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  false,
		OpenWorldHint:   boolPtr(false),
	}
}

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_surveys",
			Title:       "List surveys",
			Description: "List NPS, CSAT, and CES surveys in this workspace with their state, score, and response count.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"type":  map[string]any{"type": "string", "enum": []string{"nps", "csat", "ces"}},
					"state": map[string]any{"type": "string", "enum": []string{"draft", "live", "closed"}},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayReadSurveys(ctx, call, ""); err != nil {
					return nil, err
				}
				var args struct {
					Type  string `json:"type"`
					State string `json:"state"`
				}
				if err := parseJSONStrict(arguments, &args); err != nil {
					return nil, err
				}
				items, err := listSurveys(ctx, call)
				if err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				out := []map[string]any{}
				for _, s := range items {
					if args.Type != "" && string(s.Spec.Type) != args.Type {
						continue
					}
					if args.State != "" && string(s.Spec.State) != args.State {
						continue
					}
					rollup, err := surveys.SummarizeSurvey(ctx, ws, string(s.UID), s.Spec.Type)
					if err != nil {
						return nil, err
					}
					out = append(out, map[string]any{
						"name":          s.Name,
						"title":         s.Spec.Title,
						"type":          s.Spec.Type,
						"state":         s.Spec.State,
						"score":         rollup.Score,
						"responseCount": rollup.ResponseCount,
						"owner":         s.Spec.Owner,
					})
				}
				return map[string]any{"surveys": out}, nil
			},
		},
		{
			Name:        "get_survey_score",
			Title:       "Get survey score breakdown",
			Description: "Compute exact NPS (-100..100), CSAT (0..100%), or CES (0..100%) score, distribution histogram, segment breakdown, theme counts, and 14-day trend for a survey.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"survey"},
				"properties": map[string]any{
					"survey": map[string]any{"type": "string", "description": "Survey metadata.name"},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var args struct {
					Survey string `json:"survey"`
				}
				if err := parseJSONStrict(arguments, &args); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(args.Survey)
				if name == "" {
					return nil, fmt.Errorf("survey is required")
				}
				if err := mayReadSurveys(ctx, call, name); err != nil {
					return nil, err
				}
				survey, err := getSurvey(ctx, call, name)
				if err != nil {
					return nil, err
				}
				rows, err := surveys.ListResponses(ctx, db.Workspace(call.Cluster), surveys.Filter{
					SurveyUID: string(survey.UID),
					Limit:     1000,
				})
				if err != nil {
					return nil, err
				}
				summary := surveys.ComputeSummary(survey.Spec.Type, rows, time.Now().UTC())
				return map[string]any{
					"survey":  survey.Name,
					"title":   survey.Spec.Title,
					"state":   survey.Spec.State,
					"summary": summary,
				}, nil
			},
		},
		{
			Name:        "create_survey",
			Title:       "Create survey",
			Description: "Create a new draft NPS, CSAT, or CES survey in this workspace.",
			Annotations: mutateAnnotations(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "title", "prompt", "type"},
				"properties": map[string]any{
					"name":           map[string]any{"type": "string", "description": "DNS-safe survey name"},
					"title":          map[string]any{"type": "string"},
					"prompt":         map[string]any{"type": "string"},
					"type":           map[string]any{"type": "string", "enum": []string{"nps", "csat", "ces"}},
					"segmentLabel":   map[string]any{"type": "string"},
					"owner":          map[string]any{"type": "string"},
					"followUpPrompt": map[string]any{"type": "string"},
					"allowAnonymous": map[string]any{"type": "boolean"},
					"tags":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
					Group:    surveysResource.Group,
					Version:  surveysResource.Version,
					Resource: surveysResource.Resource,
					Verb:     "create",
				})
				if err != nil {
					return nil, err
				}
				if !allowed {
					return nil, fmt.Errorf("you may not create surveys in this workspace")
				}
				var args struct {
					Name           string   `json:"name"`
					Title          string   `json:"title"`
					Prompt         string   `json:"prompt"`
					Type           string   `json:"type"`
					SegmentLabel   string   `json:"segmentLabel"`
					Owner          string   `json:"owner"`
					FollowUpPrompt string   `json:"followUpPrompt"`
					AllowAnonymous bool     `json:"allowAnonymous"`
					Tags           []string `json:"tags"`
				}
				if err := parseJSONStrict(arguments, &args); err != nil {
					return nil, err
				}
				surveyType := surveysv1alpha1.SurveyType(strings.TrimSpace(args.Type))
				if _, _, err := surveys.ScoreRange(surveyType); err != nil {
					return nil, err
				}
				obj := &surveysv1alpha1.Survey{
					TypeMeta: metav1.TypeMeta{
						APIVersion: surveysv1alpha1.GroupName + "/" + surveysv1alpha1.Version,
						Kind:       "Survey",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name: strings.TrimSpace(args.Name),
					},
					Spec: surveysv1alpha1.SurveySpec{
						Title:          strings.TrimSpace(args.Title),
						Prompt:         strings.TrimSpace(args.Prompt),
						Type:           surveyType,
						State:          surveysv1alpha1.SurveyStateDraft,
						SegmentLabel:   strings.TrimSpace(args.SegmentLabel),
						Owner:          strings.TrimSpace(args.Owner),
						FollowUpPrompt: strings.TrimSpace(args.FollowUpPrompt),
						AllowAnonymous: args.AllowAnonymous,
						Tags:           surveys.NormalizeTags(args.Tags),
					},
				}
				raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
				if err != nil {
					return nil, err
				}
				created, err := call.Workspace.Resource(surveysResource).Create(ctx, &unstructured.Unstructured{Object: raw}, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				return map[string]any{"name": created.GetName(), "state": "draft", "type": surveyType}, nil
			},
		},
		{
			Name:        "launch_survey",
			Title:       "Launch survey",
			Description: "Transition a draft survey to live so it accepts responses.",
			Annotations: mutateAnnotations(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"survey"},
				"properties": map[string]any{
					"survey": map[string]any{"type": "string"},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var args struct {
					Survey string `json:"survey"`
				}
				if err := parseJSONStrict(arguments, &args); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(args.Survey)
				if name == "" {
					return nil, fmt.Errorf("survey is required")
				}
				if err := mayUpdateSurvey(ctx, call, name); err != nil {
					return nil, err
				}
				survey, err := getSurvey(ctx, call, name)
				if err != nil {
					return nil, err
				}
				if survey.Spec.State != "" && survey.Spec.State != surveysv1alpha1.SurveyStateDraft {
					return nil, fmt.Errorf("only draft surveys can be launched (current state: %s)", survey.Spec.State)
				}
				now := metav1.NewTime(time.Now().UTC())
				survey.Spec.State = surveysv1alpha1.SurveyStateLive
				survey.Spec.LaunchedAt = &now
				updated, err := updateSurvey(ctx, call, survey)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"name":       updated.Name,
					"state":      updated.Spec.State,
					"launchedAt": now.UTC().Format(time.RFC3339),
				}, nil
			},
		},
		{
			Name:        "record_survey_response",
			Title:       "Record survey response",
			Description: "Record a respondent score and optional verbatim comment on a live survey.",
			Annotations: mutateAnnotations(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"survey", "score"},
				"properties": map[string]any{
					"survey":      map[string]any{"type": "string"},
					"score":       map[string]any{"type": "integer"},
					"segment":     map[string]any{"type": "string"},
					"respondent":  map[string]any{"type": "string"},
					"campaignRef": map[string]any{"type": "string"},
					"comment":     map[string]any{"type": "string"},
					"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var args struct {
					Survey      string   `json:"survey"`
					Score       *int     `json:"score"`
					Segment     string   `json:"segment"`
					Respondent  string   `json:"respondent"`
					CampaignRef string   `json:"campaignRef"`
					Comment     string   `json:"comment"`
					Tags        []string `json:"tags"`
				}
				if err := parseJSONStrict(arguments, &args); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(args.Survey)
				if name == "" || args.Score == nil {
					return nil, fmt.Errorf("survey and score are required")
				}
				if err := mayReadSurveys(ctx, call, name); err != nil {
					return nil, err
				}
				survey, err := getSurvey(ctx, call, name)
				if err != nil {
					return nil, err
				}
				if survey.Spec.State != surveysv1alpha1.SurveyStateLive {
					return nil, fmt.Errorf("survey %q must be live to record responses (current state: %s)", survey.Name, survey.Spec.State)
				}
				ws := db.Workspace(call.Cluster)
				inserted, err := surveys.InsertResponse(ctx, ws, survey.Spec.Type, surveys.Response{
					SurveyUID:   string(survey.UID),
					SurveyName:  survey.Name,
					CampaignRef: args.CampaignRef,
					Respondent:  args.Respondent,
					Segment:     args.Segment,
					Score:       *args.Score,
					Comment:     args.Comment,
					Tags:        args.Tags,
					Source:      surveys.SourceMCP,
				})
				if err != nil {
					return nil, err
				}
				rollup, rerr := surveys.SummarizeSurvey(ctx, ws, string(survey.UID), survey.Spec.Type)
				if rerr == nil {
					_, _ = updateSurveyStatus(ctx, call, survey, rollup)
				}
				return map[string]any{
					"response": inserted,
					"score":    rollup.Score,
					"total":    rollup.ResponseCount,
				}, nil
			},
		},
		{
			Name:        "list_verbatim_feedback",
			Title:       "List verbatim feedback",
			Description: "List survey responses with optional filters by survey, sentiment, segment, theme tag, or search text.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"survey":    map[string]any{"type": "string"},
					"sentiment": map[string]any{"type": "string", "enum": []string{"promoter", "passive", "detractor", "positive", "neutral", "negative"}},
					"segment":   map[string]any{"type": "string"},
					"tag":       map[string]any{"type": "string"},
					"query":     map[string]any{"type": "string"},
					"limit":     map[string]any{"type": "integer"},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var args struct {
					Survey    string `json:"survey"`
					Sentiment string `json:"sentiment"`
					Segment   string `json:"segment"`
					Tag       string `json:"tag"`
					Query     string `json:"query"`
					Limit     int    `json:"limit"`
				}
				if err := parseJSONStrict(arguments, &args); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(args.Survey)
				if err := mayReadSurveys(ctx, call, name); err != nil {
					return nil, err
				}
				var uid string
				if name != "" {
					survey, err := getSurvey(ctx, call, name)
					if err != nil {
						return nil, err
					}
					uid = string(survey.UID)
				}
				rows, err := surveys.ListResponses(ctx, db.Workspace(call.Cluster), surveys.Filter{
					SurveyUID:  uid,
					SurveyName: name,
					Sentiment:  args.Sentiment,
					Segment:    args.Segment,
					Tag:        args.Tag,
					Query:      args.Query,
					Limit:      args.Limit,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"responses": rows, "count": len(rows)}, nil
			},
		},
		{
			Name:        "list_campaigns",
			Title:       "List survey campaigns",
			Description: "List distribution campaigns in this workspace with progress toward response targets.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"survey": map[string]any{"type": "string"},
					"state":  map[string]any{"type": "string", "enum": []string{"draft", "active", "paused", "completed"}},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayReadCampaigns(ctx, call, ""); err != nil {
					return nil, err
				}
				var args struct {
					Survey string `json:"survey"`
					State  string `json:"state"`
				}
				if err := parseJSONStrict(arguments, &args); err != nil {
					return nil, err
				}
				items, err := listCampaigns(ctx, call)
				if err != nil {
					return nil, err
				}
				out := []map[string]any{}
				for _, c := range items {
					if args.Survey != "" && c.Spec.SurveyRef != args.Survey {
						continue
					}
					if args.State != "" && string(c.Spec.State) != args.State {
						continue
					}
					out = append(out, map[string]any{
						"name":            c.Name,
						"displayName":     c.Spec.DisplayName,
						"surveyRef":       c.Spec.SurveyRef,
						"channel":         c.Spec.Channel,
						"audience":        c.Spec.Audience,
						"state":           c.Spec.State,
						"targetResponses": c.Spec.TargetResponses,
						"responseCount":   c.Status.ResponseCount,
						"completionPct":   c.Status.CompletionPct,
						"score":           c.Status.Score,
					})
				}
				return map[string]any{"campaigns": out}, nil
			},
		},
	}
}
