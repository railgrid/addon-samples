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

// Package changelog contains the changelog add-on's domain logic and every
// workspace-scoped Postgres statement over changelog_subscribers,
// changelog_reactions, and changelog_views.
package changelog

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"sort"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// AllAreas represents a workspace-wide subscription across all product areas.
const AllAreas = "*"

// Canonical emoji keys allowed in changelog_reactions.
var AllowedEmojis = []string{"rocket", "heart", "celebrate", "eyes", "thumbsup"}

var emojiSet = map[string]bool{
	"rocket":    true,
	"heart":     true,
	"celebrate": true,
	"eyes":      true,
	"thumbsup":  true,
}

var sourceSet = map[string]bool{
	"console": true,
	"feed":    true,
	"mcp":     true,
	"widget":  true,
}

var categorySet = map[string]bool{
	"new":         true,
	"improvement": true,
	"fix":         true,
	"security":    true,
	"breaking":    true,
}

var stateSet = map[string]bool{
	"draft":     true,
	"published": true,
	"archived":  true,
}

var audienceSet = map[string]bool{
	"public":   true,
	"internal": true,
	"beta":     true,
}

var colorTokenSet = map[string]bool{
	"accent":  true,
	"success": true,
	"warning": true,
	"danger":  true,
	"info":    true,
}

// ReactionSummary summarizes counts for one emoji reaction on a release note.
type ReactionSummary struct {
	Emoji   string `json:"emoji"`
	Count   int64  `json:"count"`
	Reacted bool   `json:"reacted"`
}

// ReactionRow is a raw reaction record used in pure aggregation.
type ReactionRow struct {
	Actor string
	Emoji string
}

// Subscriber is a row in changelog_subscribers.
type Subscriber struct {
	ID             string    `json:"id"`
	Email          string    `json:"email"`
	ProductAreaRef string    `json:"productAreaRef"`
	Active         bool      `json:"active"`
	SubscribedAt   time.Time `json:"subscribedAt"`
}

// ViewEvent is a row in changelog_views.
type ViewEvent struct {
	ID          string    `json:"id"`
	ReleaseUID  string    `json:"releaseUid"`
	ReleaseName string    `json:"releaseName"`
	Viewer      string    `json:"viewer"`
	Source      string    `json:"source"`
	ViewedAt    time.Time `json:"viewedAt"`
}

// DailyPoint represents aggregated view and reaction counts for one UTC day.
type DailyPoint struct {
	Date      string `json:"date"`
	Views     int64  `json:"views"`
	Reactions int64  `json:"reactions"`
}

// ReleaseEngagement summarizes engagement metrics for one release note.
type ReleaseEngagement struct {
	ReleaseUID     string            `json:"releaseUid"`
	ReleaseName    string            `json:"releaseName"`
	ViewCount      int64             `json:"viewCount"`
	ReactionCount  int64             `json:"reactionCount"`
	EngagementRate float64           `json:"engagementRate"`
	Reactions      []ReactionSummary `json:"reactions"`
}

// FeedGroupItem is the minimal timestamp shape needed for chronological month grouping.
type FeedGroupItem struct {
	Name        string
	PublishedAt time.Time
	Pinned      bool
}

// FeedGroup groups release note names under a calendar month.
type FeedGroup struct {
	Month string   `json:"month"`
	Label string   `json:"label"`
	Names []string `json:"names"`
}

