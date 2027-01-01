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

package onboarding

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// TaskFilter narrows cross-journey task queue queries.
type TaskFilter struct {
	JourneyName string
	Status      string
	Phase       string
	Assignee    string
	OverdueOnly bool
	Search      string
	Today       time.Time
	Limit       int
}

const taskColumns = `id, journey_uid, journey_name, plan_name, sort_order, task_key, title,
	description, phase, owner_role, assignee_email, due_date, required, link_url,
	status, completed_by, completed_at, note`

func lockJourney(ctx context.Context, tx *database.Tx, journeyUID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, journeyUID)
	return err
}

// Materialize atomically inserts all tasks for a journey under an advisory
// transaction lock. Existing task rows for the same (workspace, journey_uid,
// task_key) are preserved (ON CONFLICT DO NOTHING) so concurrent start or
// reconcile calls never overwrite task progress.
func Materialize(ctx context.Context, ws database.Workspace, journeyUID, journeyName, planName string, tasks []Task, today time.Time) ([]Task, error) {
	if journeyUID == "" {
		return nil, fmt.Errorf("%w: journey UID is required", ErrBadInput)
	}
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockJourney(ctx, tx, journeyUID); err != nil {
			return err
		}
		for _, t := range tasks {
			due, err := ParseDate(t.DueDate)
			if err != nil {
				return err
			}
			id := t.ID
			if id == "" {
				id = fmt.Sprintf("%s:%s", journeyUID, t.TaskKey)
			}
			status := t.Status
			if status == "" {
				status = "pending"
			}
			if !ValidTaskStatuses[status] {
				return fmt.Errorf("%w: invalid task status %q", ErrBadInput, status)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO onboarding_tasks (
					workspace, id, journey_uid, journey_name, plan_name, sort_order,
					task_key, title, description, phase, owner_role, assignee_email,
					due_date, required, link_url, status, note
				) VALUES (
					$1, $2, $3, $4, $5, $6,
					$7, $8, $9, $10, $11, $12,
					$13, $14, $15, $16, $17
				)
				ON CONFLICT (workspace, journey_uid, task_key) DO UPDATE SET
					journey_name = EXCLUDED.journey_name,
					plan_name = EXCLUDED.plan_name`,
				id, journeyUID, journeyName, planName, t.SortOrder,
				t.TaskKey, t.Title, t.Description, t.Phase, t.OwnerRole, t.AssigneeEmail,
				due, t.Required, t.LinkURL, status, t.Note); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ListByJourney(ctx, ws, journeyUID, today)
}

// UpdateTask transitions a task's status inside an advisory lock, enforcing the
// required-task skip guard when overrideReason is empty.
func UpdateTask(ctx context.Context, ws database.Workspace, journeyUID, taskKey, status, completedBy, note, overrideReason string, now time.Time) (Task, error) {
	status = strings.TrimSpace(status)
	if !ValidTaskStatuses[status] {
		return Task{}, fmt.Errorf("%w: status must be pending, in_progress, completed, or skipped", ErrBadInput)
	}
	overrideReason = strings.TrimSpace(overrideReason)
	note = strings.TrimSpace(note)
	completedBy = strings.TrimSpace(completedBy)
	var updated Task
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockJourney(ctx, tx, journeyUID); err != nil {
			return err
		}
		var currentStatus, currentNote string
		var required bool
		err := tx.QueryRow(ctx, `SELECT required, status, note FROM onboarding_tasks
			WHERE workspace = $1 AND journey_uid = $2 AND task_key = $3`, journeyUID, taskKey).
			Scan(&required, &currentStatus, &currentNote)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status == "skipped" && required && overrideReason == "" {
			return fmt.Errorf("%w: skipping required task %q requires an overrideReason", ErrOverrideRequired, taskKey)
		}
		finalNote := note
		if status == "skipped" && overrideReason != "" {
			if finalNote != "" {
				finalNote = fmt.Sprintf("%s (override: %s)", finalNote, overrideReason)
			} else {
				finalNote = fmt.Sprintf("override: %s", overrideReason)
			}
		} else if finalNote == "" {
			finalNote = currentNote
		}
		var completedAt sql.NullTime
		finalBy := ""
		if IsTerminalTaskStatus(status) {
			completedAt = sql.NullTime{Time: now.UTC(), Valid: true}
			finalBy = completedBy
		}
		row := tx.QueryRow(ctx, `UPDATE onboarding_tasks
			SET status = $4,
				completed_by = $5,
				completed_at = $6,
				note = $7,
				updated_at = now()
			WHERE workspace = $1 AND journey_uid = $2 AND task_key = $3
			RETURNING `+taskColumns,
			journeyUID, taskKey, status, finalBy, completedAt, finalNote)
		t, err := scanTask(row)
		if err != nil {
			return err
		}
		EnrichTaskOverdue(&t, TodayUTC(now))
		updated = t
		return nil
	})
	return updated, err
}

// ReassignTask updates assigneeEmail and/or dueDate for one task inside an
// advisory transaction lock.
func ReassignTask(ctx context.Context, ws database.Workspace, journeyUID, taskKey, assigneeEmail, dueDate string, today time.Time) (Task, error) {
	assigneeEmail = strings.TrimSpace(assigneeEmail)
	dueDate = strings.TrimSpace(dueDate)
	if assigneeEmail == "" && dueDate == "" {
		return Task{}, fmt.Errorf("%w: assigneeEmail or dueDate is required", ErrBadInput)
	}
	var parsedDue sql.NullTime
	if dueDate != "" {
		d, err := ParseDate(dueDate)
		if err != nil {
			return Task{}, err
		}
		parsedDue = sql.NullTime{Time: d, Valid: true}
	}
	var updated Task
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockJourney(ctx, tx, journeyUID); err != nil {
			return err
		}
		var existingAssignee string
		var existingDue time.Time
		err := tx.QueryRow(ctx, `SELECT assignee_email, due_date FROM onboarding_tasks
			WHERE workspace = $1 AND journey_uid = $2 AND task_key = $3`, journeyUID, taskKey).
			Scan(&existingAssignee, &existingDue)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		nextAssignee := existingAssignee
		if assigneeEmail != "" {
			nextAssignee = assigneeEmail
		}
		nextDue := existingDue
		if parsedDue.Valid {
			nextDue = parsedDue.Time
		}
		row := tx.QueryRow(ctx, `UPDATE onboarding_tasks
			SET assignee_email = $4,
				due_date = $5,
				updated_at = now()
			WHERE workspace = $1 AND journey_uid = $2 AND task_key = $3
			RETURNING `+taskColumns,
			journeyUID, taskKey, nextAssignee, nextDue)
		t, err := scanTask(row)
		if err != nil {
			return err
		}
		EnrichTaskOverdue(&t, TodayUTC(today))
		updated = t
		return nil
	})
	return updated, err
}

// DeleteByJourney removes all materialized task rows for one deleted journey.
func DeleteByJourney(ctx context.Context, ws database.Workspace, journeyUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM onboarding_tasks WHERE workspace = $1 AND journey_uid = $2`, journeyUID)
	return err
}

// ListByJourney returns all tasks for one journey UID ordered by sort_order.
func ListByJourney(ctx context.Context, ws database.Workspace, journeyUID string, today time.Time) ([]Task, error) {
	return queryTasks(ctx, ws, today, `SELECT `+taskColumns+` FROM onboarding_tasks
		WHERE workspace = $1 AND journey_uid = $2
		ORDER BY sort_order, task_key`, journeyUID)
}

// ListByJourneyName returns all tasks for one journey name ordered by sort_order.
func ListByJourneyName(ctx context.Context, ws database.Workspace, journeyName string, today time.Time) ([]Task, error) {
	return queryTasks(ctx, ws, today, `SELECT `+taskColumns+` FROM onboarding_tasks
		WHERE workspace = $1 AND journey_name = $2
		ORDER BY sort_order, task_key`, journeyName)
}

// ListAll queries the cross-journey task queue with optional filters.
func ListAll(ctx context.Context, ws database.Workspace, f TaskFilter) ([]Task, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	today := TodayUTC(f.Today)
	if f.Today.IsZero() {
		today = TodayUTC(time.Now())
	}
	status := strings.TrimSpace(f.Status)
	phase := strings.TrimSpace(f.Phase)
	assignee := strings.ToLower(strings.TrimSpace(f.Assignee))
	journey := strings.TrimSpace(f.JourneyName)
	search := strings.ToLower(strings.TrimSpace(f.Search))
	search = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search)
	return queryTasks(ctx, ws, today, `SELECT `+taskColumns+` FROM onboarding_tasks
		WHERE workspace = $1
		  AND ($2 = '' OR journey_name = $2)
		  AND ($3 = '' OR status = $3)
		  AND ($4 = '' OR phase = $4)
		  AND ($5 = '' OR lower(assignee_email) = $5)
		  AND (NOT $6 OR (status IN ('pending', 'in_progress') AND due_date < $7))
		  AND ($8 = '' OR lower(title) LIKE '%' || $8 || '%' ESCAPE '\' OR lower(journey_name) LIKE '%' || $8 || '%' ESCAPE '\' OR lower(owner_role) LIKE '%' || $8 || '%' ESCAPE '\' OR lower(assignee_email) LIKE '%' || $8 || '%' ESCAPE '\')
		ORDER BY due_date ASC, sort_order ASC, journey_name ASC
		LIMIT $9`, journey, status, phase, assignee, f.OverdueOnly, today, search, limit)
}

