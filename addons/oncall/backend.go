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
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/incidents"
	"github.com/railgrid/addon-samples/addons/oncall/timeline"
)

type accessChecker func(ctx context.Context, attrs authorizationv1.ResourceAttributes) (bool, error)

// endpoints are the add-on's workspace-scoped read-only backend endpoints:
//
//	GET .../timeline?incident=<uid>&limit=50
//	GET .../summary
func endpoints(db *database.DB) []addon.Endpoint {
	store := timeline.DBStore{DB: db}
	return []addon.Endpoint{
		{
			Name: "timeline",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				serveTimeline(w, r, call.Cluster, call.Resource, store, call.Allowed)
			},
		},
		{
			Name: "summary",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				serveSummary(w, r, call.Resource, call.Workspace, call.Allowed)
			},
		},
	}
}

func serveTimeline(w http.ResponseWriter, r *http.Request, cluster, resource string, store timeline.Store, allow accessChecker) {
	if !onlyGET(w, r, resource) {
		return
	}
	if err := checkIncidentAccess(r.Context(), allow, "list", ""); err != nil {
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
		return
	}
	incidentUID := r.URL.Query().Get("incident")
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "limit must be a positive integer")
			return
		}
		if parsed > 200 {
			parsed = 200
		}
		limit = parsed
	}
	events, err := store.List(r.Context(), cluster, incidentUID, limit)
	if err != nil {
		databaseFailed(w, r, err)
		return
	}
	addon.Result(w, map[string]any{"incident": incidentUID, "events": events})
}

func serveSummary(w http.ResponseWriter, r *http.Request, resource string, workspace dynamic.Interface, allow accessChecker) {
	if !onlyGET(w, r, resource) {
		return
	}
	if err := checkIncidentAccess(r.Context(), allow, "list", ""); err != nil {
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
		return
	}
	items, err := listIncidents(r.Context(), workspace)
	if err != nil {
		addon.Fail(w, http.StatusInternalServerError, "ListFailed", "failed to list workspace incidents")
		return
	}
	addon.Result(w, incidents.ComputeSummary(items))
}

func listIncidents(ctx context.Context, workspace dynamic.Interface) ([]oncallv1alpha1.Incident, error) {
	raw, err := workspace.Resource(incidentsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]oncallv1alpha1.Incident, 0, len(raw.Items))
	for i := range raw.Items {
		var inc oncallv1alpha1.Incident
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw.Items[i].Object, &inc); err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, resource string) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", resource, r.Method))
	return false
}

func checkIncidentAccess(ctx context.Context, allow accessChecker, verb, name string) error {
	allowed, err := allow(ctx, authorizationv1.ResourceAttributes{
		Group:    incidentsGVR.Group,
		Version:  incidentsGVR.Version,
		Resource: incidentsGVR.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s incidents: %w", verb, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " incidents in this workspace")
	}
	return nil
}

func checkVerbAccess(ctx context.Context, allow accessChecker, resource, verb, name string) error {
	allowed, err := allow(ctx, authorizationv1alpha1Resource(resource, verb, name))
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, resource)
	}
	return nil
}

func authorizationv1alpha1Resource(resource, verb, name string) authorizationv1.ResourceAttributes {
	return authorizationv1.ResourceAttributes{
		Group:    incidentsGVR.Group,
		Version:  incidentsGVR.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
