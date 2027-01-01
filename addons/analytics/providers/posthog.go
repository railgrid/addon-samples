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
	"math"
	"net/http"
	"strings"
	"time"
)

const defaultPostHogBaseURL = "https://app.posthog.com"

type posthogProvider struct {
	projectID string
	baseURL   string
	apiKey    string
	client    *http.Client
}

func newPostHogProvider(projectID, baseURL, apiKey string, client *http.Client) Provider {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultPostHogBaseURL
	}
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		pid = "@current"
	}
	return &posthogProvider{
		projectID: pid,
		baseURL:   base,
		apiKey:    apiKey,
		client:    client,
	}
}

func (p *posthogProvider) Name() string { return ProviderPostHog }

func (p *posthogProvider) Sync(ctx context.Context) (SyncStatus, error) {
	url := fmt.Sprintf("%s/api/projects/%s/event_definitions/?limit=100", p.baseURL, p.projectID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return SyncStatus{}, fmt.Errorf("building posthog sync request: %s", redactToken(err.Error(), p.apiKey))
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return SyncStatus{}, fmt.Errorf("calling posthog event definitions: %s", redactToken(err.Error(), p.apiKey))
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return SyncStatus{}, fmt.Errorf("reading posthog response: %s", redactToken(err.Error(), p.apiKey))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SyncStatus{}, fmt.Errorf("posthog sync returned HTTP %d: %s", resp.StatusCode, redactToken(strings.TrimSpace(string(body)), p.apiKey))
	}
	var payload struct {
		Count   int               `json:"count"`
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return SyncStatus{}, fmt.Errorf("decoding posthog sync response: %w", err)
	}
	tracked := payload.Count
	if tracked == 0 {
		tracked = len(payload.Results)
	}
	return SyncStatus{
		TrackedEvents: tracked,
		Message:       fmt.Sprintf("Synced %d event definitions from PostHog project %s.", tracked, p.projectID),
	}, nil
}

