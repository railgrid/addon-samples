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
	"errors"
	"fmt"
	"net/http"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/klog/v2"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/feedback-board/feedback"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "leaderboard",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				filter := feedback.LeaderboardFilter{
					Board:  q.Get("board"),
					Status: q.Get("status"),
					Sort:   q.Get("sort"),
					Query:  q.Get("q"),
				}
				if filter.Status != "" {
					if err := feedback.ValidateStatus(filter.Status); err != nil {
						addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
						return
					}
				}
				reqs, err := listFeatureRequests(r.Context(), call)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				stats, err := feedback.StatsByRequest(r.Context(), db.Workspace(call.Cluster))
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				items, summary := feedback.BuildLeaderboard(reqs, stats, filter)
				addon.Result(w, map[string]any{
					"items":   items,
					"summary": summary,
				})
			},
		},
		{
			Name: "roadmap",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireResourceAccess(r.Context(), call, changelogGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				reqs, err := listFeatureRequests(r.Context(), call)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				entries, err := listChangelogEntries(r.Context(), call)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				stats, err := feedback.StatsByRequest(r.Context(), db.Workspace(call.Cluster))
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, feedback.BuildRoadmap(reqs, stats, entries))
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, probeIntegrations(r.Context(), call))
			},
		},
		{
			Name: "comments",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				reqName := strings.TrimSpace(r.URL.Query().Get("request"))
				reqUID := strings.TrimSpace(r.URL.Query().Get("requestUID"))
				verb := "list"
				if reqName != "" {
					verb = "get"
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, reqName, verb); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if reqName != "" && reqUID != "" {
					fr, err := getFeatureRequest(r.Context(), call, reqName)
					if err != nil {
						handleKubeError(w, err)
						return
					}
					if string(fr.UID) != reqUID {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "requestUID does not match the specified FeatureRequest")
						return
					}
				}
				comments, err := feedback.ListComments(r.Context(), db.Workspace(call.Cluster), reqUID, reqName)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"comments": comments})
			},
		},
		{
			Name: "votes",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				reqName := strings.TrimSpace(r.URL.Query().Get("request"))
				reqUID := strings.TrimSpace(r.URL.Query().Get("requestUID"))
				verb := "list"
				if reqName != "" {
					verb = "get"
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, reqName, verb); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if reqName != "" && reqUID != "" {
					fr, err := getFeatureRequest(r.Context(), call, reqName)
					if err != nil {
						handleKubeError(w, err)
						return
					}
					if string(fr.UID) != reqUID {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "requestUID does not match the specified FeatureRequest")
						return
					}
				}
				votes, err := feedback.ListVotes(r.Context(), db.Workspace(call.Cluster), reqUID, reqName)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"votes": votes})
			},
		},
	}
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

var checkResourceAccess = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func requireResourceAccess(ctx context.Context, call addon.Call, resource, name, verb string) error {
	allowed, err := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    feedbackv1alpha1.GroupName,
		Version:  feedbackv1alpha1.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s %s failed: %w", verb, resource, err)
	}
	if !allowed {
		if name != "" {
			return errors.New("you may not " + verb + " " + resource + "/" + name + " in this workspace")
		}
		return errors.New("you may not " + verb + " " + resource + " in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "database operation failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
