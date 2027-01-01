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

package standups

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ErrNotFound is returned when an entry or blocker does not exist in the workspace.
var ErrNotFound = errors.New("standup entry not found")

// ErrNoBlocker is returned when escalating or resolving an entry that has no blocker.
var ErrNoBlocker = errors.New("standup entry has no blocker")

// ErrInvalidState is returned for illegal blocker lifecycle transitions.
var ErrInvalidState = errors.New("invalid blocker state transition")

const selectColumns = `id, team_uid, team_name, prompt_uid, prompt_name,
	to_char(entry_date, 'YYYY-MM-DD'), author_name, author_email,
	yesterday, today, answers_json, blocker_text, has_blocker, blocker_status,
	blocker_owner, blocker_escalated_at, blocker_resolved_at, blocker_resolution,
	mood, submitted_at, updated_at`

// UpsertEntry inserts or updates one daily check-in idempotently under a
// transaction-scoped Postgres advisory lock keyed on (workspace, team_uid,
// prompt_uid, entry_date, author_email).
func UpsertEntry(ctx context.Context, ws database.Workspace, in SubmitInput) (Entry, error) {
	if in.TeamUID == "" || in.TeamName == "" {
		return Entry{}, errors.New("team uid and name are required")
	}
	if in.PromptUID == "" || in.PromptName == "" {
		return Entry{}, errors.New("prompt uid and name are required")
	}
	if _, err := ParseDate(in.EntryDate); err != nil {
		return Entry{}, err
	}
	email := strings.ToLower(strings.TrimSpace(in.AuthorEmail))
	if email == "" {
		return Entry{}, errors.New("authorEmail is required")
	}
	authorName := strings.TrimSpace(in.AuthorName)
	if authorName == "" {
		authorName = email
	}
	if in.Mood < 1 || in.Mood > 5 {
		return Entry{}, fmt.Errorf("mood must be between 1 and 5, got %d", in.Mood)
	}
	now := in.Now.UTC()
	if in.Now.IsZero() {
		now = time.Now().UTC()
	}

	answers := in.Answers
	if answers == nil {
		answers = map[string]string{}
	}
	answersJSON, err := json.Marshal(answers)
	if err != nil {
		return Entry{}, fmt.Errorf("encoding answers: %w", err)
	}

	blockerText := strings.TrimSpace(in.BlockerText)
	hasBlocker := blockerText != ""
	blockerStatus := BlockerNone
	if hasBlocker {
		blockerStatus = BlockerOpen
	}

	lockKey := in.TeamUID + "|" + in.PromptUID + "|" + in.EntryDate + "|" + email
	newID := uuid.NewString()

	var saved Entry
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, lockKey); err != nil {
			return err
		}
		row := tx.QueryRow(ctx, `INSERT INTO standup_entries (
				workspace, id, team_uid, team_name, prompt_uid, prompt_name,
				entry_date, author_name, author_email, yesterday, today, answers_json,
				blocker_text, has_blocker, blocker_status, mood, submitted_at, updated_at
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7::date, $8, $9, $10, $11, $12::jsonb,
				$13, $14, $15, $16, $17, $17
			)
			ON CONFLICT (workspace, team_uid, prompt_uid, entry_date, author_email) DO UPDATE SET
				team_name = EXCLUDED.team_name,
				prompt_name = EXCLUDED.prompt_name,
				author_name = EXCLUDED.author_name,
				yesterday = EXCLUDED.yesterday,
				today = EXCLUDED.today,
				answers_json = EXCLUDED.answers_json,
				blocker_text = EXCLUDED.blocker_text,
				has_blocker = EXCLUDED.has_blocker,
				blocker_status = CASE
					WHEN NOT EXCLUDED.has_blocker THEN 'none'
					WHEN standup_entries.has_blocker AND standup_entries.blocker_text = EXCLUDED.blocker_text THEN standup_entries.blocker_status
					ELSE 'open'
				END,
				blocker_owner = CASE
					WHEN NOT EXCLUDED.has_blocker THEN ''
					WHEN standup_entries.has_blocker AND standup_entries.blocker_text = EXCLUDED.blocker_text THEN standup_entries.blocker_owner
					ELSE ''
				END,
				blocker_escalated_at = CASE
					WHEN NOT EXCLUDED.has_blocker THEN NULL
					WHEN standup_entries.has_blocker AND standup_entries.blocker_text = EXCLUDED.blocker_text THEN standup_entries.blocker_escalated_at
					ELSE NULL
				END,
				blocker_resolved_at = CASE
					WHEN NOT EXCLUDED.has_blocker THEN NULL
					WHEN standup_entries.has_blocker AND standup_entries.blocker_text = EXCLUDED.blocker_text THEN standup_entries.blocker_resolved_at
					ELSE NULL
				END,
				blocker_resolution = CASE
					WHEN NOT EXCLUDED.has_blocker THEN ''
					WHEN standup_entries.has_blocker AND standup_entries.blocker_text = EXCLUDED.blocker_text THEN standup_entries.blocker_resolution
					ELSE ''
				END,
				mood = EXCLUDED.mood,
				updated_at = EXCLUDED.updated_at
			RETURNING `+selectColumns,
			newID, in.TeamUID, in.TeamName, in.PromptUID, in.PromptName,
			in.EntryDate, authorName, email,
			strings.TrimSpace(in.Yesterday), strings.TrimSpace(in.Today), string(answersJSON),
			blockerText, hasBlocker, blockerStatus, in.Mood, now)
		var scanErr error
		saved, scanErr = scanEntry(row, now)
		return scanErr
	})
	return saved, err
}

