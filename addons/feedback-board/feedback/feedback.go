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

// Package feedback implements validation, ARR-weighted priority scoring,
// leaderboard/roadmap projection, and workspace-scoped Postgres storage for
// the feedback-board add-on.
package feedback

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

var validStatuses = map[string]bool{
	feedbackv1alpha1.StatusUnderReview: true,
	feedbackv1alpha1.StatusPlanned:     true,
	feedbackv1alpha1.StatusInProgress:  true,
	feedbackv1alpha1.StatusShipped:     true,
	feedbackv1alpha1.StatusClosed:      true,
}

var validChangelogCategories = map[string]bool{
	feedbackv1alpha1.ChangelogCategoryFeature:     true,
	feedbackv1alpha1.ChangelogCategoryImprovement: true,
	feedbackv1alpha1.ChangelogCategoryFix:         true,
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// Vote represents one deduplicated customer or user vote on a FeatureRequest.
type Vote struct {
	RequestUID  string    `json:"requestUID"`
	RequestName string    `json:"requestName"`
	VoterID     string    `json:"voterId"`
	VoterEmail  string    `json:"voterEmail,omitempty"`
	AccountName string    `json:"accountName,omitempty"`
	ARRCents    int64     `json:"arrCents"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Comment represents one threaded comment on a FeatureRequest.
type Comment struct {
	ID          string    `json:"id"`
	RequestUID  string    `json:"requestUID"`
	RequestName string    `json:"requestName"`
	Author      string    `json:"author"`
	IsOfficial  bool      `json:"isOfficial"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"createdAt"`
}

// RequestStats holds aggregated Postgres counts and ARR for one FeatureRequest UID.
type RequestStats struct {
	VoteCount      int   `json:"voteCount"`
	CommentCount   int   `json:"commentCount"`
	ImpactARRCents int64 `json:"impactARRCents"`
}

// BoardStats holds aggregated counts for a FeedbackBoard.
type BoardStats struct {
	RequestCount     int   `json:"requestCount"`
	TotalVotes       int   `json:"totalVotes"`
	TotalImpactCents int64 `json:"totalImpactCents"`
}

// RequestSummary is the enriched FeatureRequest projection returned by
// /leaderboard and /roadmap endpoints and MCP tools.
type RequestSummary struct {
	Name          string   `json:"name"`
	UID           string   `json:"uid"`
	BoardRef      string   `json:"boardRef"`
	Title         string   `json:"title"`
	Description   string   `json:"description,omitempty"`
	Status        string   `json:"status"`
	Category      string   `json:"category,omitempty"`
	TargetQuarter string   `json:"targetQuarter,omitempty"`
	AuthorName    string   `json:"authorName,omitempty"`
	AuthorEmail   string   `json:"authorEmail,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	VoteCount     int      `json:"voteCount"`
	CommentCount  int      `json:"commentCount"`
	ImpactARRCents int64   `json:"impactARRCents"`
	PriorityScore string   `json:"priorityScore"`
	PriorityValue float64  `json:"priorityValue"`
	CreatedAt     string   `json:"createdAt,omitempty"`
}

// LeaderboardFilter filters and orders leaderboard entries.
type LeaderboardFilter struct {
	Board  string
	Status string
	Sort   string
	Query  string
	Limit  int
}

// CategoryImpact summarizes vote, request, and ARR demand for one category or status bucket.
type CategoryImpact struct {
	Key            string `json:"key"`
	RequestCount   int    `json:"requestCount"`
	VoteCount      int    `json:"voteCount"`
	ImpactARRCents int64  `json:"impactARRCents"`
}

// LeaderboardSummary holds top-level KPI aggregates across the leaderboard.
type LeaderboardSummary struct {
	TotalRequests    int              `json:"totalRequests"`
	TotalVotes       int              `json:"totalVotes"`
	TotalImpactCents int64            `json:"totalImpactCents"`
	ShippedCount     int              `json:"shippedCount"`
	ByCategory       []CategoryImpact `json:"byCategory,omitempty"`
	ByStatus         []CategoryImpact `json:"byStatus,omitempty"`
}

// RoadmapColumns groups active roadmap FeatureRequests into Kanban columns.
type RoadmapColumns struct {
	Planned    []RequestSummary `json:"planned"`
	InProgress []RequestSummary `json:"inProgress"`
	Shipped    []RequestSummary `json:"shipped"`
}

// ChangelogItem is a serialized ChangelogEntry returned by /roadmap.
type ChangelogItem struct {
	Name           string   `json:"name"`
	Title          string   `json:"title"`
	Summary        string   `json:"summary,omitempty"`
	Category       string   `json:"category"`
	PublishedAt    string   `json:"publishedAt,omitempty"`
	LinkedRequests []string `json:"linkedRequests,omitempty"`
}

// RoadmapResponse is returned by GET /roadmap and get_roadmap_summary.
type RoadmapResponse struct {
	Columns   RoadmapColumns  `json:"columns"`
	Changelog []ChangelogItem `json:"changelog"`
}

// ValidateStatus ensures status is one of the allowed lifecycle states.
func ValidateStatus(status string) error {
	if !validStatuses[status] {
		return fmt.Errorf("invalid status %q: must be one of under-review, planned, in-progress, shipped, closed", status)
	}
	return nil
}

// ValidateChangelogCategory ensures category is feature, improvement, or fix.
func ValidateChangelogCategory(category string) error {
	if !validChangelogCategories[category] {
		return fmt.Errorf("invalid changelog category %q: must be one of feature, improvement, fix", category)
	}
	return nil
}

// NormalizeStatus returns a valid status, defaulting empty values to under-review.
func NormalizeStatus(status string) string {
	s := strings.TrimSpace(status)
	if s == "" {
		return feedbackv1alpha1.StatusUnderReview
	}
	return s
}

// NormalizeChangelogCategory defaults empty category to feature.
func NormalizeChangelogCategory(category string) string {
	c := strings.TrimSpace(category)
	if c == "" {
		return feedbackv1alpha1.ChangelogCategoryFeature
	}
	return c
}

// SanitizeSlug converts arbitrary text to a valid DNS-label slug.
func SanitizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugChars.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 63 {
		s = strings.Trim(s[:63], "-")
	}
	return s
}

