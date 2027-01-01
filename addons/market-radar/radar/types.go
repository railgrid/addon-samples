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

// Package radar holds market-radar's domain logic: fetching and parsing
// RSS 2.0, Atom, webpage, and mock WatchSources, computing deterministic
// fingerprints, and running workspace-scoped Postgres queries over
// radar_items.
package radar

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	radarv1alpha1 "github.com/railgrid/addon-samples/addons/market-radar/apis/v1alpha1"
)

// Item is a stored market intelligence item returned by backend endpoints and MCP tools.
type Item struct {
	ID           string    `json:"id"`
	SourceUID    string    `json:"sourceUid"`
	SourceName   string    `json:"sourceName"`
	Category     string    `json:"category"`
	Title        string    `json:"title"`
	URL          string    `json:"url"`
	Summary      string    `json:"summary"`
	PublishedAt  time.Time `json:"publishedAt"`
	DiscoveredAt time.Time `json:"discoveredAt"`
	Fingerprint  string    `json:"fingerprint"`
}

// FetchedItem is an item extracted from a WatchSource poll before persistence.
type FetchedItem struct {
	Title       string
	URL         string
	Summary     string
	PublishedAt time.Time
	Fingerprint string
}

// FetchResult is the outcome of fetching a WatchSource once.
type FetchResult struct {
	Items       []FetchedItem
	ContentHash string
}

// Filter narrows Search results across a workspace's radar_items.
type Filter struct {
	Category  string
	Source    string
	Query     string
	SinceDays int
	Limit     int
}

// CategoryCount groups item counts by category in a Digest.
type CategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// SourceCount groups item counts by source in a Digest.
type SourceCount struct {
	SourceName string `json:"sourceName"`
	Category   string `json:"category"`
	Count      int    `json:"count"`
}

// Digest summarizes recent radar activity across a workspace.
type Digest struct {
	SinceDays  int             `json:"sinceDays"`
	TotalItems int             `json:"totalItems"`
	ByCategory []CategoryCount `json:"byCategory"`
	BySource   []SourceCount   `json:"bySource"`
	Newest     []Item          `json:"newest"`
}

// PollResult is returned by the poll-now verb and poll_source MCP tool.
type PollResult struct {
	NewItems     int       `json:"newItems"`
	TotalItems   int       `json:"totalItems"`
	ContentHash  string    `json:"contentHash"`
	LastPolledAt time.Time `json:"lastPolledAt"`
}

// PollInterval returns the effective polling interval for a WatchSource,
// defaulting to 60 minutes and enforcing a minimum of 15 minutes.
func PollInterval(src *radarv1alpha1.WatchSource) time.Duration {
	minutes := src.Spec.PollIntervalMinutes
	if minutes <= 0 {
		minutes = radarv1alpha1.DefaultPollIntervalMinutes
	}
	if minutes < radarv1alpha1.MinPollIntervalMinutes {
		minutes = radarv1alpha1.MinPollIntervalMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// Fingerprint computes a deterministic SHA-256 hex fingerprint for an item
// scoped to its source UID, link/URL, title, and published timestamp.
func Fingerprint(sourceUID, itemURL, title string, publishedAt time.Time) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s",
		strings.TrimSpace(sourceUID),
		strings.TrimSpace(itemURL),
		strings.TrimSpace(title),
		publishedAt.UTC().Format(time.RFC3339),
	)
	return hex.EncodeToString(h.Sum(nil))
}

// ItemID derives a stable primary-key suffix from a fingerprint.
func ItemID(fingerprint string) string {
	if len(fingerprint) >= 32 {
		return fingerprint[:32]
	}
	return fingerprint
}

// HashBytes returns the SHA-256 hex digest of raw content.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ClampSinceDays normalizes a sinceDays parameter to [1, 365], defaulting to 7.
func ClampSinceDays(days int) int {
	if days <= 0 {
		return 7
	}
	if days > 365 {
		return 365
	}
	return days
}
