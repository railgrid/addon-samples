/*
Copyright 2026 The Railgrid Contributors.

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
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/recruiting/recruiting"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_job_openings",
			Description: "List job openings in this workspace with headcount, candidate counts, scorecard totals, and days open.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":      map[string]any{"type": "string", "description": "Filter by state: draft, open, paused, or closed."},
					"department": map[string]any{"type": "string", "description": "Filter by department (case-insensitive substring)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ State, Department string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, jobOpeningsRes, "", "list"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, candidatesRes, "", "list"); err != nil {
					return nil, err
				}
				jobs, err := listJobOpenings(ctx, call)
				if err != nil {
					return nil, err
				}
				cands, err := listCandidates(ctx, call)
				if err != nil {
					return nil, err
				}
				counts, err := recruiting.CountsByJob(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, fmt.Errorf("reading scorecard counts failed: %w", err)
				}
				now := time.Now().UTC()
				stateFilter := strings.TrimSpace(in.State)
				deptFilter := strings.ToLower(strings.TrimSpace(in.Department))
				out := make([]recruiting.JobView, 0, len(jobs))
				for _, j := range jobs {
					jv := recruiting.BuildJobView(j, cands, counts[j.Name], now)
					if stateFilter != "" && jv.State != stateFilter {
						continue
					}
					if deptFilter != "" && !strings.Contains(strings.ToLower(jv.Department), deptFilter) {
						continue
					}
					out = append(out, jv)
				}
				return map[string]any{"openings": out, "count": len(out)}, nil
			},
		},
		{
			Name:        "list_candidates",
			Description: "List candidates in this workspace with current stage, source, scorecard count, exact average score (hundredths), and days in stage.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"job":    map[string]any{"type": "string", "description": "Filter by JobOpening object name."},
					"stage":  map[string]any{"type": "string", "description": "Filter by pipeline stage."},
					"source": map[string]any{"type": "string", "description": "Filter by source channel."},
					"query":  map[string]any{"type": "string", "description": "Substring search against full name, email, or current company."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Job, Stage, Source, Query string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, jobOpeningsRes, "", "list"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, candidatesRes, "", "list"); err != nil {
					return nil, err
				}
				jobs, err := listJobOpenings(ctx, call)
				if err != nil {
					return nil, err
				}
				cands, err := listCandidates(ctx, call)
				if err != nil {
					return nil, err
				}
				stats, err := recruiting.StatsByCandidate(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, fmt.Errorf("reading candidate scorecard stats failed: %w", err)
				}
				jobMap := make(map[string]*recruitingv1alpha1.JobOpening, len(jobs))
				for _, j := range jobs {
					jobMap[j.Name] = j
				}
				now := time.Now().UTC()
				q := strings.ToLower(strings.TrimSpace(in.Query))
				out := make([]recruiting.CandidateView, 0, len(cands))
				for _, c := range cands {
					v := recruiting.BuildCandidateView(c, jobMap[c.Spec.JobRef], stats[string(c.UID)], now)
					if in.Job != "" && v.JobRef != in.Job {
						continue
					}
					if in.Stage != "" && v.Stage != in.Stage {
						continue
					}
					if in.Source != "" && v.Source != in.Source {
						continue
					}
					if q != "" && !strings.Contains(strings.ToLower(v.FullName), q) &&
						!strings.Contains(strings.ToLower(v.Email), q) &&
						!strings.Contains(strings.ToLower(v.CurrentCompany), q) {
						continue
					}
					out = append(out, v)
				}
				return map[string]any{"candidates": out, "count": len(out)}, nil
			},
		},
		{
			Name:        "get_candidate_detail",
			Description: "Get a candidate's full profile, parent job opening, structured interview scorecards, criterion averages, and recommendation breakdown.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Candidate object name."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Name string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := checkAllowed(ctx, call, candidatesRes, name, "get"); err != nil {
					return nil, err
				}
				detail, _, _, err := buildCandidateDetail(ctx, db, call, name)
				return detail, err
			},
		},
		{
			Name:        "advance_candidate_stage",
			Description: "Transition a candidate to a new pipeline stage with terminal-stage and job headcount guards.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":            map[string]any{"type": "string", "description": "Candidate object name."},
					"stage":           map[string]any{"type": "string", "description": "Target stage: applied, screen, interview, onsite, offer, hired, rejected, or withdrawn."},
					"rejectionReason": map[string]any{"type": "string", "description": "Reason when moving to rejected or withdrawn."},
					"reopen":          map[string]any{"type": "boolean", "description": "Set true to reopen a candidate from hired, rejected, or withdrawn."},
					"overrideReason":  map[string]any{"type": "string", "description": "Required when hiring beyond the job opening headcount."},
					"notes":           map[string]any{"type": "string", "description": "Optional note to append to the candidate record."},
				},
				"required":             []string{"name", "stage"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name            string `json:"name"`
					Stage           string `json:"stage"`
					RejectionReason string `json:"rejectionReason"`
					Reopen          bool   `json:"reopen"`
					OverrideReason  string `json:"overrideReason"`
					Notes           string `json:"notes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := checkAllowed(ctx, call, candidatesRes, name, "update"); err != nil {
					return nil, err
				}
				out, _, _, err := executeAdvanceStage(ctx, db, call, name, advanceStageInput{
					Stage:           in.Stage,
					RejectionReason: in.RejectionReason,
					Reopen:          in.Reopen,
					OverrideReason:  in.OverrideReason,
					Notes:           in.Notes,
				})
				return out, err
			},
		},
		{
			Name:        "submit_interview_scorecard",
			Description: "Submit a structured 1-4 interview scorecard for a candidate. Duplicate scorecards from the same reviewer at the same stage are rejected.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":             map[string]any{"type": "string", "description": "Candidate object name."},
					"stage":            map[string]any{"type": "string", "description": "Interview stage; defaults to the candidate's current stage."},
					"interviewerName":  map[string]any{"type": "string", "description": "Reviewer display name."},
					"interviewerEmail": map[string]any{"type": "string", "description": "Reviewer email (used for duplicate-reviewer guard)."},
					"recommendation":   map[string]any{"type": "string", "description": "One of: strong_no, no, yes, strong_yes."},
					"overallScore":     map[string]any{"type": "integer", "minimum": 1, "maximum": 4, "description": "Overall rating from 1 (strong no) to 4 (strong yes)."},
					"criteriaScores":   map[string]any{"type": "object", "description": "Map of rubric criterion name to integer score (1-4)."},
					"strengths":        map[string]any{"type": "string"},
					"concerns":         map[string]any{"type": "string"},
					"summary":          map[string]any{"type": "string"},
				},
				"required":             []string{"name", "interviewerName", "interviewerEmail", "recommendation", "overallScore"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name             string           `json:"name"`
					Stage            string           `json:"stage"`
					InterviewerName  string           `json:"interviewerName"`
					InterviewerEmail string           `json:"interviewerEmail"`
					Recommendation   string           `json:"recommendation"`
					OverallScore     int32            `json:"overallScore"`
					CriteriaScores   map[string]int32 `json:"criteriaScores"`
					Strengths        string           `json:"strengths"`
					Concerns         string           `json:"concerns"`
					Summary          string           `json:"summary"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := checkAllowed(ctx, call, candidatesRes, name, "update"); err != nil {
					return nil, err
				}
				out, _, _, err := executeSubmitScorecard(ctx, db, call, name, submitScorecardInput{
					Stage:            in.Stage,
					InterviewerName:  in.InterviewerName,
					InterviewerEmail: in.InterviewerEmail,
					Recommendation:   in.Recommendation,
					OverallScore:     in.OverallScore,
					CriteriaScores:   in.CriteriaScores,
					Strengths:        in.Strengths,
					Concerns:         in.Concerns,
					Summary:          in.Summary,
				})
				return out, err
			},
		},
		{
			Name:        "get_pipeline_funnel",
			Description: "Get pipeline stage counts and exact integer conversion rates (basis points) across all jobs or for a specific job opening.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"job": map[string]any{"type": "string", "description": "Optional JobOpening object name."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Job string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, jobOpeningsRes, "", "list"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, candidatesRes, "", "list"); err != nil {
					return nil, err
				}
				board, _, _, err := buildPipeline(ctx, db, call, strings.TrimSpace(in.Job))
				return board, err
			},
		},
		{
			Name:        "search_scorecards",
			Description: "Search submitted interview scorecards by job, candidate name, recommendation, reviewer, or feedback text.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"job":            map[string]any{"type": "string", "description": "Filter by JobOpening object name."},
					"candidate":      map[string]any{"type": "string", "description": "Filter by Candidate object name."},
					"recommendation": map[string]any{"type": "string", "description": "Filter by recommendation: strong_no, no, yes, strong_yes."},
					"interviewer":    map[string]any{"type": "string", "description": "Substring match on reviewer name or email."},
					"query":          map[string]any{"type": "string", "description": "Full-text substring search across strengths, concerns, summary, and candidate."},
					"limit":          map[string]any{"type": "integer", "minimum": 1, "maximum": 500},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in recruiting.SearchFilter
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, candidatesRes, "", "list"); err != nil {
					return nil, err
				}
				cards, err := recruiting.SearchScorecards(ctx, db.Workspace(call.Cluster), in)
				if err != nil {
					return nil, fmt.Errorf("searching scorecards failed: %w", err)
				}
				return map[string]any{"scorecards": cards, "count": len(cards)}, nil
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect optional Railgrid platform integrations (Worksuite, Code, Agents) available in this workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := checkAllowed(ctx, call, jobOpeningsRes, "", "list"); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, candidatesRes, "", "list"); err != nil {
					return nil, err
				}
				return buildIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_interview_packet",
			Description: "Generate and publish a Worksuite Interview Packet / Offer Brief Document for a candidate with consensus verdict, rubric averages, and scorecards. Degrades cleanly with previewMarkdown when Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":        map[string]any{"type": "string", "description": "Candidate object name."},
					"libraryName": map[string]any{"type": "string", "description": "Optional Worksuite library name (defaults to discovered library or virtual 'default')."},
					"title":       map[string]any{"type": "string", "description": "Optional custom document title."},
					"customNotes": map[string]any{"type": "string", "description": "Optional hiring committee or offer brief notes."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name        string `json:"name"`
					LibraryName string `json:"libraryName"`
					Title       string `json:"title"`
					CustomNotes string `json:"customNotes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := checkAllowed(ctx, call, candidatesRes, name, "update"); err != nil {
					return nil, err
				}
				out, _, _, err := executePublishPacket(ctx, db, call, name, publishPacketInput{
					LibraryName: in.LibraryName,
					Title:       in.Title,
					CustomNotes: in.CustomNotes,
				})
				return out, err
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
