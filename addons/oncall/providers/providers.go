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

// Package providers implements on-call provider clients (mock, PagerDuty v2 REST,
// and Grafana OnCall token validation/stub). API tokens are never logged or
// included in returned error messages.
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
)

const (
	// DefaultPagerDutyBaseURL is the production PagerDuty REST API v2 endpoint.
	DefaultPagerDutyBaseURL = "https://api.pagerduty.com"
	// DefaultGrafanaOnCallBaseURL is the default Grafana OnCall API endpoint.
	DefaultGrafanaOnCallBaseURL = "https://oncall-prod-us-central-0.grafana.net/oncall"
)

// ExternalIncident represents an incident returned by an upstream provider.
type ExternalIncident struct {
	ExternalID string `json:"externalID"`
	Title      string `json:"title"`
	Service    string `json:"service"`
	Severity   string `json:"severity"`
	Summary    string `json:"summary"`
	Status     string `json:"status"`
}

// Provider validates credentials and lists active incidents from an upstream on-call service.
type Provider interface {
	Validate(ctx context.Context) error
	ListIncidents(ctx context.Context, serviceIDs []string) ([]ExternalIncident, error)
}

// Options configures provider client construction.
type Options struct {
	Provider   string
	Token      string
	BaseURL    string
	HTTPClient *http.Client
}

// New constructs a Provider client for opts.Provider.
func New(opts Options) (Provider, error) {
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	name := strings.TrimSpace(opts.Provider)
	if name == "" {
		name = oncallv1alpha1.ProviderMock
	}
	switch name {
	case oncallv1alpha1.ProviderMock:
		return MockProvider{}, nil
	case oncallv1alpha1.ProviderPagerDuty:
		return NewPagerDuty(opts.Token, opts.BaseURL, httpClient)
	case oncallv1alpha1.ProviderGrafanaOnCall:
		return NewGrafanaOnCall(opts.Token, opts.BaseURL, httpClient)
	default:
		return nil, fmt.Errorf("unsupported provider %q", name)
	}
}

// MockProvider returns deterministic incident fixtures across severities so
// users can try the add-on end to end with zero external credentials.
type MockProvider struct{}

// Validate always succeeds for the mock provider.
func (MockProvider) Validate(context.Context) error { return nil }

// ListIncidents returns deterministic sample incidents, optionally filtered by serviceIDs.
func (MockProvider) ListIncidents(_ context.Context, serviceIDs []string) ([]ExternalIncident, error) {
	fixtures := []ExternalIncident{
		{
			ExternalID: "MOCK-1041",
			Title:      "Elevated 5xx error rate on checkout-api",
			Service:    "checkout-api",
			Severity:   oncallv1alpha1.SeveritySev1,
			Summary:    "HTTP 502/503 responses exceeded 5% over the last 5 minutes after canary rollout.",
			Status:     "triggered",
		},
		{
			ExternalID: "MOCK-1042",
			Title:      "Postgres replication lag exceeding 30s",
			Service:    "orders-db",
			Severity:   oncallv1alpha1.SeveritySev2,
			Summary:    "Read replica orders-db-r2 fell behind primary following batch backfill.",
			Status:     "acknowledged",
		},
		{
			ExternalID: "MOCK-1043",
			Title:      "Ingress TLS certificate expires in 7 days",
			Service:    "edge-ingress",
			Severity:   oncallv1alpha1.SeveritySev3,
			Summary:    "Automatic cert-manager renewal is retrying DNS-01 challenge for api.example.com.",
			Status:     "triggered",
		},
		{
			ExternalID: "MOCK-1044",
			Title:      "Non-prod build cache hit ratio dropped below 60%",
			Service:    "ci-runners",
			Severity:   oncallv1alpha1.SeveritySev4,
			Summary:    "Cache eviction rate increased on shared runner pool; build times up ~18%.",
			Status:     "triggered",
		},
	}
	if len(serviceIDs) == 0 {
		return fixtures, nil
	}
	out := make([]ExternalIncident, 0, len(fixtures))
	for _, f := range fixtures {
		if slices.Contains(serviceIDs, f.Service) {
			out = append(out, f)
		}
	}
	return out, nil
}

// PagerDutyProvider calls the PagerDuty v2 REST API.
type PagerDutyProvider struct {
	token   string
	baseURL string
	client  *http.Client
}

// NewPagerDuty constructs a PagerDuty v2 REST client with an injectable baseURL.
func NewPagerDuty(token, baseURL string, client *http.Client) (*PagerDutyProvider, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return nil, errors.New("pagerduty API token is required")
	}
	if baseURL == "" {
		baseURL = DefaultPagerDutyBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &PagerDutyProvider{
		token:   trimmed,
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
	}, nil
}

func (p *PagerDutyProvider) doGET(ctx context.Context, pathAndQuery string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+pathAndQuery, nil)
	if err != nil {
		return errors.New("pagerduty request could not be constructed")
	}
	req.Header.Set("Authorization", "Token token="+p.token)
	req.Header.Set("Accept", "application/vnd.pagerduty+json;version=2")
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("pagerduty request failed: %s", redact(err.Error(), p.token))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("pagerduty authentication failed (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("pagerduty returned HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("pagerduty response decode failed: %s", redact(err.Error(), p.token))
	}
	return nil
}