// EscalateBlocker moves an open (or already-escalated) blocker into the escalated state.
func EscalateBlocker(ctx context.Context, ws database.Workspace, teamUID, entryID, owner string, now time.Time) (Entry, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	owner = strings.TrimSpace(owner)
	var out Entry
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		var hasBlocker bool
		var status string
		err := tx.QueryRow(ctx, `SELECT has_blocker, blocker_status FROM standup_entries
			WHERE workspace = $1 AND team_uid = $2 AND id = $3 FOR UPDATE`,
			teamUID, entryID).Scan(&hasBlocker, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !hasBlocker {
			return ErrNoBlocker
		}
		if status == BlockerResolved {
			return fmt.Errorf("%w: cannot escalate a resolved blocker", ErrInvalidState)
		}
		row := tx.QueryRow(ctx, `UPDATE standup_entries
			SET blocker_status = 'escalated',
				blocker_owner = CASE WHEN $4 <> '' THEN $4 ELSE blocker_owner END,
				blocker_escalated_at = COALESCE(blocker_escalated_at, $5),
				updated_at = $5
			WHERE workspace = $1 AND team_uid = $2 AND id = $3
			RETURNING `+selectColumns,
			teamUID, entryID, owner, now)
		out, err = scanEntry(row, now)
		return err
	})
	return out, err
}

// ResolveBlocker marks a blocker entry as resolved with a resolution note and timestamp.
func ResolveBlocker(ctx context.Context, ws database.Workspace, teamUID, entryID, resolution string, now time.Time) (Entry, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	resolution = strings.TrimSpace(resolution)
	var out Entry
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		var hasBlocker bool
		err := tx.QueryRow(ctx, `SELECT has_blocker FROM standup_entries
			WHERE workspace = $1 AND team_uid = $2 AND id = $3 FOR UPDATE`,
			teamUID, entryID).Scan(&hasBlocker)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !hasBlocker {
			return ErrNoBlocker
		}
		row := tx.QueryRow(ctx, `UPDATE standup_entries
			SET blocker_status = 'resolved',
				blocker_resolution = $4,
				blocker_resolved_at = $5,
				updated_at = $5
			WHERE workspace = $1 AND team_uid = $2 AND id = $3
			RETURNING `+selectColumns,
			teamUID, entryID, resolution, now)
		out, err = scanEntry(row, now)
		return err
	})
	return out, err
}

