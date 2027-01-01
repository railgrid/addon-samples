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

// Package providers implements the analytics provider registry (mock, PostHog,
// and Mixpanel) and shared secret loading helpers.
package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

const (
	ProviderMock     = "mock"
	ProviderPostHog  = "posthog"
	ProviderMixpanel = "mixpanel"

	InsightTrend     = "trend"
	InsightFunnel    = "funnel"
	InsightRetention = "retention"

	DefaultRangeDays = 14
	MaxRangeDays     = 365
)

var secretsGVR = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}

// QueryInput specifies an analytics query to execute against a provider.
type QueryInput struct {
	InsightType    string   `json:"insightType"`
	Events         []string `json:"events"`
	RangeDays      int      `json:"rangeDays,omitempty"`
	BreakdownBy    string   `json:"breakdownBy,omitempty"`
	FeatureFlagKey string   `json:"featureFlagKey,omitempty"`
}

// SeriesPoint represents a single data point on a trend series.
type SeriesPoint struct {
	Date      string  `json:"date"`
	Value     float64 `json:"value"`
	Breakdown string  `json:"breakdown,omitempty"`
}

// FunnelStep represents one step of a conversion funnel.
type FunnelStep struct {
	Event         string  `json:"event"`
	Count         int     `json:"count"`
	ConversionPct float64 `json:"conversionPct"`
	DropoffPct    float64 `json:"dropoffPct"`
}

// RetentionRow represents one cohort's retention percentages across periods.
type RetentionRow struct {
	Cohort  string    `json:"cohort"`
	Size    int       `json:"size"`
	Periods []float64 `json:"periods"`
}

// VariantLift summarizes conversion lift across a feature-flag variant.
type VariantLift struct {
	Variant       string  `json:"variant"`
	ConversionPct float64 `json:"conversionPct"`
	Users         int     `json:"users"`
	LiftPct       float64 `json:"liftPct"`
}

// QueryResult is the normalized result returned by any analytics provider.
type QueryResult struct {
	Provider       string         `json:"provider"`
	InsightType    string         `json:"insightType"`
	Events         []string       `json:"events"`
	RangeDays      int            `json:"rangeDays"`
	BreakdownBy    string         `json:"breakdownBy,omitempty"`
	FeatureFlagKey string         `json:"featureFlagKey,omitempty"`
	HeadlineValue  string         `json:"headlineValue"`
	HeadlineLabel  string         `json:"headlineLabel"`
	DeltaPercent   string         `json:"deltaPercent"`
	Series         []SeriesPoint  `json:"series,omitempty"`
	Funnel         []FunnelStep   `json:"funnel,omitempty"`
	Retention      []RetentionRow `json:"retention,omitempty"`
	FlagVariants   []VariantLift  `json:"flagVariants,omitempty"`
	GeneratedAt    time.Time      `json:"generatedAt"`
}

// SyncStatus summarizes a provider validation/sync call.
type SyncStatus struct {
	TrackedEvents int
	Message       string
}

// Provider executes health checks and queries against an analytics backend.
type Provider interface {
	Name() string
	Sync(ctx context.Context) (SyncStatus, error)
	RunQuery(ctx context.Context, input QueryInput) (*QueryResult, error)
}

