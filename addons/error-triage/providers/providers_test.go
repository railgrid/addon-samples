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
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/error-triage/providers"
)

func TestMockProvider(t *testing.T) {
	p := providers.NewMockProvider()
	issues, err := p.ListIssues(context.Background(), providers.SourceConfig{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 5 {
		t.Fatalf("expected 5 mock issues, got %d", len(issues))
	}
	for _, iss := range issues {
		if iss.ExternalID == "" || iss.Title == "" || iss.StackSummary == "" || iss.EventCount <= 0 || iss.UserCount <= 0 {
			t.Errorf("incomplete mock issue: %+v", iss)
		}
	}
	if err := p.UpdateStatus(context.Background(), providers.SourceConfig{}, "mock-1001", errorsv1alpha1.PhaseResolved); err != nil {
		t.Fatalf("mock UpdateStatus failed: %v", err)
	}
}

func TestSentryProvider(t *testing.T) {
	const secretToken = "sntrys_super_secret_token_value"
	var gotMethod, gotPath, gotQuery, gotAuth string
	var gotBody map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/0/projects/acme/web/issues/":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":        "987654",
					"title":     "ZeroDivisionError: division by zero",
					"culprit":   "views.py in compute_ratio",
					"level":     "fatal",
					"count":     "412",
					"userCount": 89,
					"firstSeen": "2026-12-20T01:02:03Z",
					"lastSeen":  "2026-12-28T10:11:12Z",
					"project":   map[string]string{"slug": "web"},
					"metadata": map[string]string{
						"type":     "ZeroDivisionError",
						"value":    "division by zero",
						"filename": "app/views.py",
						"function": "compute_ratio",
					},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/0/issues/987654/":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": gotBody["status"]})
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("invalid token " + secretToken))
		}
	}))
	defer srv.Close()

	p := providers.NewSentryProvider(srv.Client())
	cfg := providers.SourceConfig{
		Organization: "acme",
		Project:      "web",
		BaseURL:      srv.URL,
		Token:        secretToken,
	}

	issues, err := p.ListIssues(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ListIssues failed: %v", err)
	}
	if gotAuth != "Bearer "+secretToken {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/0/projects/acme/web/issues/" || !strings.Contains(gotQuery, "is%3Aunresolved") {
		t.Fatalf("unexpected request: %s %s?%s", gotMethod, gotPath, gotQuery)
	}
	if len(issues) != 1 {
		t.Fatalf("expected 1 issue, got %d", len(issues))
	}
	if issues[0].EventCount != 412 || issues[0].UserCount != 89 || issues[0].Level != errorsv1alpha1.LevelFatal || issues[0].Service != "web" {
		t.Fatalf("unexpected issue: %+v", issues[0])
	}
	if !strings.Contains(issues[0].StackSummary, "ZeroDivisionError: division by zero") {
		t.Fatalf("missing stack summary: %q", issues[0].StackSummary)
	}

	if err := p.UpdateStatus(context.Background(), cfg, "987654", errorsv1alpha1.PhaseResolved); err != nil {
		t.Fatalf("UpdateStatus failed: %v", err)
	}
	if gotMethod != http.MethodPut || gotBody["status"] != "resolved" {
		t.Fatalf("unexpected update: %s %+v", gotMethod, gotBody)
	}

	// Ensure errors never leak the token.
	badCfg := cfg
	badCfg.Project = "missing"
	_, err = p.ListIssues(context.Background(), badCfg)
	if err == nil {
		t.Fatal("expected error for unauthorized path")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("token leaked in error message: %v", err)
	}
}

func TestRollbarProvider(t *testing.T) {
	const accessToken = "rb_super_secret_token_value"
	var gotToken, gotMethod, gotPath string
	var gotBody map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Rollbar-Access-Token")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/1/items/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"err": 0,
				"result": map[string]any{
					"items": []map[string]any{
						{
							"id":                         555123,
							"counter":                    42,
							"title":                      "Redis connection refused",
							"level":                      "critical",
							"environment":                "production",
							"framework":                  "go",
							"total_occurrences":          210,
							"unique_occurrences":         34,
							"first_occurrence_timestamp": 1735000000,
							"last_occurrence_timestamp":  1735003600,
						},
					},
				},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/1/item/555123":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"err": 0, "result": map[string]any{}})
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("failed with " + accessToken))
		}
	}))
	defer srv.Close()

	p := providers.NewRollbarProvider(srv.Client())
	cfg := providers.SourceConfig{
		Project: "payments-svc",
		BaseURL: srv.URL,
		Token:   accessToken,
	}

	issues, err := p.ListIssues(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ListIssues failed: %v", err)
	}
	if gotToken != accessToken {
		t.Fatalf("unexpected rollbar token header: %q", gotToken)
	}
	if len(issues) != 1 {
		t.Fatalf("expected 1 issue, got %d", len(issues))
	}
	if issues[0].ExternalID != "555123" || issues[0].Level != errorsv1alpha1.LevelFatal || issues[0].EventCount != 210 || issues[0].UserCount != 34 || issues[0].Service != "payments-svc" {
		t.Fatalf("unexpected rollbar issue: %+v", issues[0])
	}

	if err := p.UpdateStatus(context.Background(), cfg, "555123", errorsv1alpha1.PhaseIgnored); err != nil {
		t.Fatalf("UpdateStatus failed: %v", err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/api/1/item/555123" || gotBody["status"] != "muted" {
		t.Fatalf("unexpected update: %s %s %+v", gotMethod, gotPath, gotBody)
	}

	if err := p.UpdateStatus(context.Background(), cfg, "bad-id", errorsv1alpha1.PhaseResolved); err == nil {
		t.Fatal("expected error for unknown item")
	} else if strings.Contains(err.Error(), accessToken) {
		t.Fatalf("token leaked in error message: %v", err)
	}
}

func TestIssueObjectName(t *testing.T) {
	dnsLabel := regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	n1 := providers.IssueObjectName("Prod_Sentry/Main", "ISSUE_999/very-long-external-identifier-exceeding-normal-limits")
	n2 := providers.IssueObjectName("Prod_Sentry/Main", "ISSUE_999/very-long-external-identifier-exceeding-other-limits")
	if len(n1) > 63 || !dnsLabel.MatchString(n1) {
		t.Fatalf("invalid DNS label: %q (len=%d)", n1, len(n1))
	}
	if n1 == n2 {
		t.Fatalf("expected unique hashed names, both were %q", n1)
	}
}