// ListEntriesByTeam returns entries for one team within [fromDate, toDate] (inclusive).
// When fromDate or toDate is empty, that bound is omitted.
func ListEntriesByTeam(ctx context.Context, ws database.Workspace, teamUID, fromDate, toDate string, limit int, now time.Time) ([]Entry, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := ws.Query(ctx, `SELECT `+selectColumns+` FROM standup_entries
		WHERE workspace = $1 AND team_uid = $2
		  AND ($3 = '' OR entry_date >= $3::date)
		  AND ($4 = '' OR entry_date <= $4::date)
		ORDER BY entry_date DESC, submitted_at DESC
		LIMIT $5`, teamUID, fromDate, toDate, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanEntries(rows, now)
}

// ListEntriesByWorkspace returns entries across all teams (or one teamName) in [fromDate, toDate].
func ListEntriesByWorkspace(ctx context.Context, ws database.Workspace, fromDate, toDate, teamName string, limit int, now time.Time) ([]Entry, error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	rows, err := ws.Query(ctx, `SELECT `+selectColumns+` FROM standup_entries
		WHERE workspace = $1
		  AND ($2 = '' OR entry_date >= $2::date)
		  AND ($3 = '' OR entry_date <= $3::date)
		  AND ($4 = '' OR team_name = $4)
		ORDER BY entry_date DESC, submitted_at DESC
		LIMIT $5`, fromDate, toDate, teamName, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanEntries(rows, now)
}

// ListEntriesByPrompt returns entries for one CheckinPrompt uid.
func ListEntriesByPrompt(ctx context.Context, ws database.Workspace, promptUID string, limit int, now time.Time) ([]Entry, error) {
	if limit <= 0 || limit > 5000 {
		limit = 2000
	}
	rows, err := ws.Query(ctx, `SELECT `+selectColumns+` FROM standup_entries
		WHERE workspace = $1 AND prompt_uid = $2
		ORDER BY entry_date DESC, submitted_at DESC
		LIMIT $3`, promptUID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanEntries(rows, now)
}

// ListBlockers queries blocker entries across the workspace and returns counts alongside filtered items.
func ListBlockers(ctx context.Context, ws database.Workspace, f BlockerFilter, now time.Time) (BlockerSummary, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var summary BlockerSummary
	err := ws.QueryRow(ctx, `SELECT
			COALESCE(COUNT(*) FILTER (WHERE blocker_status = 'open'), 0),
			COALESCE(COUNT(*) FILTER (WHERE blocker_status = 'escalated'), 0),
			COALESCE(COUNT(*) FILTER (WHERE blocker_status = 'resolved'), 0)
		FROM standup_entries
		WHERE workspace = $1 AND has_blocker = true AND ($2 = '' OR team_name = $2)`,
		f.Team).Scan(&summary.OpenCount, &summary.EscalatedCount, &summary.ResolvedCount)
	if err != nil {
		return BlockerSummary{}, err
	}

	statusFilter := strings.ToLower(strings.TrimSpace(f.Status))
	rows, err := ws.Query(ctx, `SELECT `+selectColumns+` FROM standup_entries
		WHERE workspace = $1 AND has_blocker = true
		  AND ($2 = '' OR team_name = $2)
		  AND (
		    ($3 = '' OR $3 = 'all')
		    OR ($3 = 'active' AND blocker_status IN ('open', 'escalated'))
		    OR ($3 = blocker_status)
		  )
		ORDER BY
		  CASE blocker_status WHEN 'escalated' THEN 0 WHEN 'open' THEN 1 ELSE 2 END,
		  submitted_at ASC
		LIMIT $4`, f.Team, statusFilter, limit)
	if err != nil {
		return BlockerSummary{}, err
	}
	defer func() { _ = rows.Close() }()
	items, err := scanEntries(rows, now)
	if err != nil {
		return BlockerSummary{}, err
	}
	summary.Items = items
	return summary, nil
}

// DeleteByTeam removes all standup_entries belonging to teamUID before finalizer release.
func DeleteByTeam(ctx context.Context, ws database.Workspace, teamUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM standup_entries WHERE workspace = $1 AND team_uid = $2`, teamUID)
	return err
}

// DeleteByPrompt removes all standup_entries belonging to promptUID before finalizer release.
func DeleteByPrompt(ctx context.Context, ws database.Workspace, promptUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM standup_entries WHERE workspace = $1 AND prompt_uid = $2`, promptUID)
	return err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanEntry(row scanner, now time.Time) (Entry, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var e Entry
	var rawAnswers []byte
	var escalatedAt, resolvedAt sql.NullTime
	err := row.Scan(
		&e.ID, &e.TeamUID, &e.TeamName, &e.PromptUID, &e.PromptName,
		&e.EntryDate, &e.AuthorName, &e.AuthorEmail,
		&e.Yesterday, &e.Today, &rawAnswers, &e.BlockerText, &e.HasBlocker, &e.BlockerStatus,
		&e.BlockerOwner, &escalatedAt, &resolvedAt, &e.BlockerResolution,
		&e.Mood, &e.SubmittedAt, &e.UpdatedAt,
	)
	if err != nil {
		return Entry{}, err
	}
	e.SubmittedAt = e.SubmittedAt.UTC()
	e.UpdatedAt = e.UpdatedAt.UTC()
	if escalatedAt.Valid {
		t := escalatedAt.Time.UTC()
		e.BlockerEscalatedAt = &t
	}
	if resolvedAt.Valid {
		t := resolvedAt.Time.UTC()
		e.BlockerResolvedAt = &t
	}
	e.Answers = map[string]string{}
	if len(rawAnswers) > 0 {
		_ = json.Unmarshal(rawAnswers, &e.Answers)
	}
	if e.HasBlocker {
		if e.BlockerStatus == BlockerResolved && e.BlockerResolvedAt != nil {
			e.ResolutionHours = BlockerResolutionHours(e.SubmittedAt, e.BlockerResolvedAt)
			e.AgeHours = e.ResolutionHours
		} else {
			e.AgeHours = BlockerAgeHours(e.SubmittedAt, now)
		}
	}
	return e, nil
}

func scanEntries(rows *database.Rows, now time.Time) ([]Entry, error) {
	out := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