// ClientConfig configures a provider client instance.
type ClientConfig struct {
	Provider   string
	ProjectID  string
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// New constructs a Provider from cfg.
func New(cfg ClientConfig) (Provider, error) {
	name := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if name == "" {
		name = ProviderMock
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	switch name {
	case ProviderMock:
		return newMockProvider(cfg.ProjectID), nil
	case ProviderPostHog:
		if strings.TrimSpace(cfg.APIKey) == "" {
			return nil, errors.New("posthog provider requires an API token from secretRef")
		}
		return newPostHogProvider(cfg.ProjectID, cfg.BaseURL, cfg.APIKey, client), nil
	case ProviderMixpanel:
		if strings.TrimSpace(cfg.APIKey) == "" {
			return nil, errors.New("mixpanel provider requires an API token from secretRef")
		}
		return newMixpanelProvider(cfg.ProjectID, cfg.BaseURL, cfg.APIKey, client), nil
	default:
		return nil, fmt.Errorf("unsupported analytics provider %q (expected mock, posthog, or mixpanel)", cfg.Provider)
	}
}

// ValidateQuery normalizes defaults and validates QueryInput fields.
func ValidateQuery(in QueryInput) (QueryInput, error) {
	out := in
	out.InsightType = strings.ToLower(strings.TrimSpace(out.InsightType))
	switch out.InsightType {
	case InsightTrend, InsightFunnel, InsightRetention:
	case "":
		out.InsightType = InsightTrend
	default:
		return QueryInput{}, fmt.Errorf("invalid insightType %q (expected trend, funnel, or retention)", in.InsightType)
	}
	cleaned := make([]string, 0, len(out.Events))
	for _, ev := range out.Events {
		ev = strings.TrimSpace(ev)
		if ev != "" {
			cleaned = append(cleaned, ev)
		}
	}
	if len(cleaned) == 0 {
		return QueryInput{}, errors.New("events must contain at least one event name")
	}
	if len(cleaned) > 20 {
		return QueryInput{}, errors.New("events may contain at most 20 event names")
	}
	out.Events = cleaned
	if out.RangeDays <= 0 {
		out.RangeDays = DefaultRangeDays
	}
	if out.RangeDays > MaxRangeDays {
		return QueryInput{}, fmt.Errorf("rangeDays must be between 1 and %d", MaxRangeDays)
	}
	out.BreakdownBy = strings.TrimSpace(out.BreakdownBy)
	out.FeatureFlagKey = strings.TrimSpace(out.FeatureFlagKey)
	return out, nil
}

// ReadSecretKey loads the provider API token from default/<secretRef>.
// It never logs or includes secret values in returned errors.
func ReadSecretKey(ctx context.Context, dyn dynamic.Interface, secretRef string) (string, error) {
	ref := strings.TrimSpace(secretRef)
	if ref == "" {
		return "", nil
	}
	if dyn == nil {
		return "", errors.New("dynamic client is required to read secretRef")
	}
	ns := "default"
	name := ref
	if parts := strings.SplitN(ref, "/", 2); len(parts) == 2 {
		ns = strings.TrimSpace(parts[0])
		name = strings.TrimSpace(parts[1])
		if ns == "" {
			ns = "default"
		}
	}
	if ns != "default" {
		return "", fmt.Errorf("secretRef %q must reference a secret in the default namespace", secretRef)
	}
	obj, err := dyn.Resource(secretsGVR).Namespace(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("reading secret %s/%s: %w", ns, name, err)
	}
	dataMap, ok := obj.Object["data"].(map[string]any)
	if !ok || len(dataMap) == 0 {
		return "", fmt.Errorf("secret %s/%s has no data entries", ns, name)
	}
	// Prefer well-known key names before falling back to any non-empty key.
	preferred := []string{"apiKey", "api_key", "token", "key", "secret"}
	for _, k := range preferred {
		if raw, exists := dataMap[k]; exists {
			if decoded := decodeSecretEntry(raw); decoded != "" {
				return decoded, nil
			}
		}
	}
	for _, raw := range dataMap {
		if decoded := decodeSecretEntry(raw); decoded != "" {
			return decoded, nil
		}
	}
	return "", fmt.Errorf("secret %s/%s contains no non-empty API token", ns, name)
}

func decodeSecretEntry(raw any) string {
	s, ok := raw.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return ""
	}
	// Unstructured core/v1 Secrets store base64-encoded strings in .data.
	decoded, err := decodeBase64(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(decoded)
}

func formatDelta(delta float64) string {
	if delta > 0 {
		return fmt.Sprintf("+%.1f%%", delta)
	}
	if delta < 0 {
		return fmt.Sprintf("%.1f%%", delta)
	}
	return "0.0%"
}

func formatNumber(n float64) string {
	rounded := int64(n + 0.5)
	if rounded < 0 {
		return fmt.Sprintf("%d", rounded)
	}
	s := fmt.Sprintf("%d", rounded)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		b.WriteByte(',')
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func redactToken(msg, token string) string {
	if token == "" {
		return msg
	}
	return strings.ReplaceAll(msg, token, "[redacted]")
}
