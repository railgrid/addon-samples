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
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const defaultMixpanelBaseURL = "https://mixpanel.com"

type mixpanelProvider struct {
	projectID string
	baseURL   string
	apiKey    string
	client    *http.Client
}

func newMixpanelProvider(projectID, baseURL, apiKey string, client *http.Client) Provider {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultMixpanelBaseURL
	}
	return &mixpanelProvider{
		projectID: strings.TrimSpace(projectID),
		baseURL:   base,
		apiKey:    apiKey,
		client:    client,
	}
}

func (m *mixpanelProvider) Name() string { return ProviderMixpanel }

func (m *mixpanelProvider) doGET(ctx context.Context, path string, query url.Values) ([]byte, error) {
	if m.projectID != "" {
		query.Set("project_id", m.projectID)
	}
	endpoint := fmt.Sprintf("%s%s?%s", m.baseURL, path, query.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("building mixpanel request: %s", redactToken(err.Error(), m.apiKey))
	}
	if user, pass, ok := strings.Cut(m.apiKey, ":"); ok {
		req.SetBasicAuth(user, pass)
	} else {
		req.SetBasicAuth(m.apiKey, "")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling mixpanel API: %s", redactToken(err.Error(), m.apiKey))
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("reading mixpanel response: %s", redactToken(err.Error(), m.apiKey))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mixpanel API returned HTTP %d: %s", resp.StatusCode, redactToken(strings.TrimSpace(string(body)), m.apiKey))
	}
	return body, nil
}

func (m *mixpanelProvider) Sync(ctx context.Context) (SyncStatus, error) {
	q := url.Values{"limit": {"100"}}
	body, err := m.doGET(ctx, "/api/2.0/events/names", q)
	if err != nil {
		return SyncStatus{}, err
	}
	var names []string
	if err := json.Unmarshal(body, &names); err != nil {
		return SyncStatus{}, fmt.Errorf("decoding mixpanel events list: %w", err)
	}
	return SyncStatus{
		TrackedEvents: len(names),
		Message:       fmt.Sprintf("Synced %d event names from Mixpanel.", len(names)),
	}, nil
}