// PriorityScore calculates the ARR-weighted prioritization score:
//
//	votes * 10 + sqrt(impactARRCents / 100000) * 5
func PriorityScore(votes int, impactARRCents int64) float64 {
	if votes < 0 {
		votes = 0
	}
	if impactARRCents < 0 {
		impactARRCents = 0
	}
	score := float64(votes)*10 + math.Sqrt(float64(impactARRCents)/100000.0)*5.0
	return math.Round(score*10) / 10
}

// FormatPriorityScore formats PriorityScore cleanly to one decimal place.
func FormatPriorityScore(votes int, impactARRCents int64) string {
	return fmt.Sprintf("%.1f", PriorityScore(votes, impactARRCents))
}

// ValidateVoteInput validates vote fields prior to database persistence.
func ValidateVoteInput(v Vote) error {
	if strings.TrimSpace(v.RequestUID) == "" {
		return errors.New("requestUID is required")
	}
	if strings.TrimSpace(v.VoterID) == "" {
		return errors.New("voterId is required")
	}
	if v.ARRCents < 0 {
		return errors.New("arrCents must be greater than or equal to zero")
	}
	return nil
}

// ValidateCommentInput validates comment fields prior to database persistence.
func ValidateCommentInput(c Comment) error {
	if strings.TrimSpace(c.RequestUID) == "" {
		return errors.New("requestUID is required")
	}
	if strings.TrimSpace(c.Author) == "" {
		return errors.New("author is required")
	}
	if strings.TrimSpace(c.Body) == "" {
		return errors.New("comment body is required")
	}
	if len(c.Body) > 4000 {
		return errors.New("comment body must be 4000 characters or fewer")
	}
	return nil
}