// Validate checks the PagerDuty API token using /abilities.
func (p *PagerDutyProvider) Validate(ctx context.Context) error {
	return p.doGET(ctx, "/abilities", nil)
}

type pagerDutyIncidentsResponse struct {
	Incidents []struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Status      string `json:"status"`
		Urgency     string `json:"urgency"`
		Priority    *struct {
			Summary string `json:"summary"`
		} `json:"priority"`
		Service struct {
			Summary string `json:"summary"`
		} `json:"service"`
	} `json:"incidents"`
}

// ListIncidents fetches active triggered/acknowledged incidents from PagerDuty v2.
func (p *PagerDutyProvider) ListIncidents(ctx context.Context, serviceIDs []string) ([]ExternalIncident, error) {
	q := url.Values{}
	q.Add("statuses[]", "triggered")
	q.Add("statuses[]", "acknowledged")
	q.Set("limit", "50")
	for _, id := range serviceIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			q.Add("service_ids[]", trimmed)
		}
	}
	var payload pagerDutyIncidentsResponse
	if err := p.doGET(ctx, "/incidents?"+q.Encode(), &payload); err != nil {
		return nil, err
	}
	out := make([]ExternalIncident, 0, len(payload.Incidents))
	for _, inc := range payload.Incidents {
		priority := ""
		if inc.Priority != nil {
			priority = inc.Priority.Summary
		}
		out = append(out, ExternalIncident{
			ExternalID: inc.ID,
			Title:      inc.Title,
			Service:    inc.Service.Summary,
			Severity:   mapPagerDutySeverity(inc.Urgency, priority),
			Summary:    inc.Description,
			Status:     inc.Status,
		})
	}
	return out, nil
}

func mapPagerDutySeverity(urgency, priority string) string {
	p := strings.ToLower(strings.TrimSpace(priority))
	switch {
	case strings.Contains(p, "p1") || strings.Contains(p, "sev1"):
		return oncallv1alpha1.SeveritySev1
	case strings.Contains(p, "p2") || strings.Contains(p, "sev2"):
		return oncallv1alpha1.SeveritySev2
	case strings.Contains(p, "p3") || strings.Contains(p, "sev3"):
		return oncallv1alpha1.SeveritySev3
	case strings.Contains(p, "p4") || strings.Contains(p, "p5") || strings.Contains(p, "sev4"):
		return oncallv1alpha1.SeveritySev4
	}
	if strings.EqualFold(urgency, "high") {
		return oncallv1alpha1.SeveritySev1
	}
	return oncallv1alpha1.SeveritySev3
}

// GrafanaOnCallProvider is a lightweight HTTP client/stub for Grafana OnCall API token validation.
type GrafanaOnCallProvider struct {
	token   string
	baseURL string
	client  *http.Client
}

// NewGrafanaOnCall constructs a Grafana OnCall client with an injectable baseURL.
func NewGrafanaOnCall(token, baseURL string, client *http.Client) (*GrafanaOnCallProvider, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return nil, errors.New("grafana-oncall API token is required")
	}
	if baseURL == "" {
		baseURL = DefaultGrafanaOnCallBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &GrafanaOnCallProvider{
		token:   trimmed,
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
	}, nil
}

func (g *GrafanaOnCallProvider) doGET(ctx context.Context, pathAndQuery string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.baseURL+pathAndQuery, nil)
	if err != nil {
		return errors.New("grafana-oncall request could not be constructed")
	}
	req.Header.Set("Authorization", g.token)
	req.Header.Set("Accept", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("grafana-oncall request failed: %s", redact(err.Error(), g.token))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("grafana-oncall authentication failed (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("grafana-oncall returned HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("grafana-oncall response decode failed: %s", redact(err.Error(), g.token))
	}
	return nil
}

// Validate checks the Grafana OnCall token against /api/v1/alert_groups/?perpage=1.
func (g *GrafanaOnCallProvider) Validate(ctx context.Context) error {
	return g.doGET(ctx, "/api/v1/alert_groups/?perpage=1", nil)
}

type grafanaAlertGroupsResponse struct {
	Results []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		State string `json:"state"`
	} `json:"results"`
}

// ListIncidents fetches active alert groups from Grafana OnCall.
func (g *GrafanaOnCallProvider) ListIncidents(ctx context.Context, _ []string) ([]ExternalIncident, error) {
	var payload grafanaAlertGroupsResponse
	if err := g.doGET(ctx, "/api/v1/alert_groups/?state=firing&perpage=50", &payload); err != nil {
		return nil, err
	}
	out := make([]ExternalIncident, 0, len(payload.Results))
	for _, r := range payload.Results {
		out = append(out, ExternalIncident{
			ExternalID: r.ID,
			Title:      r.Title,
			Service:    "grafana-oncall",
			Severity:   oncallv1alpha1.SeveritySev2,
			Status:     r.State,
		})
	}
	return out, nil
}

func redact(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "[REDACTED]")
}