// NewID generates a random 16-byte hex identifier.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// NormalizeEmail trims whitespace and lowercases an email address.
func NormalizeEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateEmail normalizes and validates a subscriber email address.
func ValidateEmail(raw string) (string, error) {
	email := NormalizeEmail(raw)
	if email == "" {
		return "", errors.New("email is required")
	}
	if len(email) > 254 {
		return "", errors.New("email must be at most 254 characters")
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return "", fmt.Errorf("invalid email address %q", raw)
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 || !strings.Contains(email[at+1:], ".") {
		return "", fmt.Errorf("invalid email address %q", raw)
	}
	return email, nil
}

// NormalizeAreaRef maps empty or whitespace area refs to AllAreas ("*").
func NormalizeAreaRef(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || v == AllAreas {
		return AllAreas
	}
	return v
}

// ValidateEmoji ensures emoji is one of AllowedEmojis.
func ValidateEmoji(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if !emojiSet[v] {
		return "", fmt.Errorf("unsupported emoji %q; expected one of %s", raw, strings.Join(AllowedEmojis, ", "))
	}
	return v, nil
}

// ValidateSource ensures source is a recognized view source.
func ValidateSource(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "console", nil
	}
	if !sourceSet[v] {
		return "", fmt.Errorf("unsupported view source %q; expected console, feed, mcp, or widget", raw)
	}
	return v, nil
}

// ValidateCategory validates a release note category.
func ValidateCategory(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "new", nil
	}
	if !categorySet[v] {
		return "", fmt.Errorf("unsupported category %q; expected new, improvement, fix, security, or breaking", raw)
	}
	return v, nil
}

// ValidateState validates a release note state.
func ValidateState(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "draft", nil
	}
	if !stateSet[v] {
		return "", fmt.Errorf("unsupported state %q; expected draft, published, or archived", raw)
	}
	return v, nil
}

// ValidateAudience validates a release note audience.
func ValidateAudience(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "public", nil
	}
	if !audienceSet[v] {
		return "", fmt.Errorf("unsupported audience %q; expected public, internal, or beta", raw)
	}
	return v, nil
}

// ValidateColorToken validates a product area color token.
func ValidateColorToken(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "accent", nil
	}
	if !colorTokenSet[v] {
		return "", fmt.Errorf("unsupported colorToken %q; expected accent, success, warning, danger, or info", raw)
	}
	return v, nil
}

// EngagementRate returns reactions/views as a percentage rounded to one decimal place.
func EngagementRate(views, reactions int64) float64 {
	if views <= 0 || reactions <= 0 {
		return 0
	}
	rate := (float64(reactions) / float64(views)) * 100.0
	return math.Round(rate*10) / 10
}

// AggregateReactions builds a stable ordered slice for AllowedEmojis from raw rows.
func AggregateReactions(rows []ReactionRow, actor string) []ReactionSummary {
	counts := make(map[string]int64, len(AllowedEmojis))
	reacted := make(map[string]bool, len(AllowedEmojis))
	actorNorm := strings.TrimSpace(actor)
	for _, row := range rows {
		if !emojiSet[row.Emoji] {
			continue
		}
		counts[row.Emoji]++
		if actorNorm != "" && row.Actor == actorNorm {
			reacted[row.Emoji] = true
		}
	}
	out := make([]ReactionSummary, 0, len(AllowedEmojis))
	for _, emoji := range AllowedEmojis {
		out = append(out, ReactionSummary{
			Emoji:   emoji,
			Count:   counts[emoji],
			Reacted: reacted[emoji],
		})
	}
	return out
}

// BuildDailySeries fills a contiguous UTC day window ending at now.
func BuildDailySeries(now time.Time, days int, viewsByDay, reactionsByDay map[string]int64) []DailyPoint {
	if days <= 0 {
		days = 14
	}
	if days > 90 {
		days = 90
	}
	end := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	start := end.AddDate(0, 0, -(days - 1))
	out := make([]DailyPoint, 0, days)
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		out = append(out, DailyPoint{
			Date:      day,
			Views:     viewsByDay[day],
			Reactions: reactionsByDay[day],
		})
	}
	return out
}

