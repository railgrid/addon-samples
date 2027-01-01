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

// Package providers implements pluggable error-tracking provider clients
// (mock, Sentry REST API v0, and Rollbar REST API) for synchronizing issues
// and pushing status changes upstream.
package providers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
)

// DefaultHTTPTimeout bounds outbound calls to Sentry and Rollbar.
const DefaultHTTPTimeout = 15 * time.Second

// SourceConfig carries connection parameters resolved from an ErrorSource
// and its referenced Secret. Token MUST never be logged or returned in errors.
type SourceConfig struct {
	Organization string
	Project      string
	BaseURL      string
	Token        string
}

// FetchedIssue is a normalized exception returned by a provider.
type FetchedIssue struct {
	ExternalID   string
	Title        string
	Culprit      string
	Service      string
	Level        string
	EventCount   int64
	UserCount    int64
	FirstSeen    string
	LastSeen     string
	StackSummary string
}

// Provider fetches issues from an error-tracking system and updates their status.
type Provider interface {
	Name() string
	ListIssues(ctx context.Context, cfg SourceConfig) ([]FetchedIssue, error)
	UpdateStatus(ctx context.Context, cfg SourceConfig, externalID, phase string) error
}

// Registry maps provider names to implementations.
type Registry struct {
	providers map[string]Provider
}

// DefaultRegistry returns a registry containing mock, sentry, and rollbar clients.
func DefaultRegistry() *Registry {
	return NewRegistry(
		NewMockProvider(),
		NewSentryProvider(nil),
		NewRollbarProvider(nil),
	)
}

// NewRegistry builds a registry from the given providers.
func NewRegistry(ps ...Provider) *Registry {
	m := make(map[string]Provider, len(ps))
	for _, p := range ps {
		m[p.Name()] = p
	}
	return &Registry{providers: m}
}

// Get returns the provider for name (empty defaults to mock).
func (r *Registry) Get(name string) (Provider, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		key = errorsv1alpha1.ProviderMock
	}
	p, ok := r.providers[key]
	if !ok {
		return nil, fmt.Errorf("unsupported provider %q (expected mock, sentry, or rollbar)", name)
	}
	return p, nil
}

func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: DefaultHTTPTimeout}
}

// NormalizeLevel maps provider-specific severities to fatal, error, or warning.
func NormalizeLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "fatal", "critical":
		return errorsv1alpha1.LevelFatal
	case "warning", "warn", "info", "debug":
		return errorsv1alpha1.LevelWarning
	default:
		return errorsv1alpha1.LevelError
	}
}

// IssueObjectName returns a deterministic DNS-label object name (<= 63 chars)
// derived from sourceName and externalID.
func IssueObjectName(sourceName, externalID string) string {
	slug := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		var b strings.Builder
		prevDash := false
		for _, r := range s {
			isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
			if isAlnum {
				b.WriteRune(r)
				prevDash = false
			} else if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
		return strings.Trim(b.String(), "-")
	}

	sum := sha256.Sum256([]byte(sourceName + "\x00" + externalID))
	hash := hex.EncodeToString(sum[:4])

	srcPart := slug(sourceName)
	extPart := slug(externalID)
	if len(srcPart) > 24 {
		srcPart = strings.TrimRight(srcPart[:24], "-")
	}
	if srcPart == "" {
		srcPart = "src"
	}
	if len(extPart) > 24 {
		extPart = strings.TrimRight(extPart[:24], "-")
	}
	if extPart == "" {
		extPart = "issue"
	}
	return fmt.Sprintf("%s-%s-%s", srcPart, extPart, hash)
}