// ListOverdue returns non-terminal tasks whose due_date is strictly before today.
func ListOverdue(ctx context.Context, ws database.Workspace, today time.Time, assignee string, limit int) ([]Task, error) {
	return ListAll(ctx, ws, TaskFilter{
		Assignee:    assignee,
		OverdueOnly: true,
		Today:       today,
		Limit:       limit,
	})
}

// ListAllGroupedByJourney returns every task in the workspace grouped by journey_uid.
func ListAllGroupedByJourney(ctx context.Context, ws database.Workspace, today time.Time) (map[string][]Task, error) {
	tasks, err := queryTasks(ctx, ws, today, `SELECT `+taskColumns+` FROM onboarding_tasks
		WHERE workspace = $1
		ORDER BY journey_name ASC, sort_order ASC, task_key ASC`)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]Task)
	for _, t := range tasks {
		grouped[t.JourneyUID] = append(grouped[t.JourneyUID], t)
	}
	return grouped, nil
}

// CompletionVelocity returns the integer average completion days for journeys
// whose tasks are all completed/skipped.
func CompletionVelocity(ctx context.Context, ws database.Workspace) (int32, error) {
	rows, err := ws.Query(ctx, `SELECT
			MIN(due_date) AS first_due,
			MAX(completed_at) AS last_done,
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE status IN ('completed', 'skipped')) AS done
		FROM onboarding_tasks
		WHERE workspace = $1
		GROUP BY journey_uid
		HAVING COUNT(*) > 0 AND COUNT(*) = COUNT(*) FILTER (WHERE status IN ('completed', 'skipped')) AND MAX(completed_at) IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var durations []int32
	for rows.Next() {
		var firstDue time.Time
		var lastDone time.Time
		var total, done int64
		if err := rows.Scan(&firstDue, &lastDone, &total, &done); err != nil {
			return 0, err
		}
		d := DaysBetween(firstDue, lastDone)
		if d < 0 {
			d = 0
		}
		durations = append(durations, d)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return AvgDaysToComplete(durations), nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanTask(row scanner) (Task, error) {
	var t Task
	var due time.Time
	var completedAt sql.NullTime
	err := row.Scan(
		&t.ID, &t.JourneyUID, &t.JourneyName, &t.PlanName, &t.SortOrder,
		&t.TaskKey, &t.Title, &t.Description, &t.Phase, &t.OwnerRole,
		&t.AssigneeEmail, &due, &t.Required, &t.LinkURL,
		&t.Status, &t.CompletedBy, &completedAt, &t.Note,
	)
	if err != nil {
		return Task{}, err
	}
	t.DueDate = FormatDate(due)
	if completedAt.Valid {
		ts := completedAt.Time.UTC()
		t.CompletedAt = &ts
	}
	return t, nil
}

func queryTasks(ctx context.Context, ws database.Workspace, today time.Time, statement string, args ...any) ([]Task, error) {
	rows, err := ws.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Task{}
	tDay := TodayUTC(today)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		EnrichTaskOverdue(&t, tDay)
		out = append(out, t)
	}
	return out, rows.Err()
}
