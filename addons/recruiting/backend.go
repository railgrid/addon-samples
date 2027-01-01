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
	"fmt"
	"net/http"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/recruiting/recruiting"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, jobOpeningsRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				ov, status, code, err := buildOverview(r.Context(), db, call)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, ov)
			},
		},
		{
			Name: "candidate-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if call.Name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "candidate name is required: GET .../candidate-detail/<name>")
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				detail, status, code, err := buildCandidateDetail(r.Context(), db, call, call.Name)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, detail)
			},
		},
		{
			Name: "pipeline",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				jobFilter := strings.TrimSpace(r.URL.Query().Get("job"))
				if err := checkAllowed(r.Context(), call, jobOpeningsRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				board, status, code, err := buildPipeline(r.Context(), db, call, jobFilter)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, board)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, jobOpeningsRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, buildIntegrations(r.Context(), call))
			},
		},
		{
			Name: "export",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, jobOpeningsRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				jobFilter := strings.TrimSpace(r.URL.Query().Get("job"))
				stageFilter := strings.TrimSpace(r.URL.Query().Get("stage"))
				csvBytes, status, code, err := buildCSVExport(r.Context(), db, call, jobFilter, stageFilter)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition", `attachment; filename="recruiting-candidates.csv"`)
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(csvBytes)
			},
		},
	}
}

func classifyKubeListErr(err error) (int, string, error) {
	if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
		return http.StatusBadRequest, "BadInput", err
	}
	if apierrors.IsForbidden(err) {
		return http.StatusForbidden, "Forbidden", err
	}
	if apierrors.IsNotFound(err) {
		return http.StatusNotFound, "NotFound", err
	}
	return http.StatusBadGateway, "UpstreamError", err
}

func buildOverview(ctx context.Context, db *database.DB, call addon.Call) (recruiting.Overview, int, string, error) {
	jobs, err := listJobOpenings(ctx, call)
	if err != nil {
		st, code, e := classifyKubeListErr(err)
		return recruiting.Overview{}, st, code, e
	}
	candidates, err := listCandidates(ctx, call)
	if err != nil {
		st, code, e := classifyKubeListErr(err)
		return recruiting.Overview{}, st, code, e
	}
	ws := db.Workspace(call.Cluster)
	stats, err := recruiting.StatsByCandidate(ctx, ws)
	if err != nil {
		return recruiting.Overview{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	jobCounts, err := recruiting.CountsByJob(ctx, ws)
	if err != nil {
		return recruiting.Overview{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	return recruiting.ComputeOverview(jobs, candidates, stats, jobCounts, time.Now().UTC()), http.StatusOK, "", nil
}

func buildPipeline(ctx context.Context, db *database.DB, call addon.Call, jobFilter string) (recruiting.PipelineBoard, int, string, error) {
	jobs, err := listJobOpenings(ctx, call)
	if err != nil {
		st, code, e := classifyKubeListErr(err)
		return recruiting.PipelineBoard{}, st, code, e
	}
	candidates, err := listCandidates(ctx, call)
	if err != nil {
		st, code, e := classifyKubeListErr(err)
		return recruiting.PipelineBoard{}, st, code, e
	}
	ws := db.Workspace(call.Cluster)
	stats, err := recruiting.StatsByCandidate(ctx, ws)
	if err != nil {
		return recruiting.PipelineBoard{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	jobCounts, err := recruiting.CountsByJob(ctx, ws)
	if err != nil {
		return recruiting.PipelineBoard{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	return recruiting.ComputePipeline(jobs, candidates, stats, jobCounts, jobFilter, time.Now().UTC()), http.StatusOK, "", nil
}

func buildCandidateDetail(ctx context.Context, db *database.DB, call addon.Call, name string) (map[string]any, int, string, error) {
	cand, err := getCandidate(ctx, call, name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("candidate %q not found", name)
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	var job *recruitingv1alpha1.JobOpening
	if cand.Spec.JobRef != "" {
		if err := checkAllowed(ctx, call, jobOpeningsRes, cand.Spec.JobRef, "get"); err != nil {
			return nil, http.StatusForbidden, "Forbidden", err
		}
		if j, err := getJobOpening(ctx, call, cand.Spec.JobRef); err == nil {
			job = j
		}
	}
	ws := db.Workspace(call.Cluster)
	scorecards, err := recruiting.ListByCandidate(ctx, ws, string(cand.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	stats, err := recruiting.StatsForCandidate(ctx, ws, string(cand.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	var criteria []string
	if job != nil {
		criteria = job.Spec.RubricCriteria
	}
	normCriteria := recruiting.NormalizeCriteria(criteria)
	now := time.Now().UTC()
	candView := recruiting.BuildCandidateView(cand, job, stats, now)
	var jobView *recruiting.JobView
	if job != nil {
		cands, _ := listCandidates(ctx, call)
		scCount, _ := recruiting.CountByJob(ctx, ws, job.Name)
		jv := recruiting.BuildJobView(job, cands, scCount, now)
		jobView = &jv
	}
	return map[string]any{
		"candidate":               candView,
		"job":                     jobView,
		"rubricCriteria":          normCriteria,
		"scorecards":              scorecards,
		"criteriaAverages":        recruiting.ComputeCriterionAverages(scorecards, normCriteria),
		"recommendationBreakdown": recruiting.ComputeRecommendationBreakdown(scorecards),
		"consensus":               recruiting.ComputeConsensus(scorecards),
	}, http.StatusOK, "", nil
}

func buildCSVExport(ctx context.Context, db *database.DB, call addon.Call, jobFilter, stageFilter string) ([]byte, int, string, error) {
	jobs, err := listJobOpenings(ctx, call)
	if err != nil {
		st, code, e := classifyKubeListErr(err)
		return nil, st, code, e
	}
	candidates, err := listCandidates(ctx, call)
	if err != nil {
		st, code, e := classifyKubeListErr(err)
		return nil, st, code, e
	}
	ws := db.Workspace(call.Cluster)
	stats, err := recruiting.StatsByCandidate(ctx, ws)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	jobMap := make(map[string]*recruitingv1alpha1.JobOpening, len(jobs))
	for _, j := range jobs {
		jobMap[j.Name] = j
	}
	now := time.Now().UTC()
	views := make([]recruiting.CandidateView, 0, len(candidates))
	for _, c := range candidates {
		if jobFilter != "" && c.Spec.JobRef != jobFilter {
			continue
		}
		if stageFilter != "" && c.Spec.Stage != stageFilter {
			continue
		}
		views = append(views, recruiting.BuildCandidateView(c, jobMap[c.Spec.JobRef], stats[string(c.UID)], now))
	}
	csvBytes, err := recruiting.BuildCandidatesCSV(views)
	if err != nil {
		return nil, http.StatusInternalServerError, "ExportError", err
	}
	return csvBytes, http.StatusOK, "", nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

// checkAllowed asks kcp SubjectAccessReview whether the caller holds verb on gvr/name.
var checkAllowed = func(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		if name != "" {
			return fmt.Errorf("you may not %s %s/%s in this workspace", verb, gvr.Resource, name)
		}
		return fmt.Errorf("you may not %s %s in this workspace", verb, gvr.Resource)
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
