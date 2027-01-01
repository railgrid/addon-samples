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

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
)

const defaultSentryBaseURL = "https://sentry.io"

// SentryProvider implements the Sentry REST API v0 client.
type SentryProvider struct {
	client *http.Client
}

// NewSentryProvider constructs a SentryProvider using the optional HTTP client.
func NewSentryProvider(client *http.Client) *SentryProvider {
	return &SentryProvider{client: httpClient(client)}
}

func (s *SentryProvider) Name() string { return errorsv1alpha1.ProviderSentry }

func (s *SentryProvider) endpoint(cfg SourceConfig) string {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return defaultSentryBaseURL
	}
	return base
}

type sentryIssue struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	Culprit   string          `json:"culprit"`
	Level     string          `json:"level"`
	Count     json.RawMessage `json:"count"`
	UserCount int64           `json:"userCount"`
	FirstSeen string          `json:"firstSeen"`
	LastSeen  string          `json:"lastSeen"`
	Project   struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"project"`
	Metadata struct {
		Type     string `json:"type"`
		Value    string `json:"value"`
		Filename string `json:"filename"`
		Function string `json:"function"`
	} `json:"metadata"`
}

func parseJSONInt64(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		if parsed, err := strconv.ParseInt(strings.TrimSpace(str), 10, 64); err == nil {
			return parsed
		}
	}
	return 0
}

// ListIssues calls GET /api/0/projects/{org}/{project}/issues/?query=is:unresolved.
func (s *SentryProvider) ListIssues(ctx context.Context, cfg SourceConfig) ([]FetchedIssue, error) {
	if strings.TrimSpace(cfg.Organization) == "" || strings.TrimSpace(cfg.Project) == "" {
		return nil, fmt.Errorf("sentry requires organization and project")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, fmt.Errorf("sentry API token is missing")
	}

	u := fmt.Sprintf(
		"%s/api/0/projects/%s/%s/issues/?query=%s",
		s.endpoint(cfg),
		url.PathEscape(cfg.Organization),
		url.PathEscape(cfg.Project),
		url.QueryEscape("is:unresolved"),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("building sentry request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Accept", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sentry list issues request failed")
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(snippet))
		if msg != "" && !strings.Contains(msg, cfg.Token) {
			return nil, fmt.Errorf("sentry returned HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("sentry returned HTTP %d", resp.StatusCode)
	}

	var raw []sentryIssue
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decoding sentry issues response: %w", err)
	}

	out := make([]FetchedIssue, 0, len(raw))
	for _, item := range raw {
		if item.ID == "" {
			continue
		}
		service := item.Project.Slug
		if service == "" {
			service = cfg.Project
		}
		stackLines := []string{}
		if item.Metadata.Type != "" || item.Metadata.Value != "" {
			stackLines = append(stackLines, strings.TrimSpace(item.Metadata.Type+": "+item.Metadata.Value))
		}
		if item.Metadata.Filename != "" || item.Metadata.Function != "" {
			stackLines = append(stackLines, fmt.Sprintf("  at %s (%s)", item.Metadata.Function, item.Metadata.Filename))
		} else if item.Culprit != "" {
			stackLines = append(stackLines, "  at "+item.Culprit)
		}
		out = append(out, FetchedIssue{
			ExternalID:   item.ID,
			Title:        item.Title,
			Culprit:      item.Culprit,
			Service:      service,
			Level:        NormalizeLevel(item.Level),
			EventCount:   parseJSONInt64(item.Count),
			UserCount:    item.UserCount,
			FirstSeen:    item.FirstSeen,
			LastSeen:     item.LastSeen,
			StackSummary: strings.Join(stackLines, "\n"),
		})
	}
	return out, nil
}

// UpdateStatus calls PUT /api/0/issues/{externalID}/ with the mapped Sentry status.
func (s *SentryProvider) UpdateStatus(ctx context.Context, cfg SourceConfig, externalID, phase string) error {
	if strings.TrimSpace(cfg.Token) == "" {
		return fmt.Errorf("sentry API token is missing")
	}
	if strings.TrimSpace(externalID) == "" {
		return fmt.Errorf("externalID is required")
	}
	sentryStatus := "unresolved"
	switch phase {
	case errorsv1alpha1.PhaseResolved:
		sentryStatus = "resolved"
	case errorsv1alpha1.PhaseIgnored:
		sentryStatus = "ignored"
	}

	body, err := json.Marshal(map[string]string{"status": sentryStatus})
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/api/0/issues/%s/", s.endpoint(cfg), url.PathEscape(externalID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("building sentry update request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("sentry update issue request failed")
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("sentry update issue returned HTTP %d", resp.StatusCode)
	}
	return nil
}