func (m *mixpanelProvider) RunQuery(ctx context.Context, raw QueryInput) (*QueryResult, error) {
	in, err := ValidateQuery(raw)
	if err != nil {
		return nil, err
	}
	to := time.Now().UTC().Truncate(24 * time.Hour)
	from := to.AddDate(0, 0, -(in.RangeDays - 1))
	fromStr, toStr := from.Format("2006-01-02"), to.Format("2006-01-02")

	res := &QueryResult{
		Provider:       ProviderMixpanel,
		InsightType:    in.InsightType,
		Events:         in.Events,
		RangeDays:      in.RangeDays,
		BreakdownBy:    in.BreakdownBy,
		FeatureFlagKey: in.FeatureFlagKey,
		GeneratedAt:    time.Now().UTC(),
	}

	switch in.InsightType {
	case InsightTrend:
		if err := m.runTrend(ctx, in, fromStr, toStr, res); err != nil {
			return nil, err
		}
	case InsightFunnel:
		if err := m.runFunnel(ctx, in, fromStr, toStr, res); err != nil {
			return nil, err
		}
	case InsightRetention:
		if err := m.runRetention(ctx, in, fromStr, toStr, res); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (m *mixpanelProvider) runTrend(ctx context.Context, in QueryInput, fromStr, toStr string, res *QueryResult) error {
	q := url.Values{
		"event":     {in.Events[0]},
		"from_date": {fromStr},
		"to_date":   {toStr},
		"unit":      {"day"},
	}
	if in.BreakdownBy != "" {
		q.Set("on", fmt.Sprintf(`properties["%s"]`, in.BreakdownBy))
	}
	body, err := m.doGET(ctx, "/api/2.0/segmentation", q)
	if err != nil {
		return err
	}
	var payload struct {
		Data struct {
			Series []string                      `json:"series"`
			Values map[string]map[string]float64 `json:"values"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("decoding mixpanel segmentation response: %w", err)
	}
	dates := payload.Data.Series
	if len(dates) == 0 {
		dateSet := map[string]struct{}{}
		for _, m := range payload.Data.Values {
			for d := range m {
				dateSet[d] = struct{}{}
			}
		}
		for d := range dateSet {
			dates = append(dates, d)
		}
		sort.Strings(dates)
	}
	keys := make([]string, 0, len(payload.Data.Values))
	for k := range payload.Data.Values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var firstHalf, secondHalf, total float64
	for _, k := range keys {
		bd := k
		if len(keys) == 1 && k == in.Events[0] {
			bd = ""
		}
		series := payload.Data.Values[k]
		for i, d := range dates {
			v := series[d]
			res.Series = append(res.Series, SeriesPoint{Date: d, Value: v, Breakdown: bd})
			total += v
			if i < len(dates)/2 {
				firstHalf += v
			} else {
				secondHalf += v
			}
		}
	}
	delta := 0.0
	if firstHalf > 0 {
		delta = ((secondHalf - firstHalf) / firstHalf) * 100.0
	}
	res.HeadlineValue = formatNumber(total)
	res.HeadlineLabel = fmt.Sprintf("Total %s (%dd)", in.Events[0], in.RangeDays)
	res.DeltaPercent = formatDelta(delta)
	return nil
}

func (m *mixpanelProvider) runFunnel(ctx context.Context, in QueryInput, fromStr, toStr string, res *QueryResult) error {
	// Query Mixpanel segmentation totals for each event step so ad-hoc event funnels work
	// without requiring a pre-created numeric funnel_id.
	baseCount := 0
	prevCount := 0
	for i, ev := range in.Events {
		q := url.Values{
			"event":     {ev},
			"from_date": {fromStr},
			"to_date":   {toStr},
			"unit":      {"day"},
			"type":      {"unique"},
		}
		body, err := m.doGET(ctx, "/api/2.0/segmentation", q)
		if err != nil {
			return err
		}
		var payload struct {
			Data struct {
				Values map[string]map[string]float64 `json:"values"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return fmt.Errorf("decoding mixpanel funnel step response: %w", err)
		}
		stepTotal := 0
		for _, days := range payload.Data.Values {
			for _, v := range days {
				stepTotal += int(v)
			}
		}
		if i == 0 {
			baseCount = stepTotal
		}
		conv := 0.0
		if baseCount > 0 {
			conv = math.Round((float64(stepTotal)/float64(baseCount)*100)*10) / 10
		}
		drop := 0.0
		if i > 0 && prevCount > 0 {
			drop = math.Round((float64(prevCount-stepTotal)/float64(prevCount)*100)*10) / 10
		}
		res.Funnel = append(res.Funnel, FunnelStep{
			Event:         ev,
			Count:         stepTotal,
			ConversionPct: conv,
			DropoffPct:    drop,
		})
		prevCount = stepTotal
	}
	if len(res.Funnel) > 0 {
		res.HeadlineValue = fmt.Sprintf("%.1f%%", res.Funnel[len(res.Funnel)-1].ConversionPct)
	} else {
		res.HeadlineValue = "0.0%"
	}
	res.HeadlineLabel = "Overall conversion"
	res.DeltaPercent = "0.0%"
	return nil
}

func (m *mixpanelProvider) runRetention(ctx context.Context, in QueryInput, fromStr, toStr string, res *QueryResult) error {
	bornEvent := in.Events[0]
	retEvent := bornEvent
	if len(in.Events) > 1 {
		retEvent = in.Events[1]
	}
	q := url.Values{
		"born_event": {bornEvent},
		"event":      {retEvent},
		"from_date":  {fromStr},
		"to_date":    {toStr},
		"unit":       {"week"},
	}
	body, err := m.doGET(ctx, "/api/2.0/retention", q)
	if err != nil {
		return err
	}
	var payload map[string]struct {
		First  int   `json:"first"`
		Counts []int `json:"counts"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("decoding mixpanel retention response: %w", err)
	}
	cohorts := make([]string, 0, len(payload))
	for c := range payload {
		cohorts = append(cohorts, c)
	}
	sort.Strings(cohorts)
	var w1Sum, w1Count float64
	for _, c := range cohorts {
		row := payload[c]
		periods := make([]float64, 0, len(row.Counts))
		for i, cnt := range row.Counts {
			pct := 0.0
			if row.First > 0 {
				pct = math.Round((float64(cnt)/float64(row.First)*100)*10) / 10
			}
			periods = append(periods, pct)
			if i == 1 {
				w1Sum += pct
				w1Count++
			}
		}
		res.Retention = append(res.Retention, RetentionRow{
			Cohort:  c,
			Size:    row.First,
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
