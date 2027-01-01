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
	"strconv"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/analytics/insights"
)

type authCheckFunc func(ctx context.Context, call addon.Call, resource, name, verb string) error

// endpoints registers the add-on's backend endpoints:
//
//	GET .../snapshots?insight=<uid>&limit=30   snapshot history for an insight (or workspace)
//	GET .../summary                            latest KPI snapshot per SavedInsight in workspace
func endpoints(db *database.DB, store insights.Store) []addon.Endpoint {
	return endpointsWithAuth(db, store, mayAccess)
}

func endpointsWithAuth(db *database.DB, store insights.Store, checkAuth authCheckFunc) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "snapshots",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAuth(r.Context(), call, savedInsights.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				insightUID := r.URL.Query().Get("insight")
				limit := insights.DefaultLimit
				if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
					parsed, err := strconv.Atoi(rawLimit)
					if err != nil || parsed <= 0 {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "limit must be a positive integer")
						return
					}
					if parsed > insights.MaxLimit {
						parsed = insights.MaxLimit
					}
					limit = parsed
				}
				found, err := store.List(r.Context(), db.Workspace(call.Cluster), insightUID, limit)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"snapshots": found})
			},
		},
		{
			Name: "summary",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAuth(r.Context(), call, savedInsights.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				found, err := store.Summary(r.Context(), db.Workspace(call.Cluster))
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"insights": found})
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

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s requires POST: %s is not served", call.Resource, r.Method))
	return false
}

func mayAccess(ctx context.Context, call addon.Call, resource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    analyticsSources.Group,
		Version:  analyticsSources.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking authorization for %s %s: %w", verb, resource, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " " + resource + " in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
