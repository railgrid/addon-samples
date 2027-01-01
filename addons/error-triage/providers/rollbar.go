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

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
)

const defaultRollbarBaseURL = "https://api.rollbar.com"

// RollbarProvider implements the Rollbar REST API v1 client.
type RollbarProvider struct {
	client *http.Client
}

// NewRollbarProvider constructs a RollbarProvider using the optional HTTP client.
func NewRollbarProvider(client *http.Client) *RollbarProvider {
	return &RollbarProvider{client: httpClient(client)}
}

func (rb *RollbarProvider) Name() string { return errorsv1alpha1.ProviderRollbar }

func (rb *RollbarProvider) endpoint(cfg SourceConfig) string {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return defaultRollbarBaseURL
	}
	return base
}

type rollbarListResponse struct {
	Err     int    `json:"err"`
	Message string `json:"message"`
	Result  struct {
		Items []rollbarItem `json:"items"`
	} `json:"result"`
}

type rollbarItem struct {
	ID                     int64  `json:"id"`
	Counter                int64  `json:"counter"`
	Title                  string `json:"title"`
	Level                  string `json:"level"`
	Environment            string `json:"environment"`
	TotalOccurrences       int64  `json:"total_occurrences"`
	UniqueOccurrences      int64  `json:"unique_occurrences"`
	FirstOccurrenceTime    int64  `json:"first_occurrence_timestamp"`
	LastOccurrenceTime     int64  `json:"last_occurrence_timestamp"`
	Framework              string `json:"framework"`
	LastActivatedTimestamp int64  `json:"last_activated_timestamp"`
}

func unixToRFC3339(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

// ListIssues calls GET /api/1/items/?status=active.
func (rb *RollbarProvider) ListIssues(ctx context.Context, cfg SourceConfig) ([]FetchedIssue, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, fmt.Errorf("rollbar access token is missing")
	}

	u := fmt.Sprintf("%s/api/1/items/?status=active", rb.endpoint(cfg))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("building rollbar request: %w", err)
	}
	req.Header.Set("X-Rollbar-Access-Token", cfg.Token)
	req.Header.Set("Accept", "application/json")

	resp, err := rb.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rollbar list items request failed")
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(snippet))
		if msg != "" && !strings.Contains(msg, cfg.Token) {
			return nil, fmt.Errorf("rollbar returned HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("rollbar returned HTTP %d", resp.StatusCode)
	}

	var parsed rollbarListResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decoding rollbar items response: %w", err)
	}
	if parsed.Err != 0 {
		msg := parsed.Message
		if strings.Contains(msg, cfg.Token) {
			msg = "API error"
		}
		return nil, fmt.Errorf("rollbar API error (%d): %s", parsed.Err, msg)
	}

	out := make([]FetchedIssue, 0, len(parsed.Result.Items))
	for _, item := range parsed.Result.Items {
		if item.ID == 0 {
			continue
		}
		service := cfg.Project
		if service == "" {
			service = item.Environment
		}
		stackSummary := item.Title
		if item.Framework != "" {
			stackSummary = fmt.Sprintf("%s\n  framework: %s (env: %s, item #%d)", item.Title, item.Framework, item.Environment, item.Counter)
		}
		out = append(out, FetchedIssue{
			ExternalID:   strconv.FormatInt(item.ID, 10),
			Title:        item.Title,
			Culprit:      item.Environment,
			Service:      service,
			Level:        NormalizeLevel(item.Level),
			EventCount:   item.TotalOccurrences,
			UserCount:    item.UniqueOccurrences,
			FirstSeen:    unixToRFC3339(item.FirstOccurrenceTime),
			LastSeen:     unixToRFC3339(item.LastOccurrenceTime),
			StackSummary: stackSummary,
		})
	}
	return out, nil
}

// UpdateStatus calls PATCH /api/1/item/{externalID} with the mapped Rollbar status.
func (rb *RollbarProvider) UpdateStatus(ctx context.Context, cfg SourceConfig, externalID, phase string) error {
	if strings.TrimSpace(cfg.Token) == "" {
		return fmt.Errorf("rollbar access token is missing")
	}
	if strings.TrimSpace(externalID) == "" {
		return fmt.Errorf("externalID is required")
	}

	status := "active"
	switch phase {
	case errorsv1alpha1.PhaseResolved:
		status = "resolved"
	case errorsv1alpha1.PhaseIgnored:
		status = "muted"
	}

	body, err := json.Marshal(map[string]string{"status": status})
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/api/1/item/%s", rb.endpoint(cfg), url.PathEscape(externalID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, u, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("building rollbar update request: %w", err)
	}
	req.Header.Set("X-Rollbar-Access-Token", cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := rb.client.Do(req)
	if err != nil {
		return fmt.Errorf("rollbar update item request failed")
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("rollbar update item returned HTTP %d", resp.StatusCode)
	}
	return nil
}
