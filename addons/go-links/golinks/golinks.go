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

// Package golinks holds the go-links domain logic: slug normalization and
// uniqueness helpers, strict HTTP(S) target URL validation, expiration checks,
// click classification, and every workspace-scoped PostgreSQL statement.
package golinks

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	golinksv1alpha1 "github.com/railgrid/addon-samples/addons/go-links/apis/v1alpha1"
)

const (
	// MaxSlugLength is the maximum length of a normalized go-link slug.
	MaxSlugLength = 64
	// DefaultAnalyticsDays is the default window for click trend series.
	DefaultAnalyticsDays = 14
	// MaxAnalyticsDays caps analytics query ranges.
	MaxAnalyticsDays = 90
	// DefaultRecentClicksLimit is the default number of recent clicks returned.
	DefaultRecentClicksLimit = 50
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ValidSources enumerates accepted click source values.
var ValidSources = map[string]bool{
	"console":  true,
	"mcp":      true,
	"api":      true,
	"redirect": true,
}

// ValidUserAgentGroups enumerates accepted user_agent_group values.
var ValidUserAgentGroups = map[string]bool{
	"desktop": true,
	"mobile":  true,
	"cli":     true,
	"bot":     true,
	"unknown": true,
}

// NormalizeSlug strips optional leading "go/" or "/", lowercases, trims
// whitespace, turns spaces/underscores into hyphens, collapses repeated
// hyphens, and validates against ^[a-z0-9][a-z0-9-]*$ (max 64 chars).
func NormalizeSlug(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(s), "go/") {
		s = s[3:]
	}
	s = strings.TrimPrefix(s, "/")
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return "", errors.New("slug is required")
	}
	s = strings.NewReplacer(" ", "-", "_", "-").Replace(s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	s = strings.TrimSuffix(s, "-")
	if len(s) > MaxSlugLength {
		return "", fmt.Errorf("slug must be at most %d characters", MaxSlugLength)
	}
	if !slugPattern.MatchString(s) {
		return "", fmt.Errorf("slug %q must start with a letter or digit and contain only lowercase letters, digits, and hyphens", raw)
	}
	return s, nil
}

// IsSlugUnique returns true if no other ShortLink (other than excludeName)
// already uses the normalized slug. If a conflict exists, it returns false and
// the conflicting link's object name.
func IsSlugUnique(links []golinksv1alpha1.ShortLink, slug, excludeName string) (bool, string) {
	norm, err := NormalizeSlug(slug)
	if err != nil {
		return false, ""
	}
	for _, l := range links {
		if l.Name == excludeName {
			continue
		}
		existing, err := NormalizeSlug(l.Spec.Slug)
		if err != nil {
			existing = strings.ToLower(strings.TrimSpace(l.Spec.Slug))
		}
		if existing == norm {
			return false, l.Name
		}
	}
	return true, ""
}

// ValidateTargetURL ensures targetURL is an absolute http:// or https:// URL
// with a non-empty host. Dangerous schemes such as javascript:, data:,
// vbscript:, and file: are strictly rejected.
func ValidateTargetURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("targetURL is required")
	}
	if strings.ContainsAny(trimmed, "\r\n\t\x00") {
		return "", errors.New("targetURL must not contain control characters")
	}
	if len(trimmed) > 2048 {
		return "", errors.New("targetURL must be at most 2048 characters")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("targetURL is not a valid URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		if scheme == "" {
			return "", errors.New("targetURL must start with https:// or http://")
		}
		return "", fmt.Errorf("targetURL scheme %q is not allowed; only https:// and http:// URLs are permitted", scheme)
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("targetURL must include a non-empty host")
	}
	parsed.Scheme = scheme
	return parsed.String(), nil
}

// IsExpired parses an optional RFC 3339 timestamp (or YYYY-MM-DD date, treated
// as end of that UTC day) and reports whether it is in the past relative to now.
func IsExpired(expiresAt string, now time.Time) (bool, *time.Time) {
	trimmed := strings.TrimSpace(expiresAt)
	if trimmed == "" {
		return false, nil
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		utc := t.UTC()
		return !now.UTC().Before(utc), &utc
	}
	if t, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		utc := t.UTC()
		return !now.UTC().Before(utc), &utc
	}
	if d, err := time.Parse("2006-01-02", trimmed); err == nil {
		endOfDay := time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 0, time.UTC)
		return now.UTC().After(endOfDay), &endOfDay
	}
	return false, nil
}