// SummarizeRequest builds a RequestSummary combining a FeatureRequest CR and its DB stats.
func SummarizeRequest(req feedbackv1alpha1.FeatureRequest, st RequestStats) RequestSummary {
	status := NormalizeStatus(req.Spec.Status)
	pv := PriorityScore(st.VoteCount, st.ImpactARRCents)
	created := ""
	if !req.CreationTimestamp.IsZero() {
		created = req.CreationTimestamp.UTC().Format(time.RFC3339)
	}
	tags := append([]string(nil), req.Spec.Tags...)
	return RequestSummary{
		Name:           req.Name,
		UID:            string(req.UID),
		BoardRef:       req.Spec.BoardRef,
		Title:          req.Spec.Title,
		Description:    req.Spec.Description,
		Status:         status,
		Category:       req.Spec.Category,
		TargetQuarter:  req.Spec.TargetQuarter,
		AuthorName:     req.Spec.AuthorName,
		AuthorEmail:    req.Spec.AuthorEmail,
		Tags:           tags,
		VoteCount:      st.VoteCount,
		CommentCount:   st.CommentCount,
		ImpactARRCents: st.ImpactARRCents,
		PriorityScore:  FormatPriorityScore(st.VoteCount, st.ImpactARRCents),
		PriorityValue:  pv,
		CreatedAt:      created,
	}
}

// ComputeBoardStats aggregates request, vote, and ARR totals for a named board.
func ComputeBoardStats(boardName string, requests []feedbackv1alpha1.FeatureRequest, stats map[string]RequestStats) BoardStats {
	var out BoardStats
	for _, req := range requests {
		if req.Spec.BoardRef != boardName {
			continue
		}
		st := stats[string(req.UID)]
		out.RequestCount++
		out.TotalVotes += st.VoteCount
		out.TotalImpactCents += st.ImpactARRCents
	}
	return out
}

