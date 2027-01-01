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

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/providers"
)

func TestMockProvider(t *testing.T) {
	p, err := providers.New(providers.Options{Provider: oncallv1alpha1.ProviderMock})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(t.Context()); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	all, err := p.ListIncidents(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 3 {
		t.Fatalf("expected at least 3 mock incidents, got %d", len(all))
	}
	filtered, err := p.ListIncidents(t.Context(), []string{"checkout-api"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].Service != "checkout-api" || filtered[0].Severity != oncallv1alpha1.SeveritySev1 {
		t.Fatalf("unexpected filtered mock incidents: %+v", filtered)
	}
}

func TestPagerDutyProvider(t *testing.T) {
	const secret = "pd-super-secret-token"
	var gotAuth, gotAccept string
	var gotServiceIDs []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		switch r.URL.Path {
		case "/abilities":
			if gotAuth != "Token token="+secret {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"abilities": []string{"teams"}})
		case "/incidents":
			gotServiceIDs = r.URL.Query()["service_ids[]"]
			_ = json.NewEncoder(w).Encode(map[string]any{
				"incidents": []map[string]any{
					{
						"id":          "P123ABC",
						"title":       "Database CPU saturation",
						"description": "Primary node at 98%",
						"status":      "triggered",
						"urgency":     "high",
						"priority":    map[string]any{"summary": "P1"},
						"service":     map[string]any{"summary": "payments-db"},
					},
					{
						"id":      "P456DEF",
						"title":   "Disk watermark warning",
						"status":  "acknowledged",
						"urgency": "low",
						"service": map[string]any{"summary": "metrics"},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p, err := providers.New(providers.Options{
		Provider:   oncallv1alpha1.ProviderPagerDuty,
		Token:      secret,
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(t.Context()); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if gotAccept != "application/vnd.pagerduty+json;version=2" {
		t.Fatalf("unexpected Accept header: %q", gotAccept)
	}
	list, err := p.ListIncidents(t.Context(), []string{"PSVC1", "PSVC2"})
	if err != nil {
		t.Fatalf("ListIncidents failed: %v", err)
	}
	if len(gotServiceIDs) != 2 || gotServiceIDs[0] != "PSVC1" || gotServiceIDs[1] != "PSVC2" {
		t.Fatalf("unexpected service_ids query: %v", gotServiceIDs)
	}
	if len(list) != 2 || list[0].ExternalID != "P123ABC" || list[0].Severity != "sev1" || list[1].Severity != "sev3" {
		t.Fatalf("unexpected incidents: %+v", list)
	}

	// Ensure auth failures never leak the API token.
	bad, err := providers.New(providers.Options{
		Provider:   oncallv1alpha1.ProviderPagerDuty,
		Token:      "wrong-token-value",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = bad.Validate(t.Context())
	if err == nil || strings.Contains(err.Error(), "wrong-token-value") {
		t.Fatalf("expected redacted auth error, got %v", err)
	}
	if _, err := providers.New(providers.Options{Provider: oncallv1alpha1.ProviderPagerDuty}); err == nil {
		t.Fatal("expected error for empty PagerDuty token")
	}
}

func TestGrafanaOnCallProvider(t *testing.T) {
	const secret = "grafana-oncall-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != secret {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"id": "AG-1", "title": "High error budget burn", "state": "firing"},
			},
		})
	}))
	defer srv.Close()

	p, err := providers.New(providers.Options{
		Provider:   oncallv1alpha1.ProviderGrafanaOnCall,
		Token:      secret,
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(t.Context()); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	list, err := p.ListIncidents(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListIncidents failed: %v", err)
	}
	if len(list) != 1 || list[0].ExternalID != "AG-1" || list[0].Service != "grafana-oncall" {
		t.Fatalf("unexpected grafana incidents: %+v", list)
	}
	bad, _ := providers.New(providers.Options{
		Provider:   oncallv1alpha1.ProviderGrafanaOnCall,
		Token:      "bad-grafana-token",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err := bad.Validate(t.Context()); err == nil || strings.Contains(err.Error(), "bad-grafana-token") {
		t.Fatalf("expected redacted auth error, got %v", err)
	}
}
