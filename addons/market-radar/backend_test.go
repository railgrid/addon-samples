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
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
	"github.com/railgrid/addon-samples/addons/market-radar/radar"
)

func findEndpoint(t *testing.T, eps []addon.Endpoint, name string) addon.Endpoint {
	t.Helper()
	for _, ep := range eps {
		if ep.Name == name {
			return ep
		}
	}
	t.Fatalf("endpoint %q not found", name)
	return addon.Endpoint{}
}

func TestItemsEndpoint(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	var gotCluster string
	var gotFilter radar.Filter
	eps := endpointsWithService(queryService{
		search: func(ctx context.Context, cluster string, f radar.Filter) ([]radar.Item, error) {
			gotCluster = cluster
			gotFilter = f
			return []radar.Item{{
				ID:          "abc123",
				SourceUID:   "uid-1",
				SourceName:  "rival-watch",
				Category:    "competitor",
				Title:       "RBAC Audit Exports",
				URL:         "https://example.com/rbac",
				Summary:     "Launched audit exports.",
				PublishedAt: now,
			}}, nil
		},
		allow: func(ctx context.Context, call addon.Call, name string) error {
			return nil
		},
	})
	ep := findEndpoint(t, eps, "items")

	call := addon.Call{Request: virtualworkspace.Request{Cluster: "team-ws", Resource: "items"}}
	req := httptest.NewRequest(http.MethodGet, "/items?category=competitor&source=rival-watch&q=RBAC&sinceDays=14", nil)
	rec := httptest.NewRecorder()
	ep.Handle(rec, req, call)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotCluster != "team-ws" {
		t.Fatalf("got cluster %q, want team-ws", gotCluster)
	}
	if gotFilter.Category != "competitor" || gotFilter.Source != "rival-watch" || gotFilter.Query != "RBAC" || gotFilter.SinceDays != 14 {
		t.Fatalf("unexpected filter: %+v", gotFilter)
	}

	var envelope struct {
		Result struct {
			SinceDays int          `json:"sinceDays"`
			Items     []radar.Item `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Result.SinceDays != 14 || len(envelope.Result.Items) != 1 || envelope.Result.Items[0].Title != "RBAC Audit Exports" {
		t.Fatalf("unexpected response: %+v", envelope.Result)
	}

	// Reject non-GET.
	recMethod := httptest.NewRecorder()
	ep.Handle(recMethod, httptest.NewRequest(http.MethodPost, "/items", nil), call)
	if recMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", recMethod.Code)
	}

	// Reject invalid category.
	recBadCat := httptest.NewRecorder()
	ep.Handle(recBadCat, httptest.NewRequest(http.MethodGet, "/items?category=unknown", nil), call)
	if recBadCat.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid category, got %d", recBadCat.Code)
	}

	// Reject invalid sinceDays.
	recBadDays := httptest.NewRecorder()
	ep.Handle(recBadDays, httptest.NewRequest(http.MethodGet, "/items?sinceDays=999", nil), call)
	if recBadDays.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid sinceDays, got %d", recBadDays.Code)
	}
}

func TestDigestEndpointAndAuthz(t *testing.T) {
	allowErr := error(nil)
	eps := endpointsWithService(queryService{
		digest: func(ctx context.Context, cluster string, sinceDays, newestLimit int) (radar.Digest, error) {
			return radar.Digest{
				SinceDays:  sinceDays,
				TotalItems: 4,
				ByCategory: []radar.CategoryCount{{Category: "release", Count: 3}, {Category: "competitor", Count: 1}},
				BySource:   []radar.SourceCount{{SourceName: "sdk-releases", Category: "release", Count: 3}},
				Newest:     []radar.Item{},
			}, nil
		},
		allow: func(ctx context.Context, call addon.Call, name string) error {
			return allowErr
		},
	})
	ep := findEndpoint(t, eps, "digest")
	call := addon.Call{Request: virtualworkspace.Request{Cluster: "team-ws", Resource: "digest"}}

	rec := httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/digest", nil), call)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Result radar.Digest `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Result.SinceDays != 7 || envelope.Result.TotalItems != 4 || len(envelope.Result.ByCategory) != 2 {
		t.Fatalf("unexpected digest: %+v", envelope.Result)
	}

	// Enforce Forbidden when allow check fails.
	allowErr = errors.New("denied")
	recDenied := httptest.NewRecorder()
	ep.Handle(recDenied, httptest.NewRequest(http.MethodGet, "/digest?sinceDays=7", nil), call)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", recDenied.Code)
	}
}
