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

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/feedback-board/feedback"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_feature_requests",
			Description: "List feature requests ranked by ARR-weighted priority, vote count, ARR impact, or recency, with optional board, status, and search filters.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"board":  map[string]any{"type": "string", "description": "Filter by FeedbackBoard object name."},
					"status": map[string]any{"type": "string", "enum": []string{"under-review", "planned", "in-progress", "shipped", "closed"}},
					"sort":   map[string]any{"type": "string", "enum": []string{"priority", "votes", "impact", "newest"}},
					"q":      map[string]any{"type": "string", "description": "Search query matching title, description, category, or tags."},
					"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Board  string `json:"board"`
					Status string `json:"status"`
					Sort   string `json:"sort"`
					Q      string `json:"q"`
					Limit  int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				if in.Status != "" {
					if err := feedback.ValidateStatus(in.Status); err != nil {
						return nil, err
					}
				}
				reqs, err := listFeatureRequests(ctx, call)
				if err != nil {
					return nil, err
				}
				stats, err := feedback.StatsByRequest(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, err
				}
				items, summary := feedback.BuildLeaderboard(reqs, stats, feedback.LeaderboardFilter{
					Board: in.Board, Status: in.Status, Sort: in.Sort, Query: in.Q, Limit: in.Limit,
				})
				return map[string]any{"items": items, "summary": summary}, nil
			},
		},
		{
			Name:        "get_request_detail",
			Description: "Get a single FeatureRequest with its ARR-weighted priority score, voter breakdown, and threaded comments.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "FeatureRequest object name."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, name, "get"); err != nil {
					return nil, err
				}
				fr, err := getFeatureRequest(ctx, call, name)
				if err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				votes, err := feedback.ListVotes(ctx, ws, string(fr.UID), "")
				if err != nil {
					return nil, err
				}
				comments, err := feedback.ListComments(ctx, ws, string(fr.UID), "")
				if err != nil {
					return nil, err
				}
				st, err := feedback.StatsForRequest(ctx, ws, string(fr.UID))
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"request":  feedback.SummarizeRequest(*fr, st),
					"votes":    votes,
					"comments": comments,
				}, nil
			},
		},
		{
			Name:        "submit_feature_request",
			Description: "Create a new FeatureRequest on a FeedbackBoard.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"boardRef", "title"},
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "Optional DNS-label object name; generated from title if omitted."},
					"boardRef":      map[string]any{"type": "string", "description": "FeedbackBoard object name."},
					"title":         map[string]any{"type": "string"},
					"description":   map[string]any{"type": "string"},
					"category":      map[string]any{"type": "string"},
					"status":        map[string]any{"type": "string", "enum": []string{"under-review", "planned", "in-progress", "shipped", "closed"}},
					"targetQuarter": map[string]any{"type": "string"},
					"authorName":    map[string]any{"type": "string"},
					"authorEmail":   map[string]any{"type": "string"},
					"tags":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name          string   `json:"name"`
					BoardRef      string   `json:"boardRef"`
					Title         string   `json:"title"`
					Description   string   `json:"description"`
					Category      string   `json:"category"`
					Status        string   `json:"status"`
					TargetQuarter string   `json:"targetQuarter"`
					AuthorName    string   `json:"authorName"`
					AuthorEmail   string   `json:"authorEmail"`
					Tags          []string `json:"tags"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, "", "create"); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.BoardRef) == "" || strings.TrimSpace(in.Title) == "" {
					return nil, fmt.Errorf("boardRef and title are required")
				}
				status := feedback.NormalizeStatus(in.Status)
				if err := feedback.ValidateStatus(status); err != nil {
					return nil, err
				}
				name := feedback.SanitizeSlug(in.Name)
				if name == "" {
					name = feedback.SanitizeSlug(in.Title)
				}
				if name == "" {
					return nil, fmt.Errorf("could not derive a valid object name from title")
				}
				obj := &feedbackv1alpha1.FeatureRequest{
					TypeMeta: metav1.TypeMeta{
						APIVersion: feedbackv1alpha1.SchemeGroupVersion.String(),
						Kind:       "FeatureRequest",
					},
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: feedbackv1alpha1.FeatureRequestSpec{
						BoardRef:      strings.TrimSpace(in.BoardRef),
						Title:         strings.TrimSpace(in.Title),
						Description:   strings.TrimSpace(in.Description),
						Category:      strings.TrimSpace(in.Category),
						Status:        status,
						TargetQuarter: strings.TrimSpace(in.TargetQuarter),
						AuthorName:    strings.TrimSpace(in.AuthorName),
						AuthorEmail:   strings.TrimSpace(in.AuthorEmail),
						Tags:          in.Tags,
					},
				}
				raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
				if err != nil {
					return nil, err
				}
				created, err := call.Workspace.Resource(featureRequestsGVR).Create(ctx, &unstructured.Unstructured{Object: raw}, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				var fr feedbackv1alpha1.FeatureRequest
				if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &fr); err != nil {
					return nil, err
				}
				return feedback.SummarizeRequest(fr, feedback.RequestStats{}), nil
			},
		},
		{
			Name:        "cast_vote",
			Description: "Cast or update a deduplicated ARR-weighted vote on a FeatureRequest.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"request"},
				"properties": map[string]any{
					"request":     map[string]any{"type": "string", "description": "FeatureRequest object name."},
					"voterId":     map[string]any{"type": "string"},
					"voterEmail":  map[string]any{"type": "string"},
					"accountName": map[string]any{"type": "string"},
					"arrCents":    map[string]any{"type": "integer", "minimum": 0},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request     string `json:"request"`
					VoterID     string `json:"voterId"`
					VoterEmail  string `json:"voterEmail"`
					AccountName string `json:"accountName"`
					ARRCents    int64  `json:"arrCents"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Request)
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, name, "update"); err != nil {
					return nil, err
				}
				fr, err := getFeatureRequest(ctx, call, name)
				if err != nil {
					return nil, err
				}
				vote := feedback.Vote{
					RequestUID:  string(fr.UID),
					RequestName: fr.Name,
					VoterID:     resolveVoterID(in.VoterID, in.VoterEmail, call),
					VoterEmail:  strings.TrimSpace(in.VoterEmail),
					AccountName: strings.TrimSpace(in.AccountName),
					ARRCents:    in.ARRCents,
				}
				if err := feedback.ValidateVoteInput(vote); err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				if err := feedback.UpsertVote(ctx, ws, vote); err != nil {
					return nil, err
				}
				st, err := syncRequestStatus(ctx, call, ws, fr)
				if err != nil {
					return nil, err
				}
				return map[string]any{"request": fr.Name, "vote": vote, "stats": st, "score": feedback.FormatPriorityScore(st.VoteCount, st.ImpactARRCents)}, nil
			},
		},
		{
			Name:        "add_comment",
			Description: "Add a threaded comment (optionally marked as Official Team) to a FeatureRequest.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"request", "body"},
				"properties": map[string]any{
					"request":    map[string]any{"type": "string", "description": "FeatureRequest object name."},
					"author":     map[string]any{"type": "string"},
					"body":       map[string]any{"type": "string"},
					"isOfficial": map[string]any{"type": "boolean"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request    string `json:"request"`
					Author     string `json:"author"`
					Body       string `json:"body"`
					IsOfficial bool   `json:"isOfficial"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Request)
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, name, "update"); err != nil {
					return nil, err
				}
				fr, err := getFeatureRequest(ctx, call, name)
				if err != nil {
					return nil, err
				}
				author := strings.TrimSpace(in.Author)
				if author == "" && call.Caller != nil {
					author = call.Caller.GetName()
				}
				if author == "" {
					author = "Workspace member"
				}
				ws := db.Workspace(call.Cluster)
				saved, err := feedback.AddComment(ctx, ws, feedback.Comment{
					RequestUID:  string(fr.UID),
					RequestName: fr.Name,
					Author:      author,
					IsOfficial:  in.IsOfficial,
					Body:        strings.TrimSpace(in.Body),
				})
				if err != nil {
					return nil, err
				}
				st, err := syncRequestStatus(ctx, call, ws, fr)
				if err != nil {
					return nil, err
				}
				return map[string]any{"comment": saved, "stats": st}, nil
			},
		},
		{
			Name:        "transition_request",
			Description: "Transition a FeatureRequest status (under-review, planned, in-progress, shipped, closed) and optionally set targetQuarter.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"request", "status"},
				"properties": map[string]any{
					"request":       map[string]any{"type": "string"},
					"status":        map[string]any{"type": "string", "enum": []string{"under-review", "planned", "in-progress", "shipped", "closed"}},
					"targetQuarter": map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request       string `json:"request"`
					Status        string `json:"status"`
					TargetQuarter string `json:"targetQuarter"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Request)
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, name, "update"); err != nil {
					return nil, err
				}
				if err := feedback.ValidateStatus(in.Status); err != nil {
					return nil, err
				}
				fr, err := transitionFeatureRequest(ctx, call, name, in.Status, in.TargetQuarter)
				if err != nil {
					return nil, err
				}
				return map[string]any{"request": fr.Name, "status": fr.Spec.Status, "targetQuarter": fr.Spec.TargetQuarter}, nil
			},
		},
		{
			Name:        "get_roadmap_summary",
			Description: "Return the product roadmap grouped into Planned, In Progress, and Shipped columns alongside recent Changelog entries.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				if err := requireResourceAccess(ctx, call, changelogGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				reqs, err := listFeatureRequests(ctx, call)
				if err != nil {
					return nil, err
				}
				entries, err := listChangelogEntries(ctx, call)
				if err != nil {
					return nil, err
				}
				stats, err := feedback.StatsByRequest(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, err
				}
				return feedback.BuildRoadmap(reqs, stats, entries), nil
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect live availability and sample resources for optional Railgrid platform integrations (worksuite, factory, planner, code, agents).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "create_prd_doc",
			Description: "Generate and publish a Product Requirements Document (PRD) for a FeatureRequest into Worksuite (returns previewMarkdown and available=false if Worksuite is unbound).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"request"},
				"properties": map[string]any{
					"request":     map[string]any{"type": "string", "description": "FeatureRequest object name."},
					"title":       map[string]any{"type": "string"},
					"libraryName": map[string]any{"type": "string"},
					"notes":       map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request     string `json:"request"`
					Title       string `json:"title"`
					LibraryName string `json:"libraryName"`
					Notes       string `json:"notes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Request)
				if name == "" {
					return nil, fmt.Errorf("request is required")
				}
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, name, "update"); err != nil {
					return nil, err
				}
				fr, err := getFeatureRequest(ctx, call, name)
				if err != nil {
					return nil, err
				}
				return createWorksuitePRD(ctx, db, call, fr, CreatePRDDocInput{
					Title:       in.Title,
					LibraryName: in.LibraryName,
					Notes:       in.Notes,
				})
			},
		},
		{
			Name:        "promote_to_factory",
			Description: "Promote a FeatureRequest to a Draft-only Factory WorkItem (returns copyable Draft YAML/JSON manifest when Factory is unbound or rejects Draft due to schema lag).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"request"},
				"properties": map[string]any{
					"request":            map[string]any{"type": "string", "description": "FeatureRequest object name."},
					"pipelineRef":        map[string]any{"type": "string"},
					"title":              map[string]any{"type": "string"},
					"notes":              map[string]any{"type": "string"},
					"acceptanceCriteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Request            string   `json:"request"`
					PipelineRef        string   `json:"pipelineRef"`
					Title              string   `json:"title"`
					Notes              string   `json:"notes"`
					AcceptanceCriteria []string `json:"acceptanceCriteria"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Request)
				if name == "" {
					return nil, fmt.Errorf("request is required")
				}
				if err := requireResourceAccess(ctx, call, featureRequestsGVR.Resource, name, "update"); err != nil {
					return nil, err
				}
				fr, err := getFeatureRequest(ctx, call, name)
				if err != nil {
					return nil, err
				}
				return promoteRequestToFactory(ctx, db, call, fr, PromoteFactoryInput{
					PipelineRef:        in.PipelineRef,
					Title:              in.Title,
					Notes:              in.Notes,
					AcceptanceCriteria: in.AcceptanceCriteria,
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