// BuildLeaderboard filters, enriches, and sorts FeatureRequests according to f.
func BuildLeaderboard(requests []feedbackv1alpha1.FeatureRequest, stats map[string]RequestStats, f LeaderboardFilter) ([]RequestSummary, LeaderboardSummary) {
	board := strings.TrimSpace(f.Board)
	status := strings.TrimSpace(f.Status)
	q := strings.ToLower(strings.TrimSpace(f.Query))

	var summary LeaderboardSummary
	items := make([]RequestSummary, 0, len(requests))
	catMap := map[string]*CategoryImpact{}
	statusMap := map[string]*CategoryImpact{}

	for _, req := range requests {
		st := stats[string(req.UID)]
		normStatus := NormalizeStatus(req.Spec.Status)
		summary.TotalRequests++
		summary.TotalVotes += st.VoteCount
		summary.TotalImpactCents += st.ImpactARRCents
		if normStatus == feedbackv1alpha1.StatusShipped {
			summary.ShippedCount++
		}

		catKey := strings.ToLower(strings.TrimSpace(req.Spec.Category))
		if catKey == "" {
			catKey = "general"
		}
		ci := catMap[catKey]
		if ci == nil {
			ci = &CategoryImpact{Key: catKey}
			catMap[catKey] = ci
		}
		ci.RequestCount++
		ci.VoteCount += st.VoteCount
		ci.ImpactARRCents += st.ImpactARRCents

		si := statusMap[normStatus]
		if si == nil {
			si = &CategoryImpact{Key: normStatus}
			statusMap[normStatus] = si
		}
		si.RequestCount++
		si.VoteCount += st.VoteCount
		si.ImpactARRCents += st.ImpactARRCents

		if board != "" && req.Spec.BoardRef != board {
			continue
		}
		if status != "" && normStatus != status {
			continue
		}
		if q != "" && !matchesQuery(req, q) {
			continue
		}
		items = append(items, SummarizeRequest(req, st))
	}

	summary.ByCategory = make([]CategoryImpact, 0, len(catMap))
	for _, v := range catMap {
		summary.ByCategory = append(summary.ByCategory, *v)
	}
	sort.Slice(summary.ByCategory, func(i, j int) bool {
		if summary.ByCategory[i].ImpactARRCents != summary.ByCategory[j].ImpactARRCents {
			return summary.ByCategory[i].ImpactARRCents > summary.ByCategory[j].ImpactARRCents
		}
		return summary.ByCategory[i].Key < summary.ByCategory[j].Key
	})

	statusOrder := map[string]int{
		feedbackv1alpha1.StatusUnderReview: 0,
		feedbackv1alpha1.StatusPlanned:     1,
		feedbackv1alpha1.StatusInProgress:  2,
		feedbackv1alpha1.StatusShipped:     3,
		feedbackv1alpha1.StatusClosed:      4,
	}
	summary.ByStatus = make([]CategoryImpact, 0, len(statusMap))
	for _, v := range statusMap {
		summary.ByStatus = append(summary.ByStatus, *v)
	}
	sort.Slice(summary.ByStatus, func(i, j int) bool {
		return statusOrder[summary.ByStatus[i].Key] < statusOrder[summary.ByStatus[j].Key]
	})

	sortKey := strings.ToLower(strings.TrimSpace(f.Sort))
	if sortKey == "" {
		sortKey = "priority"
	}
	sort.Slice(items, func(i, j int) bool {
		switch sortKey {
		case "votes":
			if items[i].VoteCount != items[j].VoteCount {
				return items[i].VoteCount > items[j].VoteCount
			}
		case "impact":
			if items[i].ImpactARRCents != items[j].ImpactARRCents {
				return items[i].ImpactARRCents > items[j].ImpactARRCents
			}
		case "newest":
			if items[i].CreatedAt != items[j].CreatedAt {
				return items[i].CreatedAt > items[j].CreatedAt
			}
		default: // priority
			if items[i].PriorityValue != items[j].PriorityValue {
				return items[i].PriorityValue > items[j].PriorityValue
			}
		}
		if items[i].PriorityValue != items[j].PriorityValue {
			return items[i].PriorityValue > items[j].PriorityValue
		}
		return items[i].Name < items[j].Name
	})

	if f.Limit > 0 && len(items) > f.Limit {
		items = items[:f.Limit]
	}
	return items, summary
}

