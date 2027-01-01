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

// PrometheusProvider calls the real Prometheus HTTP API (/api/v1/alerts and
// /api/v1/query).
type PrometheusProvider struct {
	baseURL string
	token   string
	client  *http.Client
	now     func() time.Time
}

// NewPrometheus constructs a PrometheusProvider against baseURL.
func NewPrometheus(baseURL, token string, client *http.Client) (*PrometheusProvider, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return nil, fmt.Errorf("prometheus provider requires baseURL")
	}
	if _, err := url.ParseRequestURI(trimmed); err != nil {
		return nil, fmt.Errorf("invalid prometheus baseURL: %w", err)
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &PrometheusProvider{
		baseURL: trimmed,
		token:   token,
		client:  client,
		now:     time.Now,
	}, nil
}

func (p *PrometheusProvider) Name() string { return obsv1alpha1.ProviderPrometheus }

func (p *PrometheusProvider) doGET(ctx context.Context, path string, params url.Values, out any) error {
	endpoint := p.baseURL + path
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build prometheus request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("prometheus request failed: %s", RedactSecrets(err.Error(), Credentials{Token: p.token}))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read prometheus response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("prometheus HTTP %d: %s", resp.StatusCode, RedactSecrets(strings.TrimSpace(string(body)), Credentials{Token: p.token}))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode prometheus response: %w", err)
	}
	return nil
}

type promAlertsResponse struct {
	Status string `json:"status"`
	Data   struct {
		Alerts []struct {
			Labels      map[string]string `json:"labels"`
			Annotations map[string]string `json:"annotations"`
			State       string            `json:"state"`
			ActiveAt    string            `json:"activeAt"`
			Value       string            `json:"value"`
		} `json:"alerts"`
	} `json:"data"`
	Error string `json:"error"`
}

func (p *PrometheusProvider) ListMonitors(ctx context.Context) ([]Monitor, error) {
	var resp promAlertsResponse
	if err := p.doGET(ctx, "/api/v1/alerts", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Status != "success" {
		return nil, fmt.Errorf("prometheus alerts returned status %q: %s", resp.Status, resp.Error)
	}
	now := p.now().UTC()
	out := make([]Monitor, 0, len(resp.Data.Alerts))
	for i, a := range resp.Data.Alerts {
		name := a.Labels["alertname"]
		if name == "" {
			name = fmt.Sprintf("alert-%d", i+1)
		}
		service := a.Labels["service"]
		if service == "" {
			service = a.Labels["job"]
		}
		if service == "" {
			service = "default"
		}
		updated := now
		if a.ActiveAt != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, a.ActiveAt); err == nil {
				updated = parsed.UTC()
			}
		}
		msg := a.Annotations["summary"]
		if msg == "" {
			msg = a.Annotations["description"]
		}
		if msg == "" && a.Value != "" {
			msg = "current value: " + a.Value
		}
		id := a.Labels["fingerprint"]
		if id == "" {
			id = fmt.Sprintf("%s-%s", strings.ToLower(strings.ReplaceAll(name, " ", "-")), strings.ToLower(service))
		}
		out = append(out, Monitor{
			MonitorID: id,
			Name:      name,
			State:     NormalizeState(a.State),
			Service:   service,
			Query:     a.Annotations["expr"],
			Message:   msg,
			UpdatedAt: updated,
		})
	}
	return out, nil
}

type promQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []any             `json:"value"`
			Values [][]any           `json:"values"`
		} `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

func (p *PrometheusProvider) Query(ctx context.Context, req QueryRequest) (*QueryResult, error) {
	req, err := NormalizeQueryRequest(req)
	if err != nil {
		return nil, err
	}
	if req.Kind != "metrics" {
		return nil, fmt.Errorf("prometheus provider only supports kind=\"metrics\"")
	}
	params := url.Values{}
	params.Set("query", req.Query)
	var resp promQueryResponse
	if err := p.doGET(ctx, "/api/v1/query", params, &resp); err != nil {
		return nil, err
	}
	if resp.Status != "success" {
		return nil, fmt.Errorf("prometheus query returned status %q: %s", resp.Status, resp.Error)
	}
	series := make([]QuerySeries, 0, len(resp.Data.Result))
	for _, r := range resp.Data.Result {
		metricName := r.Metric["__name__"]
		if metricName == "" {
			metricName = "series"
		}
		labels := map[string]string{}
		for k, v := range r.Metric {
			if k != "__name__" {
				labels[k] = v
			}
		}
		var pts []QueryPoint
		if len(r.Value) == 2 {
			if pt, ok := parsePromPoint(r.Value); ok {
				pts = append(pts, pt)
			}
		}
		for _, pair := range r.Values {
			if pt, ok := parsePromPoint(pair); ok {
				pts = append(pts, pt)
			}
		}
		series = append(series, QuerySeries{Metric: metricName, Labels: labels, Points: pts})
	}
	return &QueryResult{
		Provider:     obsv1alpha1.ProviderPrometheus,
		Kind:         req.Kind,
		Query:        req.Query,
		RangeMinutes: req.RangeMinutes,
		Series:       series,
		Summary:      fmt.Sprintf("Prometheus returned %d series for %q.", len(series), req.Query),
	}, nil
}

func parsePromPoint(pair []any) (QueryPoint, bool) {
	if len(pair) != 2 {
		return QueryPoint{}, false
	}
	tsFloat, ok := pair[0].(float64)
	if !ok {
		return QueryPoint{}, false
	}
	var val float64
	switch v := pair[1].(type) {
	case string:
		parsed, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return QueryPoint{}, false
		}
		val = parsed
	case float64:
		val = v
	default:
		return QueryPoint{}, false
	}
	sec := int64(tsFloat)
	nsec := int64((tsFloat - float64(sec)) * 1e9)
	return QueryPoint{Timestamp: time.Unix(sec, nsec).UTC(), Value: val}, true
}