// NormalizeSource validates and normalizes a click source value, defaulting to
// "api" when empty.
func NormalizeSource(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "api", nil
	}
	if !ValidSources[s] {
		return "", fmt.Errorf("invalid source %q: must be one of console, mcp, api, redirect", raw)
	}
	return s, nil
}

// NormalizeUserAgentGroup validates a user_agent_group value, falling back to
// classifying raw userAgent when group is empty.
func NormalizeUserAgentGroup(group, userAgent string) (string, error) {
	g := strings.ToLower(strings.TrimSpace(group))
	if g == "" {
		return ClassifyUserAgent(userAgent), nil
	}
	if !ValidUserAgentGroups[g] {
		return "", fmt.Errorf("invalid userAgentGroup %q: must be one of desktop, mobile, cli, bot, unknown", group)
	}
	return g, nil
}

// ClassifyUserAgent buckets a User-Agent string into desktop, mobile, cli,
// bot, or unknown.
func ClassifyUserAgent(ua string) string {
	s := strings.ToLower(strings.TrimSpace(ua))
	if s == "" {
		return "unknown"
	}
	for _, token := range []string{"bot", "spider", "crawler", "slurp", "preview", "headless"} {
		if strings.Contains(s, token) {
			return "bot"
		}
	}
	for _, token := range []string{"curl/", "wget/", "httpie", "go-http-client", "python-requests", "railgrid-cli", "cli"} {
		if strings.Contains(s, token) {
			return "cli"
		}
	}
	for _, token := range []string{"iphone", "ipad", "android", "mobile", "windows phone"} {
		if strings.Contains(s, token) {
			return "mobile"
		}
	}
	for _, token := range []string{"mozilla/", "chrome/", "safari/", "firefox/", "edg/", "macintosh", "windows nt", "x11"} {
		if strings.Contains(s, token) {
			return "desktop"
		}
	}
	return "unknown"
}

// NormalizeReferrer trims and bounds a referrer string to 256 characters.
// When a full URL is provided, it extracts the host for clean grouping.
func NormalizeReferrer(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(s), "http://") || strings.HasPrefix(strings.ToLower(s), "https://") {
		if parsed, err := url.Parse(s); err == nil && parsed.Host != "" {
			s = strings.ToLower(parsed.Host)
		}
	}
	if len(s) > 256 {
		s = s[:256]
	}
	return s
}

// NormalizeActor trims and bounds an actor identifier to 128 characters.
func NormalizeActor(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 128 {
		s = s[:128]
	}
	return s
}

// ClickInput captures the attributes for recording a new click event.
type ClickInput struct {
	LinkUID        string
	LinkName       string
	Slug           string
	Actor          string
	Referrer       string
	Source         string
	UserAgent      string
	UserAgentGroup string
	ClickedAt      time.Time
}

// ClickRecord represents a persisted click event in golink_clicks.
type ClickRecord struct {
	ID             string    `json:"id"`
	LinkUID        string    `json:"linkUID"`
	LinkName       string    `json:"linkName"`
	Slug           string    `json:"slug"`
	Actor          string    `json:"actor"`
	Referrer       string    `json:"referrer"`
	Source         string    `json:"source"`
	UserAgentGroup string    `json:"userAgentGroup"`
	ClickedAt      time.Time `json:"clickedAt"`
}

// LinkStats summarizes click totals for a single ShortLink.
type LinkStats struct {
	ClickCount    int64      `json:"clickCount"`
	UniqueActors  int64      `json:"uniqueActors"`
	LastClickedAt *time.Time `json:"lastClickedAt,omitempty"`
}

// DailyBucket holds click counts for a single UTC calendar day.
type DailyBucket struct {
	Date         string `json:"date"`
	Clicks       int64  `json:"clicks"`
	UniqueActors int64  `json:"uniqueActors"`
}

// BreakdownItem holds a labeled count and share percentage.
type BreakdownItem struct {
	Label   string  `json:"label"`
	Count   int64   `json:"count"`
	Percent float64 `json:"percent"`
}

// TopLinkItem summarizes click volume for a link in a leaderboard.
type TopLinkItem struct {
	LinkUID       string     `json:"linkUID"`
	LinkName      string     `json:"linkName"`
	Slug          string     `json:"slug"`
	Clicks        int64      `json:"clicks"`
	UniqueActors  int64      `json:"uniqueActors"`
	LastClickedAt *time.Time `json:"lastClickedAt,omitempty"`
}

