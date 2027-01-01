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

package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
)

// DatadogProvider calls the real Datadog v1 (monitors/metrics) and v2 (logs)
// REST APIs. Secret keys are sent via headers only and redacted from errors.
type DatadogProvider struct {
	baseURL string
	apiKey  string
	appKey  string
	client  *http.Client
	now     func() time.Time
}

// NewDatadog constructs a DatadogProvider against baseURL (defaults to
// https://api.datadoghq.com when empty).
func NewDatadog(baseURL, apiKey, appKey string, client *http.Client) (*DatadogProvider, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		trimmed = "https://api.datadoghq.com"
	}
	if _, err := url.ParseRequestURI(trimmed); err != nil {
		return nil, fmt.Errorf("invalid datadog baseURL: %w", err)
	}
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("datadog provider requires apiKey in the referenced secret")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &DatadogProvider{
		baseURL: trimmed,
		apiKey:  apiKey,
		appKey:  appKey,
		client:  client,
		now:     time.Now,
	}, nil
}

func (d *DatadogProvider) Name() string { return obsv1alpha1.ProviderDatadog }

func (d *DatadogProvider) creds() Credentials {
	return Credentials{APIKey: d.apiKey, AppKey: d.appKey}
}

func (d *DatadogProvider) do(ctx context.Context, method, path string, params url.Values, body any, out any) error {
	endpoint := d.baseURL + path
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal datadog request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return fmt.Errorf("build datadog request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("DD-API-KEY", d.apiKey)
	if d.appKey != "" {
		req.Header.Set("DD-APPLICATION-KEY", d.appKey)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("datadog request failed: %s", RedactSecrets(err.Error(), d.creds()))
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read datadog response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("datadog HTTP %d: %s", resp.StatusCode, RedactSecrets(strings.TrimSpace(string(respBody)), d.creds()))
	}
	if out != nil {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("decode datadog response: %w", err)
		}
	}
	return nil
}

type ddMonitor struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	OverallState string   `json:"overall_state"`
	Query        string   `json:"query"`
	Message      string   `json:"message"`
	Tags         []string `json:"tags"`
	Modified     string   `json:"modified"`
}

func (d *DatadogProvider) ListMonitors(ctx context.Context) ([]Monitor, error) {
	var raw []ddMonitor
	if err := d.do(ctx, http.MethodGet, "/api/v1/monitor", nil, nil, &raw); err != nil {
		return nil, err
	}
	now := d.now().UTC()
	out := make([]Monitor, 0, len(raw))
	for _, m := range raw {
		service := "default"
		for _, tag := range m.Tags {
			if strings.HasPrefix(tag, "service:") {
				service = strings.TrimPrefix(tag, "service:")
				break
			}
		}
		updated := now
		if m.Modified != "" {
			if parsed, err := time.Parse(time.RFC3339, m.Modified); err == nil {
				updated = parsed.UTC()
			}
		}
		out = append(out, Monitor{
			MonitorID: strconv.FormatInt(m.ID, 10),
			Name:      m.Name,
			State:     NormalizeState(m.OverallState),
			Service:   service,
			Query:     m.Query,
			Message:   m.Message,
			UpdatedAt: updated,
		})
	}
	return out, nil
}

type ddQueryResponse struct {
	Series []struct {
		Metric    string      `json:"metric"`
		Scope     string      `json:"scope"`
		Pointlist [][]float64 `json:"pointlist"`
	} `json:"series"`
}

type ddLogsResponse struct {
	Data []struct {
		Attributes struct {
			Timestamp string `json:"timestamp"`
			Status    string `json:"status"`
			Service   string `json:"service"`
			Message   string `json:"message"`
		} `json:"attributes"`
	} `json:"data"`
}

func (d *DatadogProvider) Query(ctx context.Context, req QueryRequest) (*QueryResult, error) {
	req, err := NormalizeQueryRequest(req)
	if err != nil {
		return nil, err
	}
	now := d.now().UTC()
	from := now.Add(-time.Duration(req.RangeMinutes) * time.Minute)
	if req.Kind == "metrics" {
		params := url.Values{}
		params.Set("from", strconv.FormatInt(from.Unix(), 10))
		params.Set("to", strconv.FormatInt(now.Unix(), 10))
		params.Set("query", req.Query)
		var resp ddQueryResponse
		if err := d.do(ctx, http.MethodGet, "/api/v1/query", params, nil, &resp); err != nil {
			return nil, err
		}
		series := make([]QuerySeries, 0, len(resp.Series))
		for _, s := range resp.Series {
			pts := make([]QueryPoint, 0, len(s.Pointlist))
			for _, p := range s.Pointlist {
				if len(p) == 2 {
					pts = append(pts, QueryPoint{Timestamp: time.UnixMilli(int64(p[0])).UTC(), Value: p[1]})
				}
			}
			var labels map[string]string
			if s.Scope != "" {
				labels = map[string]string{"scope": s.Scope}
			}
			series = append(series, QuerySeries{Metric: s.Metric, Labels: labels, Points: pts})
		}
		return &QueryResult{
			Provider:     obsv1alpha1.ProviderDatadog,
			Kind:         req.Kind,
			Query:        req.Query,
			RangeMinutes: req.RangeMinutes,
			Series:       series,
			Summary:      fmt.Sprintf("Datadog returned %d metric series over %d minutes.", len(series), req.RangeMinutes),
		}, nil
	}

	payload := map[string]any{
		"filter": map[string]any{
			"query": req.Query,
			"from":  from.Format(time.RFC3339),
			"to":    now.Format(time.RFC3339),
		},
		"page": map[string]any{"limit": 50},
	}
	var resp ddLogsResponse
	if err := d.do(ctx, http.MethodPost, "/api/v2/logs/events/search", nil, payload, &resp); err != nil {
		return nil, err
	}
	logs := make([]LogEntry, 0, len(resp.Data))
	for _, entry := range resp.Data {
		ts := now
		if entry.Attributes.Timestamp != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, entry.Attributes.Timestamp); err == nil {
				ts = parsed.UTC()
			}
		}
		logs = append(logs, LogEntry{
			Timestamp: ts,
			Level:     strings.ToUpper(entry.Attributes.Status),
			Service:   entry.Attributes.Service,
			Message:   entry.Attributes.Message,
		})
	}
	return &QueryResult{
		Provider:     obsv1alpha1.ProviderDatadog,
		Kind:         req.Kind,
		Query:        req.Query,
		RangeMinutes: req.RangeMinutes,
		Logs:         logs,
		Summary:      fmt.Sprintf("Datadog returned %d log entries over %d minutes.", len(logs), req.RangeMinutes),
	}, nil
}
