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

// Package providers implements the pluggable telemetry backend registry:
// mock, Prometheus HTTP API, and Datadog v1/v2 REST API.
package providers

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
)

// Canonical monitor states.
const (
	StateOK    = "OK"
	StateWarn  = "Warn"
	StateAlert = "Alert"
)

// Monitor represents a single monitor or alert rule returned by a provider.
type Monitor struct {
	MonitorID string    `json:"monitorID"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	Service   string    `json:"service"`
	Query     string    `json:"query"`
	Message   string    `json:"message"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// QueryRequest describes an ad-hoc metrics or logs query.
type QueryRequest struct {
	Kind         string `json:"kind"`
	Query        string `json:"query"`
	RangeMinutes int    `json:"rangeMinutes,omitempty"`
}

// QueryPoint is a single timestamp/value pair for a metric series.
type QueryPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// QuerySeries represents one labeled time series returned by a metrics query.
type QuerySeries struct {
	Metric string            `json:"metric"`
	Labels map[string]string `json:"labels,omitempty"`
	Points []QueryPoint      `json:"points"`
}

// LogEntry represents one log line returned by a logs query.
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Service   string    `json:"service"`
	Message   string    `json:"message"`
}

// QueryResult is the unified response for metrics and logs queries.
type QueryResult struct {
	Provider     string        `json:"provider"`
	Kind         string        `json:"kind"`
	Query        string        `json:"query"`
	RangeMinutes int           `json:"rangeMinutes"`
	Series       []QuerySeries `json:"series,omitempty"`
	Logs         []LogEntry    `json:"logs,omitempty"`
	Summary      string        `json:"summary"`
}

// Credentials holds secret material read from a labeled Kubernetes Secret.
// It is never serialized or logged.
type Credentials struct {
	APIKey string
	AppKey string
	Token  string
}

// Provider fetches monitors and executes ad-hoc metrics/logs queries.
type Provider interface {
	Name() string
	ListMonitors(ctx context.Context) ([]Monitor, error)
	Query(ctx context.Context, req QueryRequest) (*QueryResult, error)
}

// New constructs a Provider for the given provider type.
func New(providerType, baseURL string, creds Credentials, client *http.Client) (Provider, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	kind := strings.ToLower(strings.TrimSpace(providerType))
	if kind == "" {
		kind = obsv1alpha1.ProviderMock
	}
	switch kind {
	case obsv1alpha1.ProviderMock:
		return NewMock(), nil
	case obsv1alpha1.ProviderPrometheus:
		return NewPrometheus(baseURL, creds.Token, client)
	case obsv1alpha1.ProviderDatadog:
		return NewDatadog(baseURL, creds.APIKey, creds.AppKey, client)
	default:
		return nil, fmt.Errorf("unsupported provider %q (expected mock, prometheus, or datadog)", providerType)
	}
}

// NormalizeQueryRequest validates and applies defaults to a QueryRequest.
func NormalizeQueryRequest(req QueryRequest) (QueryRequest, error) {
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	if req.Kind != "metrics" && req.Kind != "logs" {
		return QueryRequest{}, fmt.Errorf("kind must be \"metrics\" or \"logs\"")
	}
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		return QueryRequest{}, fmt.Errorf("query must not be empty")
	}
	if req.RangeMinutes <= 0 {
		req.RangeMinutes = 60
	}
	if req.RangeMinutes > 1440 {
		req.RangeMinutes = 1440
	}
	return req, nil
}

// RedactSecrets strips any credential values from an error string before it is
// logged or stored in object status.
func RedactSecrets(msg string, creds Credentials) string {
	out := msg
	for _, secret := range []string{creds.APIKey, creds.AppKey, creds.Token} {
		if len(secret) >= 4 {
			out = strings.ReplaceAll(out, secret, "[REDACTED]")
		}
	}
	return out
}

// NormalizeState maps provider-specific state labels onto OK, Warn, or Alert.
func NormalizeState(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "alert", "firing", "critical", "error", "no data":
		return StateAlert
	case "warn", "warning", "pending":
		return StateWarn
	default:
		return StateOK
	}
}