// Analytics holds rolled-up click analytics for either one link or a workspace.
type Analytics struct {
	Days         int             `json:"days"`
	LinkName     string          `json:"linkName,omitempty"`
	TotalClicks  int64           `json:"totalClicks"`
	UniqueActors int64           `json:"uniqueActors"`
	DailySeries  []DailyBucket   `json:"dailySeries"`
	Referrers    []BreakdownItem `json:"referrers"`
	Sources      []BreakdownItem `json:"sources"`
	UserAgents   []BreakdownItem `json:"userAgents"`
	TopLinks     []TopLinkItem   `json:"topLinks,omitempty"`
	RecentClicks []ClickRecord   `json:"recentClicks"`
}

func newClickID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "clk_" + hex.EncodeToString(b)
}

// RecordClick inserts a click row into golink_clicks and returns the stored
// record alongside updated aggregate LinkStats for that link.
func RecordClick(ctx context.Context, ws database.Workspace, in ClickInput) (ClickRecord, LinkStats, error) {
	if strings.TrimSpace(in.LinkUID) == "" || strings.TrimSpace(in.LinkName) == "" {
		return ClickRecord{}, LinkStats{}, errors.New("linkUID and linkName are required")
	}
	slug, err := NormalizeSlug(in.Slug)
	if err != nil {
		return ClickRecord{}, LinkStats{}, err
	}
	source, err := NormalizeSource(in.Source)
	if err != nil {
		return ClickRecord{}, LinkStats{}, err
	}
	uaGroup, err := NormalizeUserAgentGroup(in.UserAgentGroup, in.UserAgent)
	if err != nil {
		return ClickRecord{}, LinkStats{}, err
	}
	clickedAt := in.ClickedAt.UTC()
	if clickedAt.IsZero() {
		clickedAt = time.Now().UTC()
	}
	rec := ClickRecord{
		ID:             newClickID(),
		LinkUID:        in.LinkUID,
		LinkName:       in.LinkName,
		Slug:           slug,
		Actor:          NormalizeActor(in.Actor),
		Referrer:       NormalizeReferrer(in.Referrer),
		Source:         source,
		UserAgentGroup: uaGroup,
		ClickedAt:      clickedAt,
	}

	var stats LinkStats
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO golink_clicks (
				workspace, id, link_uid, link_name, slug, actor, referrer, source, user_agent_group, clicked_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			rec.ID, rec.LinkUID, rec.LinkName, rec.Slug, rec.Actor, rec.Referrer, rec.Source, rec.UserAgentGroup, rec.ClickedAt,
		); err != nil {
			return err
		}
		var last sql.NullTime
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*),
			       COUNT(DISTINCT NULLIF(actor, '')),
			       MAX(clicked_at)
			FROM golink_clicks
			WHERE workspace = $1 AND link_uid = $2`,
			rec.LinkUID,
		).Scan(&stats.ClickCount, &stats.UniqueActors, &last); err != nil {
			return err
		}
		if last.Valid {
			t := last.Time.UTC()
			stats.LastClickedAt = &t
		}
		return nil
	})
	if err != nil {
		return ClickRecord{}, LinkStats{}, err
	}
	return rec, stats, nil
}

// GetLinkStats returns aggregate click statistics for one ShortLink UID.
func GetLinkStats(ctx context.Context, ws database.Workspace, linkUID string) (LinkStats, error) {
	var stats LinkStats
	var last sql.NullTime
	err := ws.QueryRow(ctx, `
		SELECT COUNT(*),
		       COUNT(DISTINCT NULLIF(actor, '')),
		       MAX(clicked_at)
		FROM golink_clicks
		WHERE workspace = $1 AND link_uid = $2`,
		linkUID,
	).Scan(&stats.ClickCount, &stats.UniqueActors, &last)
	if err != nil {
		return LinkStats{}, err
	}
	if last.Valid {
		t := last.Time.UTC()
		stats.LastClickedAt = &t
	}
	return stats, nil
}

// GetWorkspaceStatsByLink returns click stats keyed by link_uid across the workspace.
func GetWorkspaceStatsByLink(ctx context.Context, ws database.Workspace) (map[string]LinkStats, error) {
	rows, err := ws.Query(ctx, `
		SELECT link_uid,
		       COUNT(*),
		       COUNT(DISTINCT NULLIF(actor, '')),
		       MAX(clicked_at)
		FROM golink_clicks
		WHERE workspace = $1
		GROUP BY link_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]LinkStats)
	for rows.Next() {
		var uid string
		var stats LinkStats
		var last sql.NullTime
		if err := rows.Scan(&uid, &stats.ClickCount, &stats.UniqueActors, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			t := last.Time.UTC()
			stats.LastClickedAt = &t
		}
		out[uid] = stats
	}
	return out, rows.Err()
}

