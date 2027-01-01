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
	"github.com/railgrid/addon-samples/addons/webhook-router/deliveries"
	"github.com/railgrid/addon-samples/addons/webhook-router/migrations"
)

func TestTheAddonInstalls(t *testing.T) {
	if _, err := definition(database.New(database.Options{Migrations: migrations.Files()})).Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
}

type fakeDeliveryReader struct {
	gotCluster string
	gotFilter  deliveries.Filter
	items      []deliveries.Delivery
	stats      deliveries.Stats
	err        error
}

func (f *fakeDeliveryReader) List(_ context.Context, cluster string, filter deliveries.Filter) ([]deliveries.Delivery, error) {
	f.gotCluster = cluster
	f.gotFilter = filter
	return f.items, f.err
}

func (f *fakeDeliveryReader) Stats(_ context.Context, cluster string) (deliveries.Stats, error) {
	f.gotCluster = cluster
	return f.stats, f.err
}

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

func TestDeliveriesAndStatsHandlers(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	reader := &fakeDeliveryReader{
		items: []deliveries.Delivery{
			{
				ID:           "dlv_abc",
				EndpointUID:  "uid-1",
				EndpointName: "stripe-prod",
				Source:       "stripe",
				EventType:    "invoice.paid",
				Verified:     true,
				Status:       deliveries.StatusDelivered,
				HeadersJSON:  `{}`,
				PayloadJSON:  `{"amount":4900}`,
				ReceivedAt:   now,
			},
		},
		stats: deliveries.Stats{
			Total:            10,
			Verified:         8,
			Rejected:         2,
			Replayed:         1,
			VerificationRate: 80,
			BySource:         map[string]int64{"stripe": 10},
			ByEventType:      map[string]int64{"invoice.paid": 8, "charge.failed": 2},
		},
	}
	allowAll := func(context.Context, addon.Call, string, string, string) error { return nil }
	eps := endpointsWithReader(reader, allowAll)
	delivEP := findEndpoint(t, eps, "deliveries")
	statsEP := findEndpoint(t, eps, "stats")

	t.Run("GET /deliveries passes query filters", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/deliveries?endpoint=stripe-prod&eventType=invoice.paid&verified=true&limit=25", nil)
		rec := httptest.NewRecorder()
		delivEP.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1", Resource: "deliveries"}})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if reader.gotCluster != "ws-1" || reader.gotFilter.Endpoint != "stripe-prod" || reader.gotFilter.EventType != "invoice.paid" || reader.gotFilter.Limit != 25 {
			t.Fatalf("unexpected filter: cluster=%s filter=%+v", reader.gotCluster, reader.gotFilter)
		}
		if reader.gotFilter.Verified == nil || !*reader.gotFilter.Verified {
			t.Fatalf("expected verified=true filter, got %+v", reader.gotFilter.Verified)
		}
		var env struct {
			Result struct {
				Deliveries []deliveries.Delivery `json:"deliveries"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if len(env.Result.Deliveries) != 1 || env.Result.Deliveries[0].ID != "dlv_abc" {
			t.Fatalf("unexpected body: %s", rec.Body.String())
		}
	})

	t.Run("GET /deliveries rejects bad query params and non-GET", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/deliveries?verified=maybe", nil)
		rec := httptest.NewRecorder()
		delivEP.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1", Resource: "deliveries"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}

		postReq := httptest.NewRequest(http.MethodPost, "/deliveries", nil)
		postRec := httptest.NewRecorder()
		delivEP.Handle(postRec, postReq, addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1", Resource: "deliveries"}})
		if postRec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405, got %d", postRec.Code)
		}
	})

	t.Run("GET /stats returns workspace totals", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/stats", nil)
		rec := httptest.NewRecorder()
		statsEP.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1", Resource: "stats"}})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var env struct {
			Result deliveries.Stats `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if env.Result.Total != 10 || env.Result.Verified != 8 || env.Result.VerificationRate != 80 {
			t.Fatalf("unexpected stats: %+v", env.Result)
		}
	})

	t.Run("endpoints enforce authorization", func(t *testing.T) {
		deny := func(context.Context, addon.Call, string, string, string) error {
			return errors.New("forbidden")
		}
		denied := endpointsWithReader(reader, deny)
		rec := httptest.NewRecorder()
		findEndpoint(t, denied, "stats").Handle(rec, httptest.NewRequest(http.MethodGet, "/stats", nil), addon.Call{
			Request: virtualworkspace.Request{Cluster: "ws-1", Resource: "stats"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})
}