// GroupByMonth groups release note entries chronologically into YYYY-MM buckets.
func GroupByMonth(items []FeedGroupItem) []FeedGroup {
	if len(items) == 0 {
		return []FeedGroup{}
	}
	sorted := make([]FeedGroupItem, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Pinned != sorted[j].Pinned {
			return sorted[i].Pinned
		}
		return sorted[i].PublishedAt.After(sorted[j].PublishedAt)
	})
	idxByMonth := map[string]int{}
	var groups []FeedGroup
	for _, item := range sorted {
		ts := item.PublishedAt.UTC()
		key := ts.Format("2006-01")
		label := ts.Format("January 2006")
		idx, ok := idxByMonth[key]
		if !ok {
			idx = len(groups)
			idxByMonth[key] = idx
			groups = append(groups, FeedGroup{
				Month: key,
				Label: label,
				Names: []string{},
			})
		}
		groups[idx].Names = append(groups[idx].Names, item.Name)
	}
	return groups
}

func emptyReactions() []ReactionSummary {
	out := make([]ReactionSummary, 0, len(AllowedEmojis))
	for _, e := range AllowedEmojis {
		out = append(out, ReactionSummary{Emoji: e})
	}
	return out
}

// ToggleReaction atomically toggles (or adds, when mode=="add") an emoji reaction
// for (workspace, release_uid, actor, emoji) and returns the updated tallies.
func ToggleReaction(ctx context.Context, ws database.Workspace, releaseUID, releaseName, actor, emoji, mode string) (added bool, total int64, summaries []ReactionSummary, err error) {
	emoji, err = ValidateEmoji(emoji)
	if err != nil {
		return false, 0, nil, err
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "anonymous"
	}
	if mode == "" {
		mode = "toggle"
	}
	if mode != "toggle" && mode != "add" {
		return false, 0, nil, fmt.Errorf("unsupported reaction mode %q; expected toggle or add", mode)
	}
	if strings.TrimSpace(releaseUID) == "" {
		return false, 0, nil, errors.New("releaseUid is required")
	}

	err = ws.Tx(ctx, func(tx *database.Tx) error {
		var existingID string
		scanErr := tx.QueryRow(ctx, `SELECT id FROM changelog_reactions
			WHERE workspace = $1 AND release_uid = $2 AND actor = $3 AND emoji = $4`,
			releaseUID, actor, emoji).Scan(&existingID)
		switch {
		case scanErr == nil:
			if mode == "toggle" {
				if _, err := tx.Exec(ctx, `DELETE FROM changelog_reactions
					WHERE workspace = $1 AND id = $2`, existingID); err != nil {
					return err
				}
				added = false
			} else {
				added = false
			}
		case errors.Is(scanErr, sql.ErrNoRows):
			if _, err := tx.Exec(ctx, `INSERT INTO changelog_reactions (workspace, id, release_uid, release_name, actor, emoji)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (workspace, release_uid, actor, emoji) DO NOTHING`,
				NewID(), releaseUID, releaseName, actor, emoji); err != nil {
				return err
			}
			added = true
		default:
			return scanErr
		}

		rows, err := tx.Query(ctx, `SELECT actor, emoji FROM changelog_reactions
			WHERE workspace = $1 AND release_uid = $2`, releaseUID)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		var raw []ReactionRow
		for rows.Next() {
			var r ReactionRow
			if err := rows.Scan(&r.Actor, &r.Emoji); err != nil {
				return err
			}
			raw = append(raw, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		summaries = AggregateReactions(raw, actor)
		total = int64(len(raw))
		return nil
	})
	return added, total, summaries, err
}

// ListReactionsForRelease returns ordered emoji counts and total for one release note.
func ListReactionsForRelease(ctx context.Context, ws database.Workspace, releaseUID, actor string) ([]ReactionSummary, int64, error) {
	rows, err := ws.Query(ctx, `SELECT actor, emoji FROM changelog_reactions
		WHERE workspace = $1 AND release_uid = $2`, releaseUID)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	var raw []ReactionRow
	for rows.Next() {
		var r ReactionRow
		if err := rows.Scan(&r.Actor, &r.Emoji); err != nil {
			return nil, 0, err
		}
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return AggregateReactions(raw, actor), int64(len(raw)), nil
}

// ListReactionsForWorkspace returns per-release reaction summaries and totals.
func ListReactionsForWorkspace(ctx context.Context, ws database.Workspace, actor string) (byUID map[string][]ReactionSummary, totalsByUID map[string]int64, grandTotal int64, emojiTotals map[string]int64, err error) {
	rows, err := ws.Query(ctx, `SELECT release_uid, actor, emoji FROM changelog_reactions
		WHERE workspace = $1`)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	defer func() { _ = rows.Close() }()

	grouped := map[string][]ReactionRow{}
	emojiTotals = make(map[string]int64, len(AllowedEmojis))
	for _, e := range AllowedEmojis {
		emojiTotals[e] = 0
	}
	for rows.Next() {
		var uid string
		var r ReactionRow
		if err := rows.Scan(&uid, &r.Actor, &r.Emoji); err != nil {
			return nil, nil, 0, nil, err
		}
		grouped[uid] = append(grouped[uid], r)
		grandTotal++
		if emojiSet[r.Emoji] {
			emojiTotals[r.Emoji]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, 0, nil, err
	}
	byUID = make(map[string][]ReactionSummary, len(grouped))
	totalsByUID = make(map[string]int64, len(grouped))
	for uid, list := range grouped {
		byUID[uid] = AggregateReactions(list, actor)
		totalsByUID[uid] = int64(len(list))
	}
	return byUID, totalsByUID, grandTotal, emojiTotals, nil
}

// RecordView inserts a view event into changelog_views and returns the updated view count.
func RecordView(ctx context.Context, ws database.Workspace, releaseUID, releaseName, viewer, source string, at time.Time) (int64, error) {
	source, err := ValidateSource(source)
	if err != nil {
		return 0, err
	}
	viewer = strings.TrimSpace(viewer)
	if viewer == "" {
		viewer = "anonymous"
	}
	if strings.TrimSpace(releaseUID) == "" {
		return 0, errors.New("releaseUid is required")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	var count int64
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO changelog_views (workspace, id, release_uid, release_name, viewer, source, viewed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			NewID(), releaseUID, releaseName, viewer, source, at); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM changelog_views
			WHERE workspace = $1 AND release_uid = $2`, releaseUID).Scan(&count)
	})
	return count, err
}

// CountViewsForRelease returns the total recorded view count for one release note.
func CountViewsForRelease(ctx context.Context, ws database.Workspace, releaseUID string) (int64, error) {
	var count int64
	err := ws.QueryRow(ctx, `SELECT COUNT(*) FROM changelog_views
		WHERE workspace = $1 AND release_uid = $2`, releaseUID).Scan(&count)
	return count, err
}

// CountViewsForWorkspace returns view counts keyed by release_uid plus the workspace total.
func CountViewsForWorkspace(ctx context.Context, ws database.Workspace) (map[string]int64, int64, error) {
	rows, err := ws.Query(ctx, `SELECT release_uid, COUNT(*) FROM changelog_views
		WHERE workspace = $1 GROUP BY release_uid`)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	byUID := map[string]int64{}
	var total int64
	for rows.Next() {
		var uid string
		var cnt int64
		if err := rows.Scan(&uid, &cnt); err != nil {
			return nil, 0, err
		}
		byUID[uid] = cnt
		total += cnt
	}
	return byUID, total, rows.Err()
}

// Subscribe idempotently subscribes an email to a product area (or AllAreas "*").
// Returns the stored subscriber and true if a new row was inserted.
func Subscribe(ctx context.Context, ws database.Workspace, email, areaRef string, active bool) (Subscriber, bool, error) {
	normEmail, err := ValidateEmail(email)
	if err != nil {
		return Subscriber{}, false, err
	}
	normArea := NormalizeAreaRef(areaRef)
	var sub Subscriber
	var created bool
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		scanErr := tx.QueryRow(ctx, `SELECT id, email, product_area_ref, active, subscribed_at
			FROM changelog_subscribers
			WHERE workspace = $1 AND email = $2 AND product_area_ref = $3`,
			normEmail, normArea).Scan(&sub.ID, &sub.Email, &sub.ProductAreaRef, &sub.Active, &sub.SubscribedAt)
		switch {
		case scanErr == nil:
			if sub.Active != active {
				if err := tx.QueryRow(ctx, `UPDATE changelog_subscribers
					SET active = $4, subscribed_at = now()
					WHERE workspace = $1 AND email = $2 AND product_area_ref = $3
					RETURNING id, email, product_area_ref, active, subscribed_at`,
					normEmail, normArea, active).Scan(&sub.ID, &sub.Email, &sub.ProductAreaRef, &sub.Active, &sub.SubscribedAt); err != nil {
					return err
				}
			}
			created = false
		case errors.Is(scanErr, sql.ErrNoRows):
			id := NewID()
			if err := tx.QueryRow(ctx, `INSERT INTO changelog_subscribers (workspace, id, email, product_area_ref, active)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (workspace, email, product_area_ref) DO UPDATE
				SET active = EXCLUDED.active
				RETURNING id, email, product_area_ref, active, subscribed_at`,
				id, normEmail, normArea, active).Scan(&sub.ID, &sub.Email, &sub.ProductAreaRef, &sub.Active, &sub.SubscribedAt); err != nil {
				return err
			}
			created = (sub.ID == id)
		default:
			return scanErr
		}
		sub.SubscribedAt = sub.SubscribedAt.UTC()
		return nil
	})
	return sub, created, err
}

// ListSubscribers returns workspace subscribers, optionally filtered by areaRef and active status.
func ListSubscribers(ctx context.Context, ws database.Workspace, areaRef string, activeOnly bool) ([]Subscriber, error) {
	areaFilter := strings.TrimSpace(areaRef)
	rows, err := ws.Query(ctx, `SELECT id, email, product_area_ref, active, subscribed_at
		FROM changelog_subscribers
		WHERE workspace = $1
		  AND ($2 = '' OR product_area_ref = $2 OR product_area_ref = '*')
		  AND ($3 = false OR active = true)
		ORDER BY subscribed_at DESC, email ASC`, areaFilter, activeOnly)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Subscriber{}
	for rows.Next() {
		var s Subscriber
		if err := rows.Scan(&s.ID, &s.Email, &s.ProductAreaRef, &s.Active, &s.SubscribedAt); err != nil {
			return nil, err
		}
		s.SubscribedAt = s.SubscribedAt.UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}

// CountSubscribersByArea returns total unique active emails, wildcard "*" active count,
// and direct active subscriber counts keyed by product_area_ref.
func CountSubscribersByArea(ctx context.Context, ws database.Workspace) (uniqueActive int64, wildcardActive int64, byArea map[string]int64, err error) {
	if err := ws.QueryRow(ctx, `SELECT COUNT(DISTINCT email) FROM changelog_subscribers
		WHERE workspace = $1 AND active = true`).Scan(&uniqueActive); err != nil {
		return 0, 0, nil, err
	}
	rows, err := ws.Query(ctx, `SELECT product_area_ref, COUNT(*) FROM changelog_subscribers
		WHERE workspace = $1 AND active = true GROUP BY product_area_ref`)
	if err != nil {
		return 0, 0, nil, err
	}
	defer func() { _ = rows.Close() }()
	byArea = map[string]int64{}
	for rows.Next() {
		var ref string
		var cnt int64
		if err := rows.Scan(&ref, &cnt); err != nil {
			return 0, 0, nil, err
		}
		if ref == AllAreas {
			wildcardActive = cnt
		} else {
			byArea[ref] = cnt
		}
	}
	return uniqueActive, wildcardActive, byArea, rows.Err()
}

// DailySeries returns a contiguous UTC daily view and reaction trend series.
func DailySeries(ctx context.Context, ws database.Workspace, now time.Time, days int) ([]DailyPoint, error) {
	if days <= 0 {
		days = 14
	}
	if days > 90 {
		days = 90
	}
	endDay := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	start := endDay.AddDate(0, 0, -(days - 1))

	viewsByDay := map[string]int64{}
	vrows, err := ws.Query(ctx, `SELECT to_char(date_trunc('day', viewed_at AT TIME ZONE 'UTC'), 'YYYY-MM-DD') AS day, COUNT(*)
		FROM changelog_views
		WHERE workspace = $1 AND viewed_at >= $2
		GROUP BY day`, start)
	if err != nil {
		return nil, err
	}
	for vrows.Next() {
		var day string
		var cnt int64
		if err := vrows.Scan(&day, &cnt); err != nil {
			_ = vrows.Close()
			return nil, err
		}
		viewsByDay[day] = cnt
	}
	if err := vrows.Close(); err != nil {
		return nil, err
	}

	reactionsByDay := map[string]int64{}
	rrows, err := ws.Query(ctx, `SELECT to_char(date_trunc('day', created_at AT TIME ZONE 'UTC'), 'YYYY-MM-DD') AS day, COUNT(*)
		FROM changelog_reactions
		WHERE workspace = $1 AND created_at >= $2
		GROUP BY day`, start)
	if err != nil {
		return nil, err
	}
	for rrows.Next() {
		var day string
		var cnt int64
		if err := rrows.Scan(&day, &cnt); err != nil {
			_ = rrows.Close()
			return nil, err
		}
		reactionsByDay[day] = cnt
	}
	if err := rrows.Close(); err != nil {
		return nil, err
	}

	return BuildDailySeries(now, days, viewsByDay, reactionsByDay), nil
}

// TopReleases returns releases ordered by total views then reactions.
func TopReleases(ctx context.Context, ws database.Workspace, actor string, limit int) ([]ReleaseEngagement, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	viewsByUID, _, err := CountViewsForWorkspace(ctx, ws)
	if err != nil {
		return nil, err
	}
	reactionsByUID, reactionTotals, _, _, err := ListReactionsForWorkspace(ctx, ws, actor)
	if err != nil {
		return nil, err
	}

	names := map[string]string{}
	rows, err := ws.Query(ctx, `SELECT release_uid, release_name FROM changelog_views WHERE workspace = $1
		UNION
		SELECT release_uid, release_name FROM changelog_reactions WHERE workspace = $1`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid, name string
		if err := rows.Scan(&uid, &name); err != nil {
			_ = rows.Close()
			return nil, err
		}
		names[uid] = name
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	items := make([]ReleaseEngagement, 0, len(names))
	for uid, name := range names {
		v := viewsByUID[uid]
		rc := reactionTotals[uid]
		rx := reactionsByUID[uid]
		if rx == nil {
			rx = emptyReactions()
		}
		items = append(items, ReleaseEngagement{
			ReleaseUID:     uid,
			ReleaseName:    name,
			ViewCount:      v,
			ReactionCount:  rc,
			EngagementRate: EngagementRate(v, rc),
			Reactions:      rx,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ViewCount != items[j].ViewCount {
			return items[i].ViewCount > items[j].ViewCount
		}
		if items[i].ReactionCount != items[j].ReactionCount {
			return items[i].ReactionCount > items[j].ReactionCount
		}
		return items[i].ReleaseName < items[j].ReleaseName
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// DeleteReleaseRows removes all reactions and views belonging to releaseUID
// inside one transaction. Called by ReleaseNoteReconciler before releasing
// its finalizer.
func DeleteReleaseRows(ctx context.Context, ws database.Workspace, releaseUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM changelog_reactions WHERE workspace = $1 AND release_uid = $2`, releaseUID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM changelog_views WHERE workspace = $1 AND release_uid = $2`, releaseUID); err != nil {
			return err
		}
		return nil
	})
}