// GetWorkspaceTotals returns total clicks, clicks in the last 7 days, and
// distinct non-empty actors across the entire workspace.
func GetWorkspaceTotals(ctx context.Context, ws database.Workspace, now time.Time) (totalClicks, clicks7d, uniqueActors int64, err error) {
	since7d := now.UTC().Add(-7 * 24 * time.Hour)
	err = ws.QueryRow(ctx, `
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE clicked_at >= $2),
		       COUNT(DISTINCT NULLIF(actor, ''))
		FROM golink_clicks
		WHERE workspace = $1`,
		since7d,
	).Scan(&totalClicks, &clicks7d, &uniqueActors)
	return totalClicks, clicks7d, uniqueActors, err
}

// DeleteLinkRows removes all click events owned by a ShortLink UID. Called by
// the ShortLink reconciler before releasing its finalizer.
func DeleteLinkRows(ctx context.Context, ws database.Workspace, linkUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM golink_clicks WHERE workspace = $1 AND link_uid = $2`, linkUID)
	return err
}

// ListRecentClicks returns the most recent click events for a workspace or a
// specific link UID (when linkUID is non-empty).
func ListRecentClicks(ctx context.Context, ws database.Workspace, linkUID string, limit int) ([]ClickRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = DefaultRecentClicksLimit
	}
	rows, err := ws.Query(ctx, `
		SELECT id, link_uid, link_name, slug, actor, referrer, source, user_agent_group, clicked_at
		FROM golink_clicks
		WHERE workspace = $1 AND ($2 = '' OR link_uid = $2)
		ORDER BY clicked_at DESC, id DESC
		LIMIT $3`,
		linkUID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []ClickRecord{}
	for rows.Next() {
		var r ClickRecord
		if err := rows.Scan(&r.ID, &r.LinkUID, &r.LinkName, &r.Slug, &r.Actor, &r.Referrer, &r.Source, &r.UserAgentGroup, &r.ClickedAt); err != nil {
			return nil, err
		}
		r.ClickedAt = r.ClickedAt.UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetAnalytics computes click rollups over the last `days` UTC calendar days
// for either one link UID or the entire workspace (when linkUID is empty).
func GetAnalytics(ctx context.Context, ws database.Workspace, linkUID, linkName string, days int, now time.Time) (Analytics, error) {
	if days <= 0 {
		days = DefaultAnalyticsDays
	}
	if days > MaxAnalyticsDays {
		days = MaxAnalyticsDays
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	since := today.AddDate(0, 0, -(days - 1))

	a := Analytics{
		Days:         days,
		LinkName:     linkName,
		DailySeries:  make([]DailyBucket, 0, days),
		Referrers:    []BreakdownItem{},
		Sources:      []BreakdownItem{},
		UserAgents:   []BreakdownItem{},
		RecentClicks: []ClickRecord{},
	}

	// Totals in range.
	if err := ws.QueryRow(ctx, `
		SELECT COUNT(*), COUNT(DISTINCT NULLIF(actor, ''))
		FROM golink_clicks
		WHERE workspace = $1
		  AND ($2 = '' OR link_uid = $2)
		  AND clicked_at >= $3`,
		linkUID, since,
	).Scan(&a.TotalClicks, &a.UniqueActors); err != nil {
		return Analytics{}, err
	}

	// Daily series (filled with zero-count days for crisp charts).
	dailyMap := make(map[string]DailyBucket, days)
	dRows, err := ws.Query(ctx, `
		SELECT to_char(date_trunc('day', clicked_at AT TIME ZONE 'UTC'), 'YYYY-MM-DD') AS day,
		       COUNT(*),
		       COUNT(DISTINCT NULLIF(actor, ''))
		FROM golink_clicks
		WHERE workspace = $1
		  AND ($2 = '' OR link_uid = $2)
		  AND clicked_at >= $3
		GROUP BY day
		ORDER BY day ASC`,
		linkUID, since,
	)
	if err != nil {
		return Analytics{}, err
	}
	for dRows.Next() {
		var b DailyBucket
		if err := dRows.Scan(&b.Date, &b.Clicks, &b.UniqueActors); err != nil {
			_ = dRows.Close()
			return Analytics{}, err
		}
		dailyMap[b.Date] = b
	}
	if err := dRows.Err(); err != nil {
		_ = dRows.Close()
		return Analytics{}, err
	}
	_ = dRows.Close()

	for i := 0; i < days; i++ {
		key := since.AddDate(0, 0, i).Format("2006-01-02")
		if b, ok := dailyMap[key]; ok {
			a.DailySeries = append(a.DailySeries, b)
		} else {
			a.DailySeries = append(a.DailySeries, DailyBucket{Date: key})
		}
	}

	// Referrer breakdown.
	if a.Referrers, err = queryBreakdown(ctx, ws, `
		SELECT COALESCE(NULLIF(referrer, ''), 'Direct') AS label, COUNT(*)
		FROM golink_clicks
		WHERE workspace = $1
		  AND ($2 = '' OR link_uid = $2)
		  AND clicked_at >= $3
		GROUP BY label
		ORDER BY COUNT(*) DESC, label ASC
		LIMIT 10`, linkUID, since, a.TotalClicks); err != nil {
		return Analytics{}, err
	}

	// Source breakdown.
	if a.Sources, err = queryBreakdown(ctx, ws, `
		SELECT source AS label, COUNT(*)
		FROM golink_clicks
		WHERE workspace = $1
		  AND ($2 = '' OR link_uid = $2)
		  AND clicked_at >= $3
		GROUP BY source
		ORDER BY COUNT(*) DESC, source ASC`, linkUID, since, a.TotalClicks); err != nil {
		return Analytics{}, err
	}

	// User-agent group breakdown.
	if a.UserAgents, err = queryBreakdown(ctx, ws, `
		SELECT user_agent_group AS label, COUNT(*)
		FROM golink_clicks
		WHERE workspace = $1
		  AND ($2 = '' OR link_uid = $2)
		  AND clicked_at >= $3
		GROUP BY user_agent_group
		ORDER BY COUNT(*) DESC, user_agent_group ASC`, linkUID, since, a.TotalClicks); err != nil {
		return Analytics{}, err
	}

	// Top links leaderboard when querying workspace-wide.
	if linkUID == "" {
		top, err := queryTopLinks(ctx, ws, since, 10)
		if err != nil {
			return Analytics{}, err
		}
		a.TopLinks = top
	}

	// Recent clicks log.
	recent, err := ListRecentClicks(ctx, ws, linkUID, DefaultRecentClicksLimit)
	if err != nil {
		return Analytics{}, err
	}
	a.RecentClicks = recent

	return a, nil
}

// GetTopLinks returns top links by clicks since the given timestamp.
func GetTopLinks(ctx context.Context, ws database.Workspace, since time.Time, limit int) ([]TopLinkItem, error) {
	return queryTopLinks(ctx, ws, since, limit)
}

func queryTopLinks(ctx context.Context, ws database.Workspace, since time.Time, limit int) ([]TopLinkItem, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := ws.Query(ctx, `
		SELECT link_uid,
		       MAX(link_name),
		       MAX(slug),
		       COUNT(*),
		       COUNT(DISTINCT NULLIF(actor, '')),
		       MAX(clicked_at)
		FROM golink_clicks
		WHERE workspace = $1 AND ($2::timestamptz IS NULL OR clicked_at >= $2)
		GROUP BY link_uid
		ORDER BY COUNT(*) DESC, MAX(slug) ASC
		LIMIT $3`,
		nullableTime(since), limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []TopLinkItem{}
	for rows.Next() {
		var item TopLinkItem
		var last sql.NullTime
		if err := rows.Scan(&item.LinkUID, &item.LinkName, &item.Slug, &item.Clicks, &item.UniqueActors, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			t := last.Time.UTC()
			item.LastClickedAt = &t
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

func queryBreakdown(ctx context.Context, ws database.Workspace, query, linkUID string, since time.Time, total int64) ([]BreakdownItem, error) {
	rows, err := ws.Query(ctx, query, linkUID, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []BreakdownItem{}
	for rows.Next() {
		var item BreakdownItem
		if err := rows.Scan(&item.Label, &item.Count); err != nil {
			return nil, err
		}
		if total > 0 {
			item.Percent = float64(item.Count) * 100 / float64(total)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
