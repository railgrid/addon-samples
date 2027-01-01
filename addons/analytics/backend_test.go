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
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"

	"github.com/railgrid/addon-samples/addons/analytics/insights"
	"github.com/railgrid/addon-samples/addons/analytics/migrations"
)

type fakeStore struct {
	listFn    func(ctx context.Context, ws database.Workspace, insightUID string, limit int) ([]insights.Snapshot, error)
	summaryFn func(ctx context.Context, ws database.Workspace) ([]insights.Snapshot, error)
}

func (f fakeStore) List(ctx context.Context, ws database.Workspace, insightUID string, limit int) ([]insights.Snapshot, error) {
	return f.listFn(ctx, ws, insightUID, limit)
}

func (f fakeStore) Summary(ctx context.Context, ws database.Workspace) ([]insights.Snapshot, error) {
	return f.summaryFn(ctx, ws)
}

func TestSnapshotsAndSummaryEndpoints(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var gotUID string
	var gotLimit int
	store := fakeStore{
		listFn: func(_ context.Context, _ database.Workspace, uid string, limit int) ([]insights.Snapshot, error) {
			gotUID = uid
			gotLimit = limit
			return []insights.Snapshot{
				{ID: "snap-1", InsightUID: uid, InsightName: "dau-trend", InsightType: "trend", HeadlineValue: "1,420", DeltaPercent: "+8.2%", CapturedAt: now},
			}, nil
		},
		summaryFn: func(_ context.Context, _ database.Workspace) ([]insights.Snapshot, error) {
			return []insights.Snapshot{
				{ID: "snap-1", InsightUID: "uid-1", InsightName: "dau-trend", InsightType: "trend", HeadlineValue: "1,420", DeltaPercent: "+8.2%", CapturedAt: now},
				{ID: "snap-2", InsightUID: "uid-2", InsightName: "onboarding-funnel", InsightType: "funnel", HeadlineValue: "36.5%", DeltaPercent: "+1.9%", CapturedAt: now},
			}, nil
		},
	}
	db := database.New(database.Options{Migrations: migrations.Files()})
	call := addon.Call{
		Request: virtualworkspace.Request{Cluster: "team1", Resource: "snapshots"},
	}

	allowAuth := func(context.Context, addon.Call, string, string, string) error { return nil }
	denyAuth := func(context.Context, addon.Call, string, string, string) error {
		return errors.New("you may not list savedinsights in this workspace")
	}

	find := func(eps []addon.Endpoint, name string) addon.Endpoint {
		for _, ep := range eps {
			if ep.Name == name {
				return ep
			}
		}
		t.Fatalf("endpoint %q not found", name)
		return addon.Endpoint{}
	}

	allowedEPs := endpointsWithAuth(db, store, allowAuth)
	deniedEPs := endpointsWithAuth(db, store, denyAuth)
	snapEP := find(allowedEPs, "snapshots")
	summaryEP := find(allowedEPs, "summary")

	// GET /snapshots?insight=uid-1&limit=15
	req := httptest.NewRequest(http.MethodGet, "/snapshots?insight=uid-1&limit=15", nil)
	rec := httptest.NewRecorder()
	snapEP.Handle(rec, req, call)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotUID != "uid-1" || gotLimit != 15 {
		t.Fatalf("unexpected store args: uid=%q limit=%d", gotUID, gotLimit)
	}
	var snapResp struct {
		Result struct {
			Snapshots []insights.Snapshot `json:"snapshots"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapResp); err != nil {
		t.Fatal(err)
	}
	if len(snapResp.Result.Snapshots) != 1 || snapResp.Result.Snapshots[0].HeadlineValue != "1,420" {
		t.Fatalf("unexpected snapshots response: %+v", snapResp)
	}

	// Bad limit -> 400
	badReq := httptest.NewRequest(http.MethodGet, "/snapshots?limit=abc", nil)
	badRec := httptest.NewRecorder()
	snapEP.Handle(badRec, badReq, call)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad limit, got %d", badRec.Code)
	}

	// Forbidden -> 403
	forbReq := httptest.NewRequest(http.MethodGet, "/summary", nil)
	forbRec := httptest.NewRecorder()
	find(deniedEPs, "summary").Handle(forbRec, forbReq, call)
	if forbRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when forbidden, got %d: %s", forbRec.Code, forbRec.Body.String())
	}

	// GET /summary -> 200
	sumReq := httptest.NewRequest(http.MethodGet, "/summary", nil)
	sumRec := httptest.NewRecorder()
	summaryEP.Handle(sumRec, sumReq, call)
	if sumRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", sumRec.Code, sumRec.Body.String())
	}
	var sumResp struct {
		Result struct {
			Insights []insights.Snapshot `json:"insights"`
		} `json:"result"`
	}
	if err := json.Unmarshal(sumRec.Body.Bytes(), &sumResp); err != nil {
		t.Fatal(err)
	}
	if len(sumResp.Result.Insights) != 2 {
		t.Fatalf("expected 2 summary items, got %+v", sumResp)
	}

	// Non-GET -> 405
	postReq := httptest.NewRequest(http.MethodPost, "/summary", nil)
	postRec := httptest.NewRecorder()
	summaryEP.Handle(postRec, postReq, call)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", postRec.Code)
	}

	// Verify production endpoints() enforces fail-closed authorization when no reviewer is attached.
	prodRec := httptest.NewRecorder()
	find(endpoints(db, store), "summary").Handle(prodRec, httptest.NewRequest(http.MethodGet, "/summary", nil), call)
	if prodRec.Code != http.StatusForbidden {
		t.Fatalf("expected production endpoints() to fail closed with 403, got %d", prodRec.Code)
	}
}
