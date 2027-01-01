/*
Copyright 2026 The Railgrid Contrib Authors.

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

// Package wiki implements the domain logic and workspace-scoped PostgreSQL
// persistence for the wiki add-on: immutable revisions, full-text search,
// view analytics, backlink extraction, cycle-safe hierarchy trees, reading
// time estimation, and line-level revision diffs.
package wiki

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ErrNotFound is returned when a requested revision does not exist.
var ErrNotFound = errors.New("revision not found")

// Valid view sources matching the CHECK constraint in 0001_create_wiki.sql.
const (
	SourceConsole = "console"
	SourceSearch  = "search"
	SourceMCP     = "mcp"
)

// Revision represents an immutable snapshot of a DocPage.
type Revision struct {
	ID           string    `json:"id"`
	PageUID      string    `json:"pageUID"`
	PageName     string    `json:"pageName"`
	SpaceRef     string    `json:"spaceRef"`
	Version      int       `json:"version"`
	Title        string    `json:"title"`
	BodyMarkdown string    `json:"bodyMarkdown"`
	Summary      string    `json:"summary"`
	ChangeNote   string    `json:"changeNote"`
	Editor       string    `json:"editor"`
	CreatedAt    time.Time `json:"createdAt"`
}

// CreateRevisionInput provides the payload for appending a new immutable revision.
type CreateRevisionInput struct {
	PageUID      string
	PageName     string
	SpaceRef     string
	Title        string
	BodyMarkdown string
	Summary      string
	ChangeNote   string
	Editor       string
}

// SearchHit represents a single full-text search match over the latest
// revision of each page.
type SearchHit struct {
	PageUID    string    `json:"pageUID"`
	PageName   string    `json:"pageName"`
	SpaceRef   string    `json:"spaceRef"`
	Version    int       `json:"version"`
	Title      string    `json:"title"`
	Summary    string    `json:"summary"`
	Snippet    string    `json:"snippet"`
	Editor     string    `json:"editor"`
	Rank       float64   `json:"rank"`
	CreatedAt  time.Time `json:"createdAt"`
	ReadingMin int       `json:"readingMinutes"`
}

// PageView records a single view event for a DocPage.
type PageView struct {
	ID       string    `json:"id"`
	PageUID  string    `json:"pageUID"`
	PageName string    `json:"pageName"`
	Viewer   string    `json:"viewer"`
	Source   string    `json:"source"`
	ViewedAt time.Time `json:"viewedAt"`
}

// PageStats summarizes a page's persisted revision and view metrics.
type PageStats struct {
	RevisionCount  int32      `json:"revisionCount"`
	CurrentVersion int32      `json:"currentVersion"`
	ViewCount      int64      `json:"viewCount"`
	LastEditedBy   string     `json:"lastEditedBy,omitempty"`
	LastEditedAt   *time.Time `json:"lastEditedAt,omitempty"`
}

// WorkspaceStats summarizes revision and view metrics across a workspace.
type WorkspaceStats struct {
	TotalRevisions  int64            `json:"totalRevisions"`
	TotalViews      int64            `json:"totalViews"`
	ViewsByPageUID  map[string]int64 `json:"viewsByPageUID"`
	RecentRevisions []Revision       `json:"recentRevisions"`
}

// DiffLine describes a single line in a revision diff.
type DiffLine struct {
	Kind string `json:"kind"` // "equal", "added", "removed"
	Text string `json:"text"`
}

// RevisionDiff summarizes line-by-line differences between two revisions.
type RevisionDiff struct {
	FromVersion int        `json:"fromVersion"`
	ToVersion   int        `json:"toVersion"`
	Added       int        `json:"added"`
	Removed     int        `json:"removed"`
	Unchanged   int        `json:"unchanged"`
	Truncated   bool       `json:"truncated,omitempty"`
	Lines       []DiffLine `json:"lines"`
}

// TreeInput represents minimal metadata needed to build a page hierarchy tree.
type TreeInput struct {
	Name          string `json:"name"`
	Title         string `json:"title"`
	SpaceRef      string `json:"spaceRef"`
	ParentPageRef string `json:"parentPageRef,omitempty"`
	State         string `json:"state,omitempty"`
	Pinned        bool   `json:"pinned,omitempty"`
}

// TreeNode is a node in a cycle-safe space page hierarchy.
type TreeNode struct {
	Name          string      `json:"name"`
	Title         string      `json:"title"`
	SpaceRef      string      `json:"spaceRef"`
	ParentPageRef string      `json:"parentPageRef,omitempty"`
	State         string      `json:"state,omitempty"`
	Pinned        bool        `json:"pinned,omitempty"`
	Children      []*TreeNode `json:"children"`
}

var wikiLinkRe = regexp.MustCompile(`\[\[([^\]|]+)(?:\|[^\]]+)?\]\]`)
var slugNonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)

// newID generates a compact random hex identifier without external dependencies.
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// NormalizeSource coerces a view source string to one of the valid enum values.
func NormalizeSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case SourceSearch:
		return SourceSearch
	case SourceMCP:
		return SourceMCP
	default:
		return SourceConsole
	}
}

// Slugify converts arbitrary text into a DNS-label-compatible page slug.
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugNonAlnumRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 63 {
		s = strings.TrimRight(s[:63], "-")
	}
	return s
}

// EstimateReadingMinutes estimates reading duration at 200 words per minute.
// Empty content returns 0; non-empty content returns at least 1 minute.
func EstimateReadingMinutes(markdown string) int {
	trimmed := strings.TrimSpace(markdown)
	if trimmed == "" {
		return 0
	}
	words := len(strings.Fields(trimmed))
	if words == 0 {
		return 0
	}
	mins := int(math.Ceil(float64(words) / 200.0))
	if mins < 1 {
		return 1
	}
	return mins
}

// ExtractLinks finds unique [[page-name]] or [[page-name|label]] references in
// Markdown text, preserving first-seen order.
func ExtractLinks(markdown string) []string {
	matches := wikiLinkRe.FindAllStringSubmatch(markdown, -1)
	if len(matches) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		target := strings.TrimSpace(m[1])
		if target == "" {
			continue
		}
		key := strings.ToLower(target)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, target)
	}
	return out
}

// BuildTree constructs a cycle-safe page hierarchy from flat page records.
// Pages with missing parents or participating in parent cycles are safely
// promoted to root nodes so no page is ever dropped or looped infinitely.
func BuildTree(pages []TreeInput) []*TreeNode {
	nodes := make(map[string]*TreeNode, len(pages))
	order := make([]string, 0, len(pages))
	for _, p := range pages {
		if p.Name == "" || nodes[p.Name] != nil {
			continue
		}
		nodes[p.Name] = &TreeNode{
			Name:          p.Name,
			Title:         p.Title,
			SpaceRef:      p.SpaceRef,
			ParentPageRef: p.ParentPageRef,
			State:         p.State,
			Pinned:        p.Pinned,
			Children:      []*TreeNode{},
		}
		order = append(order, p.Name)
	}

	// Detect nodes that are part of a cycle by walking upward.
	inCycle := make(map[string]bool)
	for _, name := range order {
		visited := map[string]bool{}
		curr := name
		for curr != "" {
			if visited[curr] {
				// Mark every node on this loop as cyclic.
				loopNode := curr
				for !inCycle[loopNode] {
					inCycle[loopNode] = true
					parent := ""
					if n := nodes[loopNode]; n != nil {
						parent = n.ParentPageRef
					}
					loopNode = parent
				}
				break
			}
			visited[curr] = true
			n := nodes[curr]
			if n == nil || n.ParentPageRef == "" || nodes[n.ParentPageRef] == nil || n.ParentPageRef == curr {
				break
			}
			curr = n.ParentPageRef
		}
	}

	roots := make([]*TreeNode, 0)
	for _, name := range order {
		n := nodes[name]
		parentName := n.ParentPageRef
		if parentName == "" || parentName == name || nodes[parentName] == nil || (inCycle[name] && inCycle[parentName]) {
			roots = append(roots, n)
			continue
		}
		nodes[parentName].Children = append(nodes[parentName].Children, n)
	}
	return roots
}

// DiffLines computes a line-level diff between oldText and newText using LCS.
// Inputs whose product exceeds 160,000 cells fall back to a bounded prefix/suffix
// diff so memory and CPU stay predictable.
func DiffLines(fromVersion, toVersion int, oldText, newText string) RevisionDiff {
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)
	res := RevisionDiff{
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Lines:       []DiffLine{},
	}

	n, m := len(oldLines), len(newLines)
	if n == 0 && m == 0 {
		return res
	}

	// Trim common prefix and suffix first to shrink the DP table.
	prefix := 0
	for prefix < n && prefix < m && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < (n-prefix) && suffix < (m-prefix) && oldLines[n-1-suffix] == newLines[m-1-suffix] {
		suffix++
	}

	for i := 0; i < prefix; i++ {
		res.Lines = append(res.Lines, DiffLine{Kind: "equal", Text: oldLines[i]})
		res.Unchanged++
	}

	midOld := oldLines[prefix : n-suffix]
	midNew := newLines[prefix : m-suffix]

	if len(midOld)*len(midNew) > 160_000 {
		res.Truncated = true
		for _, line := range midOld {
			res.Lines = append(res.Lines, DiffLine{Kind: "removed", Text: line})
			res.Removed++
		}
		for _, line := range midNew {
			res.Lines = append(res.Lines, DiffLine{Kind: "added", Text: line})
			res.Added++
		}
	} else {
		rows := len(midOld)
		cols := len(midNew)
		dp := make([][]int, rows+1)
		for i := range dp {
			dp[i] = make([]int, cols+1)
		}
		for i := rows - 1; i >= 0; i-- {
			for j := cols - 1; j >= 0; j-- {
				if midOld[i] == midNew[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < rows && j < cols {
			if midOld[i] == midNew[j] {
				res.Lines = append(res.Lines, DiffLine{Kind: "equal", Text: midOld[i]})
				res.Unchanged++
				i++
				j++
			} else if dp[i+1][j] >= dp[i][j+1] {
				res.Lines = append(res.Lines, DiffLine{Kind: "removed", Text: midOld[i]})
				res.Removed++
				i++
			} else {
				res.Lines = append(res.Lines, DiffLine{Kind: "added", Text: midNew[j]})
				res.Added++
				j++
			}
		}
		for ; i < rows; i++ {
			res.Lines = append(res.Lines, DiffLine{Kind: "removed", Text: midOld[i]})
			res.Removed++
		}
		for ; j < cols; j++ {
			res.Lines = append(res.Lines, DiffLine{Kind: "added", Text: midNew[j]})
			res.Added++
		}
	}

	for i := n - suffix; i < n; i++ {
		res.Lines = append(res.Lines, DiffLine{Kind: "equal", Text: oldLines[i]})
		res.Unchanged++
	}
	return res
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(s, "\n")
}

// CreateRevision appends a new immutable revision for (workspace, page_uid),
// auto-incrementing version safely under a transaction-scoped advisory lock.
func CreateRevision(ctx context.Context, ws database.Workspace, in CreateRevisionInput) (*Revision, error) {
	if strings.TrimSpace(in.PageUID) == "" {
		return nil, errors.New("pageUID is required")
	}
	if strings.TrimSpace(in.PageName) == "" {
		return nil, errors.New("pageName is required")
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	var out Revision
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		return insertRevisionTx(ctx, tx, id, in, &out)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func insertRevisionTx(ctx context.Context, tx *database.Tx, id string, in CreateRevisionInput, out *Revision) error {
	// Acquire a per-(workspace, page_uid) transaction-scoped advisory lock so
	// concurrent revision writes serialize cleanly without version collisions.
	var lockStub int64
	if err := tx.QueryRow(ctx, `SELECT 0::bigint FROM (SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))) AS _l`, in.PageUID).Scan(&lockStub); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("acquiring revision lock: %w", err)
	}
	var nextVersion int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM wiki_revisions WHERE workspace = $1 AND page_uid = $2`, in.PageUID).Scan(&nextVersion); err != nil {
		return fmt.Errorf("computing next revision version: %w", err)
	}
	err := tx.QueryRow(ctx, `INSERT INTO wiki_revisions
		(workspace, id, page_uid, page_name, space_ref, version, title, body_markdown, summary, change_note, editor)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, page_uid, page_name, space_ref, version, title, body_markdown, summary, change_note, editor, created_at`,
		id, in.PageUID, in.PageName, in.SpaceRef, nextVersion, in.Title, in.BodyMarkdown, in.Summary, in.ChangeNote, in.Editor,
	).Scan(
		&out.ID, &out.PageUID, &out.PageName, &out.SpaceRef, &out.Version,
		&out.Title, &out.BodyMarkdown, &out.Summary, &out.ChangeNote, &out.Editor, &out.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("inserting revision: %w", err)
	}
	out.CreatedAt = out.CreatedAt.UTC()
	return nil
}

// RevertToRevision creates a NEW immutable revision whose content copies the
// specified target version. History is never overwritten or deleted.
func RevertToRevision(ctx context.Context, ws database.Workspace, pageUID, pageName, spaceRef string, targetVersion int, editor string) (*Revision, error) {
	if targetVersion <= 0 {
		return nil, errors.New("version must be positive")
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	var out Revision
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		var target Revision
		err := tx.QueryRow(ctx, `SELECT title, body_markdown, summary, space_ref
			FROM wiki_revisions
			WHERE workspace = $1 AND page_uid = $2 AND version = $3`,
			pageUID, targetVersion,
		).Scan(&target.Title, &target.BodyMarkdown, &target.Summary, &target.SpaceRef)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: v%d", ErrNotFound, targetVersion)
		}
		if err != nil {
			return err
		}
		if spaceRef == "" {
			spaceRef = target.SpaceRef
		}
		return insertRevisionTx(ctx, tx, id, CreateRevisionInput{
			PageUID:      pageUID,
			PageName:     pageName,
			SpaceRef:     spaceRef,
			Title:        target.Title,
			BodyMarkdown: target.BodyMarkdown,
			Summary:      target.Summary,
			ChangeNote:   fmt.Sprintf("Restored from v%d", targetVersion),
			Editor:       editor,
		}, &out)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListRevisions returns a page's immutable revisions ordered newest first.
func ListRevisions(ctx context.Context, ws database.Workspace, pageUID string, limit int) ([]Revision, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := ws.Query(ctx, `SELECT id, page_uid, page_name, space_ref, version, title, body_markdown, summary, change_note, editor, created_at
		FROM wiki_revisions
		WHERE workspace = $1 AND page_uid = $2
		ORDER BY version DESC
		LIMIT $3`, pageUID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanRevisions(rows)
}

// GetRevision returns a single immutable revision by version number.
func GetRevision(ctx context.Context, ws database.Workspace, pageUID string, version int) (*Revision, error) {
	var r Revision
	err := ws.QueryRow(ctx, `SELECT id, page_uid, page_name, space_ref, version, title, body_markdown, summary, change_note, editor, created_at
		FROM wiki_revisions
		WHERE workspace = $1 AND page_uid = $2 AND version = $3`, pageUID, version).Scan(
		&r.ID, &r.PageUID, &r.PageName, &r.SpaceRef, &r.Version,
		&r.Title, &r.BodyMarkdown, &r.Summary, &r.ChangeNote, &r.Editor, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: v%d", ErrNotFound, version)
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return &r, nil
}

// GetLatestRevision returns the highest-version revision for a page.
func GetLatestRevision(ctx context.Context, ws database.Workspace, pageUID string) (*Revision, error) {
	var r Revision
	err := ws.QueryRow(ctx, `SELECT id, page_uid, page_name, space_ref, version, title, body_markdown, summary, change_note, editor, created_at
		FROM wiki_revisions
		WHERE workspace = $1 AND page_uid = $2
		ORDER BY version DESC
		LIMIT 1`, pageUID).Scan(
		&r.ID, &r.PageUID, &r.PageName, &r.SpaceRef, &r.Version,
		&r.Title, &r.BodyMarkdown, &r.Summary, &r.ChangeNote, &r.Editor, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return &r, nil
}

// SearchPages performs PostgreSQL full-text search against the latest revision
// of every page in the workspace, returning ranked matches with ts_headline
// highlighted snippets.
func SearchPages(ctx context.Context, ws database.Workspace, query, spaceRef string, limit int) ([]SearchHit, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	q := strings.TrimSpace(query)
	space := strings.TrimSpace(spaceRef)

	var (
		rows *database.Rows
		err  error
	)
	if q == "" {
		rows, err = ws.Query(ctx, `WITH latest AS (
			SELECT DISTINCT ON (page_uid)
				page_uid, page_name, space_ref, version, title, summary, body_markdown, editor, created_at
			FROM wiki_revisions
			WHERE workspace = $1 AND ($2 = '' OR space_ref = $2)
			ORDER BY page_uid, version DESC
		)
		SELECT page_uid, page_name, space_ref, version, title, summary,
			left(coalesce(nullif(summary, ''), body_markdown, title), 220) AS snippet,
			editor, 0::float8 AS rank, created_at, body_markdown
		FROM latest
		ORDER BY created_at DESC, page_name ASC
		LIMIT $3`, space, limit)
	} else {
		rows, err = ws.Query(ctx, `WITH latest AS (
			SELECT DISTINCT ON (page_uid)
				page_uid, page_name, space_ref, version, title, summary, body_markdown, editor, search_tsv, created_at
			FROM wiki_revisions
			WHERE workspace = $1 AND ($3 = '' OR space_ref = $3)
			ORDER BY page_uid, version DESC
		)
		SELECT page_uid, page_name, space_ref, version, title, summary,
			ts_headline('english',
				coalesce(nullif(body_markdown, ''), nullif(summary, ''), title),
				plainto_tsquery('english', $2),
				'StartSel=<mark>, StopSel=</mark>, MaxWords=28, MinWords=10, MaxFragments=2'
			) AS snippet,
			editor,
			ts_rank(search_tsv, plainto_tsquery('english', $2)) AS rank,
			created_at,
			body_markdown
		FROM latest
		WHERE search_tsv @@ plainto_tsquery('english', $2)
		ORDER BY rank DESC, created_at DESC
		LIMIT $4`, q, space, limit)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []SearchHit{}
	for rows.Next() {
		var h SearchHit
		var body string
		if err := rows.Scan(
			&h.PageUID, &h.PageName, &h.SpaceRef, &h.Version, &h.Title, &h.Summary,
			&h.Snippet, &h.Editor, &h.Rank, &h.CreatedAt, &body,
		); err != nil {
			return nil, err
		}
		h.CreatedAt = h.CreatedAt.UTC()
		h.ReadingMin = EstimateReadingMinutes(body)
		out = append(out, h)
	}
	return out, rows.Err()
}

// RecordView inserts a view event into wiki_page_views.
func RecordView(ctx context.Context, ws database.Workspace, pageUID, pageName, viewer, source string) (*PageView, error) {
	if strings.TrimSpace(pageUID) == "" {
		return nil, errors.New("pageUID is required")
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	src := NormalizeSource(source)
	var v PageView
	err = ws.QueryRow(ctx, `INSERT INTO wiki_page_views (workspace, id, page_uid, page_name, viewer, source)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, page_uid, page_name, viewer, source, viewed_at`,
		id, pageUID, pageName, viewer, src,
	).Scan(&v.ID, &v.PageUID, &v.PageName, &v.Viewer, &v.Source, &v.ViewedAt)
	if err != nil {
		return nil, err
	}
	v.ViewedAt = v.ViewedAt.UTC()
	return &v, nil
}

// GetPageStats retrieves aggregated revision and view metrics for a single page.
func GetPageStats(ctx context.Context, ws database.Workspace, pageUID string) (PageStats, error) {
	var stats PageStats
	err := ws.QueryRow(ctx, `SELECT COUNT(*)::int, COALESCE(MAX(version), 0)::int
		FROM wiki_revisions WHERE workspace = $1 AND page_uid = $2`, pageUID).
		Scan(&stats.RevisionCount, &stats.CurrentVersion)
	if err != nil {
		return PageStats{}, err
	}
	if stats.RevisionCount > 0 {
		var editedAt time.Time
		err = ws.QueryRow(ctx, `SELECT editor, created_at
			FROM wiki_revisions WHERE workspace = $1 AND page_uid = $2
			ORDER BY version DESC LIMIT 1`, pageUID).
			Scan(&stats.LastEditedBy, &editedAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return PageStats{}, err
		}
		if err == nil {
			t := editedAt.UTC()
			stats.LastEditedAt = &t
		}
	}
	err = ws.QueryRow(ctx, `SELECT COUNT(*)::bigint
		FROM wiki_page_views WHERE workspace = $1 AND page_uid = $2`, pageUID).
		Scan(&stats.ViewCount)
	if err != nil {
		return PageStats{}, err
	}
	return stats, nil
}

// GetWorkspaceStats aggregates workspace-wide revisions, views, and recent edits.
func GetWorkspaceStats(ctx context.Context, ws database.Workspace, recentLimit int) (WorkspaceStats, error) {
	if recentLimit <= 0 || recentLimit > 50 {
		recentLimit = 10
	}
	stats := WorkspaceStats{
		ViewsByPageUID:  map[string]int64{},
		RecentRevisions: []Revision{},
	}
	if err := ws.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM wiki_revisions WHERE workspace = $1`).
		Scan(&stats.TotalRevisions); err != nil {
		return WorkspaceStats{}, err
	}
	if err := ws.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM wiki_page_views WHERE workspace = $1`).
		Scan(&stats.TotalViews); err != nil {
		return WorkspaceStats{}, err
	}

	viewRows, err := ws.Query(ctx, `SELECT page_uid, COUNT(*)::bigint
		FROM wiki_page_views WHERE workspace = $1 GROUP BY page_uid`)
	if err != nil {
		return WorkspaceStats{}, err
	}
	for viewRows.Next() {
		var uid string
		var cnt int64
		if err := viewRows.Scan(&uid, &cnt); err != nil {
			_ = viewRows.Close()
			return WorkspaceStats{}, err
		}
		stats.ViewsByPageUID[uid] = cnt
	}
	if err := viewRows.Close(); err != nil {
		return WorkspaceStats{}, err
	}

	revRows, err := ws.Query(ctx, `SELECT id, page_uid, page_name, space_ref, version, title, '' AS body_markdown, summary, change_note, editor, created_at
		FROM wiki_revisions WHERE workspace = $1
		ORDER BY created_at DESC LIMIT $2`, recentLimit)
	if err != nil {
		return WorkspaceStats{}, err
	}
	defer func() { _ = revRows.Close() }()
	revs, err := scanRevisions(revRows)
	if err != nil {
		return WorkspaceStats{}, err
	}
	stats.RecentRevisions = revs
	return stats, nil
}

// DeletePageRows removes all revisions and view events belonging to a deleted
// DocPage inside a single transaction. Called by the DocPage finalizer.
func DeletePageRows(ctx context.Context, ws database.Workspace, pageUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM wiki_revisions WHERE workspace = $1 AND page_uid = $2`, pageUID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM wiki_page_views WHERE workspace = $1 AND page_uid = $2`, pageUID); err != nil {
			return err
		}
		return nil
	})
}

func scanRevisions(rows *database.Rows) ([]Revision, error) {
	out := []Revision{}
	for rows.Next() {
		var r Revision
		if err := rows.Scan(
			&r.ID, &r.PageUID, &r.PageName, &r.SpaceRef, &r.Version,
			&r.Title, &r.BodyMarkdown, &r.Summary, &r.ChangeNote, &r.Editor, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		r.CreatedAt = r.CreatedAt.UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}
