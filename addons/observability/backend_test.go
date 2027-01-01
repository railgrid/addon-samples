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
	"net/http"
	"net/http/httptest"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/observability/monitors"
)

type fakeMonitorStore struct {
	lastFilter monitors.Filter
	items      []monitors.Monitor
	overview   *monitors.Overview
}

func (f *fakeMonitorStore) List(_ context.Context, _ database.Workspace, filter monitors.Filter) ([]monitors.Monitor, error) {
	f.lastFilter = filter
	return f.items, nil
}

func (f *fakeMonitorStore) GetOverview(_ context.Context, _ database.Workspace, activeSilences int) (*monitors.Overview, error) {
	ov := *f.overview
	ov.ActiveSilences = activeSilences
	return &ov, nil
}

func TestEndpointsMonitorsAndOverview(t *testing.T) {
	store := &fakeMonitorStore{
		items: []monitors.Monitor{{ID: "1", Name: "API 5xx", State: "Alert", Service: "api-gateway"}},
		overview: &monitors.Overview{
			Counts: monitors.StateCounts{Total: 4, Alert: 1, Warn: 1, OK: 2},
			Firing: []monitors.Monitor{{ID: "1", Name: "API 5xx", State: "Alert", Service: "api-gateway"}},
		},
	}
	allowAll := func(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
		return true, nil
	}
	eps := endpointsWithDeps(nil, store, allowAll)
	byName := map[string]addon.Endpoint{}
	for _, ep := range eps {
		byName[ep.Name] = ep
	}

	// GET /monitors with filters
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/monitors?state=Alert&service=api-gateway&q=5xx", nil)
	byName["monitors"].Handle(rec, req, addon.Call{})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /monitors status=%d body=%s", rec.Code, rec.Body.String())
	}
	if store.lastFilter.State != "Alert" || store.lastFilter.Service != "api-gateway" || store.lastFilter.Query != "5xx" {
		t.Fatalf("unexpected filter passed to store: %+v", store.lastFilter)
	}

	// GET /overview
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/overview", nil)
	byName["overview"].Handle(rec, req, addon.Call{})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result monitors.Overview `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if env.Result.Counts.Alert != 1 || env.Result.Counts.Total != 4 {
		t.Fatalf("unexpected overview payload: %+v", env.Result)
	}

	// POST rejected on read-only endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/monitors", nil)
	byName["monitors"].Handle(rec, req, addon.Call{})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /monitors, got %d", rec.Code)
	}

	// Forbidden when call.Allowed returns false
	denyAll := func(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
		return false, nil
	}
	deniedEps := endpointsWithDeps(nil, store, denyAll)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/overview", nil)
	deniedEps[1].Handle(rec, req, addon.Call{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when forbidden, got %d", rec.Code)
	}
}
