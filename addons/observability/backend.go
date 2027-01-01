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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/monitors"
)

type accessCheck func(context.Context, addon.Call, authorizationv1.ResourceAttributes) (bool, error)

func defaultAccessCheck(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func endpoints(db *database.DB) []addon.Endpoint {
	return endpointsWithDeps(db, monitors.NewPostgresStore(), defaultAccessCheck)
}

func endpointsWithDeps(db *database.DB, store monitors.Store, check accessCheck) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "monitors",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, check, telemetrySources.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				limit, _ := strconv.Atoi(q.Get("limit"))
				filter := monitors.Filter{
					State:   q.Get("state"),
					Service: q.Get("service"),
					Query:   q.Get("q"),
					Limit:   limit,
				}
				var ws database.Workspace
				if db != nil {
					ws = db.Workspace(call.Cluster)
				}
				items, err := store.List(r.Context(), ws, filter)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"monitors": items})
			},
		},
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, check, telemetrySources.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				activeSilences := countActiveSilences(r.Context(), call, check)
				var ws database.Workspace
				if db != nil {
					ws = db.Workspace(call.Cluster)
				}
				ov, err := store.GetOverview(r.Context(), ws, activeSilences)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, ov)
			},
		},
	}
}

func countActiveSilences(ctx context.Context, call addon.Call, check accessCheck) int {
	if call.Workspace == nil {
		return 0
	}
	allowed, err := check(ctx, call, authorizationv1.ResourceAttributes{
		Group:    obsv1alpha1.GroupName,
		Version:  obsv1alpha1.Version,
		Resource: silenceRequests.Resource,
		Verb:     "list",
	})
	if err != nil || !allowed {
		return 0
	}
	list, err := call.Workspace.Resource(silenceRequests).List(ctx, metav1.ListOptions{})
	if err != nil {
		return 0
	}
	count := 0
	for _, item := range list.Items {
		phase, _, _ := unstructured.NestedString(item.Object, "status", "phase")
		if phase == obsv1alpha1.SilencePhaseActive {
			count++
		}
	}
	return count
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func mayAccess(ctx context.Context, call addon.Call, check accessCheck, resource, name, verb string) error {
	allowed, err := check(ctx, call, authorizationv1.ResourceAttributes{
		Group:    obsv1alpha1.GroupName,
		Version:  obsv1alpha1.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking %s permission on %s failed: %w", verb, resource, err)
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