func matchesQuery(req feedbackv1alpha1.FeatureRequest, q string) bool {
	if strings.Contains(strings.ToLower(req.Name), q) ||
		strings.Contains(strings.ToLower(req.Spec.Title), q) ||
		strings.Contains(strings.ToLower(req.Spec.Description), q) ||
		strings.Contains(strings.ToLower(req.Spec.Category), q) ||
		strings.Contains(strings.ToLower(req.Spec.BoardRef), q) {
		return true
	}
	for _, tag := range req.Spec.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

// BuildRoadmap groups FeatureRequests into Planned, In Progress, and Shipped
// columns (each sorted by priority score desc) and orders ChangelogEntries newest first.
func BuildRoadmap(requests []feedbackv1alpha1.FeatureRequest, stats map[string]RequestStats, entries []feedbackv1alpha1.ChangelogEntry) RoadmapResponse {
	resp := RoadmapResponse{
		Columns: RoadmapColumns{
			Planned:    []RequestSummary{},
			InProgress: []RequestSummary{},
			Shipped:    []RequestSummary{},
		},
		Changelog: make([]ChangelogItem, 0, len(entries)),
	}

	for _, req := range requests {
		sum := SummarizeRequest(req, stats[string(req.UID)])
		switch sum.Status {
		case feedbackv1alpha1.StatusPlanned:
			resp.Columns.Planned = append(resp.Columns.Planned, sum)
		case feedbackv1alpha1.StatusInProgress:
			resp.Columns.InProgress = append(resp.Columns.InProgress, sum)
		case feedbackv1alpha1.StatusShipped:
			resp.Columns.Shipped = append(resp.Columns.Shipped, sum)
		}
	}

	sortByPriority := func(list []RequestSummary) {
		sort.Slice(list, func(i, j int) bool {
			if list[i].PriorityValue != list[j].PriorityValue {
				return list[i].PriorityValue > list[j].PriorityValue
			}
			return list[i].Name < list[j].Name
		})
	}
	sortByPriority(resp.Columns.Planned)
	sortByPriority(resp.Columns.InProgress)
	sortByPriority(resp.Columns.Shipped)

	for _, e := range entries {
		pub := ""
		if e.Spec.PublishedAt != nil && !e.Spec.PublishedAt.IsZero() {
			pub = e.Spec.PublishedAt.UTC().Format(time.RFC3339)
		} else if !e.CreationTimestamp.IsZero() {
			pub = e.CreationTimestamp.UTC().Format(time.RFC3339)
		}
		resp.Changelog = append(resp.Changelog, ChangelogItem{
			Name:           e.Name,
			Title:          e.Spec.Title,
			Summary:        e.Spec.Summary,
			Category:       NormalizeChangelogCategory(e.Spec.Category),
			PublishedAt:    pub,
			LinkedRequests: append([]string(nil), e.Spec.LinkedRequests...),
		})
	}
	sort.Slice(resp.Changelog, func(i, j int) bool {
		if resp.Changelog[i].PublishedAt != resp.Changelog[j].PublishedAt {
			return resp.Changelog[i].PublishedAt > resp.Changelog[j].PublishedAt
		}
		return resp.Changelog[i].Name < resp.Changelog[j].Name
	})

	return resp
}

// UpsertVote records or updates a deduplicated vote for (workspace, request_uid, voter_id).
func UpsertVote(ctx context.Context, ws database.Workspace, v Vote) error {
	if err := ValidateVoteInput(v); err != nil {
		return err
	}
	created := v.CreatedAt.UTC()
	if created.IsZero() {
		created = time.Now().UTC()
	}
	_, err := ws.Exec(ctx, `INSERT INTO feedback_votes (
			workspace, request_uid, request_name, voter_id, voter_email, account_name, arr_cents, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (workspace, request_uid, voter_id) DO UPDATE SET
			request_name = EXCLUDED.request_name,
			voter_email = EXCLUDED.voter_email,
			account_name = EXCLUDED.account_name,
			arr_cents = EXCLUDED.arr_cents`,
		v.RequestUID, v.RequestName, v.VoterID, v.VoterEmail, v.AccountName, v.ARRCents, created)
	return err
}

// DeleteVote removes one voter's vote from a FeatureRequest. Returns true if a row was deleted.
func DeleteVote(ctx context.Context, ws database.Workspace, requestUID, voterID string) (bool, error) {
	if strings.TrimSpace(requestUID) == "" || strings.TrimSpace(voterID) == "" {
		return false, errors.New("requestUID and voterId are required")
	}
	res, err := ws.Exec(ctx, `DELETE FROM feedback_votes WHERE workspace = $1 AND request_uid = $2 AND voter_id = $3`, requestUID, voterID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListVotes lists votes for a FeatureRequest by UID and/or name, highest ARR then newest first.
func ListVotes(ctx context.Context, ws database.Workspace, requestUID, requestName string) ([]Vote, error) {
	rows, err := ws.Query(ctx, `SELECT request_uid, request_name, voter_id, voter_email, account_name, arr_cents, created_at
		FROM feedback_votes
		WHERE workspace = $1
		  AND ($2 = '' OR request_uid = $2)
		  AND ($3 = '' OR request_name = $3)
		ORDER BY arr_cents DESC, created_at DESC`, requestUID, requestName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Vote{}
	for rows.Next() {
		var v Vote
		if err := rows.Scan(&v.RequestUID, &v.RequestName, &v.VoterID, &v.VoterEmail, &v.AccountName, &v.ARRCents, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.CreatedAt = v.CreatedAt.UTC()
		out = append(out, v)
	}
	return out, rows.Err()
}

// AddComment inserts a new threaded comment for a FeatureRequest.
func AddComment(ctx context.Context, ws database.Workspace, c Comment) (Comment, error) {
	if err := ValidateCommentInput(c); err != nil {
		return Comment{}, err
	}
	if strings.TrimSpace(c.ID) == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return Comment{}, err
		}
		c.ID = hex.EncodeToString(b)
	}
	c.CreatedAt = c.CreatedAt.UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	_, err := ws.Exec(ctx, `INSERT INTO feedback_comments (
			workspace, request_uid, request_name, id, author, is_official, body, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		c.RequestUID, c.RequestName, c.ID, c.Author, c.IsOfficial, c.Body, c.CreatedAt)
	if err != nil {
		return Comment{}, err
	}
	return c, nil
}

// ListComments lists comments for a FeatureRequest by UID and/or name, oldest first.
func ListComments(ctx context.Context, ws database.Workspace, requestUID, requestName string) ([]Comment, error) {
	rows, err := ws.Query(ctx, `SELECT id, request_uid, request_name, author, is_official, body, created_at
		FROM feedback_comments
		WHERE workspace = $1
		  AND ($2 = '' OR request_uid = $2)
		  AND ($3 = '' OR request_name = $3)
		ORDER BY created_at ASC, id ASC`, requestUID, requestName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Comment{}
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.ID, &c.RequestUID, &c.RequestName, &c.Author, &c.IsOfficial, &c.Body, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.CreatedAt = c.CreatedAt.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteRequestData removes all votes and comments belonging to a FeatureRequest UID.
// Called by the FeatureRequest finalizer before releasing the deleted object.
func DeleteRequestData(ctx context.Context, ws database.Workspace, requestUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM feedback_votes WHERE workspace = $1 AND request_uid = $2`, requestUID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM feedback_comments WHERE workspace = $1 AND request_uid = $2`, requestUID); err != nil {
			return err
		}
		return nil
	})
}

// StatsByRequest returns aggregated vote, comment, and ARR stats keyed by request_uid.
func StatsByRequest(ctx context.Context, ws database.Workspace) (map[string]RequestStats, error) {
	out := map[string]RequestStats{}
	vRows, err := ws.Query(ctx, `SELECT request_uid, count(*), COALESCE(sum(arr_cents), 0)
		FROM feedback_votes
		WHERE workspace = $1
		GROUP BY request_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = vRows.Close() }()
	for vRows.Next() {
		var uid string
		var count int
		var arr int64
		if err := vRows.Scan(&uid, &count, &arr); err != nil {
			return nil, err
		}
		st := out[uid]
		st.VoteCount = count
		st.ImpactARRCents = arr
		out[uid] = st
	}
	if err := vRows.Err(); err != nil {
		return nil, err
	}

	cRows, err := ws.Query(ctx, `SELECT request_uid, count(*)
		FROM feedback_comments
		WHERE workspace = $1
		GROUP BY request_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cRows.Close() }()
	for cRows.Next() {
		var uid string
		var count int
		if err := cRows.Scan(&uid, &count); err != nil {
			return nil, err
		}
		st := out[uid]
		st.CommentCount = count
		out[uid] = st
	}
	if err := cRows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// StatsForRequest returns aggregated vote, comment, and ARR stats for one request UID.
func StatsForRequest(ctx context.Context, ws database.Workspace, requestUID string) (RequestStats, error) {
	var st RequestStats
	if err := ws.QueryRow(ctx, `SELECT count(*), COALESCE(sum(arr_cents), 0)
		FROM feedback_votes
		WHERE workspace = $1 AND request_uid = $2`, requestUID).Scan(&st.VoteCount, &st.ImpactARRCents); err != nil {
		return RequestStats{}, err
	}
	if err := ws.QueryRow(ctx, `SELECT count(*)
		FROM feedback_comments
		WHERE workspace = $1 AND request_uid = $2`, requestUID).Scan(&st.CommentCount); err != nil {
		return RequestStats{}, err
	}
	return st, nil
}