func (p *posthogProvider) RunQuery(ctx context.Context, raw QueryInput) (*QueryResult, error) {
	in, err := ValidateQuery(raw)
	if err != nil {
		return nil, err
	}
	queryBody := buildPostHogQueryPayload(in)
	encoded, err := json.Marshal(map[string]any{"query": queryBody})
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("%s/api/projects/%s/query/", p.baseURL, p.projectID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("building posthog query request: %s", redactToken(err.Error(), p.apiKey))
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling posthog query API: %s", redactToken(err.Error(), p.apiKey))
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("reading posthog query response: %s", redactToken(err.Error(), p.apiKey))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("posthog query returned HTTP %d: %s", resp.StatusCode, redactToken(strings.TrimSpace(string(body)), p.apiKey))
	}

	res := &QueryResult{
		Provider:       ProviderPostHog,
		InsightType:    in.InsightType,
		Events:         in.Events,
		RangeDays:      in.RangeDays,
		BreakdownBy:    in.BreakdownBy,
		FeatureFlagKey: in.FeatureFlagKey,
		GeneratedAt:    time.Now().UTC(),
	}
	switch in.InsightType {
	case InsightTrend:
		if err := parsePostHogTrend(body, res); err != nil {
			return nil, err
		}
	case InsightFunnel:
		if err := parsePostHogFunnel(body, res); err != nil {
			return nil, err
		}
	case InsightRetention:
		if err := parsePostHogRetention(body, res); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func buildPostHogQueryPayload(in QueryInput) map[string]any {
	series := make([]map[string]any, 0, len(in.Events))
	for _, ev := range in.Events {
		series = append(series, map[string]any{
			"kind":  "EventsNode",
			"event": ev,
			"name":  ev,
		})
	}
	dateRange := map[string]any{"date_from": fmt.Sprintf("-%dd", in.RangeDays)}
	switch in.InsightType {
	case InsightFunnel:
		return map[string]any{
			"kind":      "FunnelsQuery",
			"series":    series,
			"dateRange": dateRange,
		}
	case InsightRetention:
		returning := series[0]
		if len(series) > 1 {
			returning = series[1]
		}
		return map[string]any{
			"kind":      "RetentionQuery",
			"dateRange": dateRange,
			"retentionFilter": map[string]any{
				"targetEntity":    series[0],
				"returningEntity": returning,
				"period":          "Week",
				"totalIntervals":  6,
			},
		}
	default:
		q := map[string]any{
			"kind":      "TrendsQuery",
			"series":    series,
			"dateRange": dateRange,
		}
		if in.BreakdownBy != "" {
			q["breakdownFilter"] = map[string]any{
				"breakdown":      in.BreakdownBy,
				"breakdown_type": "event",
			}
		}
		return q
	}
}

func parsePostHogTrend(body []byte, res *QueryResult) error {
	var payload struct {
		Results []struct {
			Label           string    `json:"label"`
			BreakdownValue  string    `json:"breakdown_value"`
			Data            []float64 `json:"data"`
			Days            []string  `json:"days"`
			Labels          []string  `json:"labels"`
			AggregatedValue float64   `json:"aggregated_value"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("decoding posthog trend response: %w", err)
	}
	var firstHalf, secondHalf, total float64
	for _, s := range payload.Results {
		dates := s.Days
		if len(dates) == 0 {
			dates = s.Labels
		}
		for i, v := range s.Data {
			date := fmt.Sprintf("day-%d", i+1)
			if i < len(dates) {
				date = dates[i]
			}
			bd := s.BreakdownValue
			if bd == "" && len(payload.Results) > 1 {
				bd = s.Label
			}
			res.Series = append(res.Series, SeriesPoint{Date: date, Value: v, Breakdown: bd})
			total += v
			if i < len(s.Data)/2 {
				firstHalf += v
			} else {
				secondHalf += v
			}
		}
		if len(s.Data) == 0 && s.AggregatedValue > 0 {
			total += s.AggregatedValue
		}
	}
	delta := 0.0
	if firstHalf > 0 {
		delta = ((secondHalf - firstHalf) / firstHalf) * 100.0
	}
	res.HeadlineValue = formatNumber(total)
	res.HeadlineLabel = fmt.Sprintf("Total %s (%dd)", res.Events[0], res.RangeDays)
	res.DeltaPercent = formatDelta(delta)
	return nil
}

func parsePostHogFunnel(body []byte, res *QueryResult) error {
	var payload struct {
		Results []struct {
			Name       string `json:"name"`
			CustomName string `json:"custom_name"`
			Count      int    `json:"count"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("decoding posthog funnel response: %w", err)
	}
	if len(payload.Results) == 0 {
		res.HeadlineValue = "0.0%"
		res.HeadlineLabel = "Overall conversion"
		res.DeltaPercent = "0.0%"
		return nil
	}
	base := payload.Results[0].Count
	prev := base
	for i, step := range payload.Results {
		name := step.CustomName
		if name == "" {
			name = step.Name
		}
		conv := 0.0
		if base > 0 {
			conv = math.Round((float64(step.Count)/float64(base)*100)*10) / 10
		}
		drop := 0.0
		if i > 0 && prev > 0 {
			drop = math.Round((float64(prev-step.Count)/float64(prev)*100)*10) / 10
		}
		res.Funnel = append(res.Funnel, FunnelStep{
			Event:         name,
			Count:         step.Count,
			ConversionPct: conv,
			DropoffPct:    drop,
		})
		prev = step.Count
	}
	res.HeadlineValue = fmt.Sprintf("%.1f%%", res.Funnel[len(res.Funnel)-1].ConversionPct)
	res.HeadlineLabel = "Overall conversion"
	res.DeltaPercent = "0.0%"
	return nil
}

func parsePostHogRetention(body []byte, res *QueryResult) error {
	var payload struct {
		Results []struct {
			Label  string `json:"label"`
			Date   string `json:"date"`
			Values []struct {
				Count int `json:"count"`
			} `json:"values"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("decoding posthog retention response: %w", err)
	}
	var w1Sum, w1Count float64
	for _, r := range payload.Results {
		cohort := r.Date
		if cohort == "" {
			cohort = r.Label
		}
		size := 0
		if len(r.Values) > 0 {
			size = r.Values[0].Count
		}
		periods := make([]float64, 0, len(r.Values))
		for i, v := range r.Values {
			pct := 0.0
			if size > 0 {
				pct = math.Round((float64(v.Count)/float64(size)*100)*10) / 10
			}
			periods = append(periods, pct)
			if i == 1 {
				w1Sum += pct
				w1Count++
			}
		}
		res.Retention = append(res.Retention, RetentionRow{
			Cohort:  cohort,
			Size:    size,
			Periods: periods,
		})
	}
	avg := 0.0
	if w1Count > 0 {
		avg = w1Sum / w1Count
	}
	res.HeadlineValue = fmt.Sprintf("%.1f%%", avg)
	res.HeadlineLabel = "Avg week-1 retention"
	res.DeltaPercent = "0.0%"
	return nil
}
