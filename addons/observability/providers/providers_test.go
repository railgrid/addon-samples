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

	"github.com/railgrid/addon-samples/addons/observability/providers"
)

func TestMockProvider(t *testing.T) {
	p, err := providers.New("mock", "", providers.Credentials{}, nil)
	if err != nil {
		t.Fatalf("New(mock): %v", err)
	}
	mons, err := p.ListMonitors(t.Context())
	if err != nil {
		t.Fatalf("ListMonitors: %v", err)
	}
	states := map[string]int{}
	for _, m := range mons {
		states[m.State]++
	}
	if states[providers.StateAlert] == 0 || states[providers.StateWarn] == 0 || states[providers.StateOK] == 0 {
		t.Fatalf("expected Alert, Warn, and OK monitors, got %v", states)
	}

	metricsRes, err := p.Query(t.Context(), providers.QueryRequest{Kind: "metrics", Query: "rate(http_requests_total[5m])", RangeMinutes: 30})
	if err != nil {
		t.Fatalf("Query metrics: %v", err)
	}
	if len(metricsRes.Series) == 0 || len(metricsRes.Series[0].Points) == 0 {
		t.Fatalf("expected synthetic metric points, got %+v", metricsRes)
	}

	logsRes, err := p.Query(t.Context(), providers.QueryRequest{Kind: "logs", Query: "payments timeout"})
	if err != nil {
		t.Fatalf("Query logs: %v", err)
	}
	if len(logsRes.Logs) == 0 || logsRes.Logs[0].Service != "payments-db" {
		t.Fatalf("expected synthetic logs for payments-db, got %+v", logsRes)
	}
}

func TestPrometheusProvider(t *testing.T) {
	const bearerToken = "prom-super-secret-token"
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/alerts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success",
				"data": map[string]any{
					"alerts": []map[string]any{
						{
							"labels":      map[string]string{"alertname": "HighErrors", "service": "checkout", "fingerprint": "abc123"},
							"annotations": map[string]string{"summary": "Error rate above 5%", "expr": "rate(errors[5m]) > 0.05"},
							"state":       "firing",
							"activeAt":    "2026-12-28T10:00:00Z",
						},
						{
							"labels":      map[string]string{"alertname": "ElevatedLatency", "job": "api"},
							"annotations": map[string]string{"summary": "Latency elevated"},
							"state":       "pending",
						},
					},
				},
			})
		case "/api/v1/query":
			if r.URL.Query().Get("query") != "up" {
				http.Error(w, "unexpected query", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success",
				"data": map[string]any{
					"resultType": "vector",
					"result": []map[string]any{
						{
							"metric": map[string]string{"__name__": "up", "instance": "pod-1"},
							"value":  []any{1798452000.0, "1"},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := providers.New("prometheus", srv.URL, providers.Credentials{Token: bearerToken}, srv.Client())
	if err != nil {
		t.Fatalf("New(prometheus): %v", err)
	}
	mons, err := p.ListMonitors(t.Context())
	if err != nil {
		t.Fatalf("ListMonitors: %v", err)
	}
	if gotAuth != "Bearer "+bearerToken {
		t.Fatalf("expected Authorization header, got %q", gotAuth)
	}
	if len(mons) != 2 || mons[0].State != providers.StateAlert || mons[0].MonitorID != "abc123" || mons[1].State != providers.StateWarn {
		t.Fatalf("unexpected prometheus monitors: %+v", mons)
	}

	res, err := p.Query(t.Context(), providers.QueryRequest{Kind: "metrics", Query: "up"})
	if err != nil {
		t.Fatalf("Query metrics: %v", err)
	}
	if len(res.Series) != 1 || res.Series[0].Metric != "up" || res.Series[0].Points[0].Value != 1 {
		t.Fatalf("unexpected prometheus query result: %+v", res)
	}

	if _, err := p.Query(t.Context(), providers.QueryRequest{Kind: "logs", Query: "error"}); err == nil {
		t.Fatalf("expected prometheus logs query to fail")
	}
}

func TestDatadogProviderAndRedaction(t *testing.T) {
	const apiKey = "dd-api-key-secret-value"
	const appKey = "dd-app-key-secret-value"
	var gotAPI, gotApp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAPI = r.Header.Get("DD-API-KEY")
		gotApp = r.Header.Get("DD-APPLICATION-KEY")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/monitor":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":            4242,
					"name":          "Payments Error Spike",
					"overall_state": "Alert",
					"query":         "avg(last_5m):avg:payments.errors{*} > 1",
					"message":       "Pager triggered",
					"tags":          []string{"env:prod", "service:payments"},
					"modified":      "2026-12-28T11:00:00Z",
				},
			})
		case "/api/v1/query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": []map[string]any{
					{
						"metric":    "payments.errors",
						"scope":     "env:prod",
						"pointlist": [][]float64{{1798452000000, 3.5}},
					},
				},
			})
		case "/api/v2/logs/events/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"attributes": map[string]any{
							"timestamp": "2026-12-28T11:05:00Z",
							"status":    "error",
							"service":   "payments",
							"message":   "charge failed",
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("invalid keys " + apiKey + " " + appKey))
		}
	}))
	defer srv.Close()

	p, err := providers.New("datadog", srv.URL, providers.Credentials{APIKey: apiKey, AppKey: appKey}, srv.Client())
	if err != nil {
		t.Fatalf("New(datadog): %v", err)
	}
	mons, err := p.ListMonitors(t.Context())
	if err != nil {
		t.Fatalf("ListMonitors: %v", err)
	}
	if gotAPI != apiKey || gotApp != appKey {
		t.Fatalf("expected Datadog auth headers to be sent")
	}
	if len(mons) != 1 || mons[0].MonitorID != "4242" || mons[0].Service != "payments" || mons[0].State != providers.StateAlert {
		t.Fatalf("unexpected datadog monitors: %+v", mons)
	}

	mres, err := p.Query(t.Context(), providers.QueryRequest{Kind: "metrics", Query: "avg:payments.errors{*}", RangeMinutes: 15})
	if err != nil || len(mres.Series) != 1 || mres.Series[0].Points[0].Value != 3.5 {
		t.Fatalf("unexpected datadog metrics query: %+v, err=%v", mres, err)
	}

	lres, err := p.Query(t.Context(), providers.QueryRequest{Kind: "logs", Query: "service:payments status:error", RangeMinutes: 15})
	if err != nil || len(lres.Logs) != 1 || lres.Logs[0].Level != "ERROR" {
		t.Fatalf("unexpected datadog logs query: %+v, err=%v", lres, err)
	}

	// Verify credentials are redacted from error messages.
	redacted := providers.RedactSecrets("upstream echoed "+apiKey+" and "+appKey, providers.Credentials{APIKey: apiKey, AppKey: appKey})
	if strings.Contains(redacted, apiKey) || strings.Contains(redacted, appKey) {
		t.Fatalf("secret leaked in redacted error: %s", redacted)
	}
}
