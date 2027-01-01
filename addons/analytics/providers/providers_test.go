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

package providers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/railgrid/addon-samples/addons/analytics/providers"
)

func TestMockProviderDeterministicAndShapes(t *testing.T) {
	p, err := providers.New(providers.ClientConfig{Provider: "mock", ProjectID: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	sync, err := p.Sync(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if sync.TrackedEvents < 24 {
		t.Fatalf("expected >= 24 tracked events, got %d", sync.TrackedEvents)
	}

	trendA, err := p.RunQuery(t.Context(), providers.QueryInput{
		InsightType:    "trend",
		Events:         []string{"page_view"},
		RangeDays:      14,
		BreakdownBy:    "platform",
		FeatureFlagKey: "new-onboarding",
	})
	if err != nil {
		t.Fatal(err)
	}
	trendB, err := p.RunQuery(t.Context(), providers.QueryInput{
		InsightType:    "trend",
		Events:         []string{"page_view"},
		RangeDays:      14,
		BreakdownBy:    "platform",
		FeatureFlagKey: "new-onboarding",
	})
	if err != nil {
		t.Fatal(err)
	}
	if trendA.HeadlineValue != trendB.HeadlineValue || trendA.DeltaPercent != trendB.DeltaPercent {
		t.Fatalf("mock trend not deterministic: %+v vs %+v", trendA, trendB)
	}
	if len(trendA.Series) != 14*3 {
		t.Fatalf("expected 42 breakdown points, got %d", len(trendA.Series))
	}
	if len(trendA.FlagVariants) != 2 {
		t.Fatalf("expected 2 feature flag variants, got %+v", trendA.FlagVariants)
	}

	funnel, err := p.RunQuery(t.Context(), providers.QueryInput{
		InsightType: "funnel",
		Events:      []string{"signed_up", "connected_source", "created_insight"},
		RangeDays:   30,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(funnel.Funnel) != 3 || funnel.Funnel[0].ConversionPct != 100.0 || funnel.Funnel[2].Count > funnel.Funnel[0].Count {
		t.Fatalf("unexpected funnel result: %+v", funnel.Funnel)
	}

	ret, err := p.RunQuery(t.Context(), providers.QueryInput{
		InsightType: "retention",
		Events:      []string{"signed_up", "dashboard_viewed"},
		RangeDays:   42,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ret.Retention) != 6 || ret.Retention[0].Periods[0] != 100.0 {
		t.Fatalf("unexpected retention result: %+v", ret.Retention)
	}
}

func TestPostHogClient(t *testing.T) {
	const secret = "phx_super_secret_token"
	var sawAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/event_definitions/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 37, "results": []any{}})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/query/"):
			var body struct {
				Query map[string]any `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.Query["kind"] {
			case "TrendsQuery":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{"label": "page_view", "data": []float64{100, 120, 150, 180}, "days": []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04"}},
					},
				})
			case "FunnelsQuery":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{"name": "signup", "count": 500},
						{"name": "activate", "count": 250},
					},
				})
			case "RetentionQuery":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{"date": "2026-12-01", "values": []map[string]int{{"count": 200}, {"count": 100}}},
					},
				})
			default:
				http.Error(w, "unknown kind", http.StatusBadRequest)
			}
		default:
			http.Error(w, "bad token "+secret, http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	p, err := providers.New(providers.ClientConfig{
		Provider:   "posthog",
		ProjectID:  "42",
		BaseURL:    srv.URL,
		APIKey:     secret,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	sync, err := p.Sync(t.Context())
	if err != nil || sync.TrackedEvents != 37 {
		t.Fatalf("sync failed: %+v %v", sync, err)
	}
	if sawAuth != "Bearer "+secret {
		t.Fatalf("unexpected auth header: %q", sawAuth)
	}

	trend, err := p.RunQuery(t.Context(), providers.QueryInput{InsightType: "trend", Events: []string{"page_view"}, RangeDays: 4})
	if err != nil || trend.HeadlineValue != "550" || len(trend.Series) != 4 {
		t.Fatalf("trend failed: %+v %v", trend, err)
	}
	funnel, err := p.RunQuery(t.Context(), providers.QueryInput{InsightType: "funnel", Events: []string{"signup", "activate"}})
	if err != nil || funnel.HeadlineValue != "50.0%" || len(funnel.Funnel) != 2 {
		t.Fatalf("funnel failed: %+v %v", funnel, err)
	}
	ret, err := p.RunQuery(t.Context(), providers.QueryInput{InsightType: "retention", Events: []string{"signup", "return"}})
	if err != nil || ret.HeadlineValue != "50.0%" || len(ret.Retention) != 1 {
		t.Fatalf("retention failed: %+v %v", ret, err)
	}

	// Ensure errors never leak the token.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "invalid key "+secret, http.StatusUnauthorized)
	}))
	defer badSrv.Close()
	badP, _ := providers.New(providers.ClientConfig{Provider: "posthog", ProjectID: "42", BaseURL: badSrv.URL, APIKey: secret, HTTPClient: badSrv.Client()})
	_, err = badP.Sync(t.Context())
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("expected redacted error, got %v", err)
	}
}

func TestMixpanelClient(t *testing.T) {
	const secret = "mp_super_secret"
	var sawUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawUser, _, _ = r.BasicAuth()
		switch r.URL.Path {
		case "/api/2.0/events/names":
			_ = json.NewEncoder(w).Encode([]string{"signup", "login", "checkout"})
		case "/api/2.0/segmentation":
			ev := r.URL.Query().Get("event")
			vals := map[string]float64{"2026-12-01": 100, "2026-12-02": 150}
			if ev == "activate" {
				vals = map[string]float64{"2026-12-01": 40, "2026-12-02": 60}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"series": []string{"2026-12-01", "2026-12-02"},
					"values": map[string]any{ev: vals},
				},
			})
		case "/api/2.0/retention":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"2026-12-01": map[string]any{"first": 100, "counts": []int{100, 42}},
			})
		default:
			http.Error(w, "unauthorized "+secret, http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	p, err := providers.New(providers.ClientConfig{
		Provider:   "mixpanel",
		ProjectID:  "99",
		BaseURL:    srv.URL,
		APIKey:     secret,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	sync, err := p.Sync(t.Context())
	if err != nil || sync.TrackedEvents != 3 {
		t.Fatalf("sync failed: %+v %v", sync, err)
	}
	if sawUser != secret {
		t.Fatalf("expected basic auth user to be token")
	}

	trend, err := p.RunQuery(t.Context(), providers.QueryInput{InsightType: "trend", Events: []string{"signup"}, RangeDays: 2})
	if err != nil || trend.HeadlineValue != "250" {
		t.Fatalf("trend failed: %+v %v", trend, err)
	}
	funnel, err := p.RunQuery(t.Context(), providers.QueryInput{InsightType: "funnel", Events: []string{"signup", "activate"}, RangeDays: 2})
	if err != nil || funnel.HeadlineValue != "40.0%" || len(funnel.Funnel) != 2 {
		t.Fatalf("funnel failed: %+v %v", funnel, err)
	}
	ret, err := p.RunQuery(t.Context(), providers.QueryInput{InsightType: "retention", Events: []string{"signup", "login"}, RangeDays: 14})
	if err != nil || ret.HeadlineValue != "42.0%" {
		t.Fatalf("retention failed: %+v %v", ret, err)
	}

	// Ensure errors never leak the token.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad token "+secret, http.StatusUnauthorized)
	}))
	defer badSrv.Close()
	badP, _ := providers.New(providers.ClientConfig{Provider: "mixpanel", ProjectID: "99", BaseURL: badSrv.URL, APIKey: secret, HTTPClient: badSrv.Client()})
	_, err = badP.Sync(t.Context())
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
