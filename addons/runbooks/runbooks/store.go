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

package runbooks

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
)

// ErrStepNotFound is returned when a requested step cannot be located in Postgres.
var ErrStepNotFound = errors.New("step not found")

// StepRun is one row of runbook_step_runs.
type StepRun struct {
	ID               string     `json:"id"`
	ExecutionUID     string     `json:"executionUid"`
	ExecutionName    string     `json:"executionName"`
	RunbookName      string     `json:"runbookName"`
	StepOrder        int32      `json:"stepOrder"`
	StepID           string     `json:"stepId"`
	Title            string     `json:"title"`
	Description      string     `json:"description,omitempty"`
	Command          string     `json:"command,omitempty"`
	OwnerRole        string     `json:"ownerRole,omitempty"`
	ExpectedMinutes  int32      `json:"expectedMinutes"`
	RequiresApproval bool       `json:"requiresApproval"`
	RollbackNote     string     `json:"rollbackNote,omitempty"`
	Status           string     `json:"status"`
	Operator         string     `json:"operator,omitempty"`
	OutputNote       string     `json:"outputNote,omitempty"`
	OverrideReason   string     `json:"overrideReason,omitempty"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
	DurationSeconds  int64      `json:"durationSeconds"`
}

// StepProgress summarizes step completion counts for an execution.
type StepProgress struct {
	TotalSteps      int32 `json:"totalSteps"`
	CompletedSteps  int32 `json:"completedSteps"`
	SkippedSteps    int32 `json:"skippedSteps"`
	FailedSteps     int32 `json:"failedSteps"`
	PendingSteps    int32 `json:"pendingSteps"`
	InProgressSteps int32 `json:"inProgressSteps"`
	ProgressBps     int64 `json:"progressBps"`
}

// StepBottleneck aggregates historical failure/skip/duration metrics per step.
type StepBottleneck struct {
	RunbookName        string `json:"runbookName"`
	StepID             string `json:"stepId"`
	Title              string `json:"title"`
	TotalRuns          int64  `json:"totalRuns"`
	FailedRuns         int64  `json:"failedRuns"`
	SkippedRuns        int64  `json:"skippedRuns"`
	AvgDurationSeconds int64  `json:"avgDurationSeconds"`
	FailureRateBps     int64  `json:"failureRateBps"`
}

// TransitionRequest describes an operator action on a single step.
type TransitionRequest struct {
	ExecutionUID   string
	ExecutionName  string
	StepID         string
	StepOrder      int32
	Status         string
	Operator       string
	OutputNote     string
	OverrideReason string
	Now            time.Time
}

// ComputeProgress derives exact integer progress counts and progressBps.
func ComputeProgress(steps []StepRun) StepProgress {
	var p StepProgress
	p.TotalSteps = int32(len(steps))
	for _, s := range steps {
		switch s.Status {
		case StepStatusCompleted:
			p.CompletedSteps++
		case StepStatusSkipped:
			p.SkippedSteps++
		case StepStatusFailed:
			p.FailedSteps++
		case StepStatusInProgress:
			p.InProgressSteps++
			p.PendingSteps++
		default:
			p.PendingSteps++
		}
	}
	done := int64(p.CompletedSteps + p.SkippedSteps + p.FailedSteps)
	p.ProgressBps = ProgressBps(done, int64(p.TotalSteps))
	return p
}

// lockExecution acquires a workspace- and execution-scoped Postgres transaction
// advisory lock. Uses $1 so sdk/database checkQuery succeeds cleanly.
func lockExecution(ctx context.Context, tx *database.Tx, executionUID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':exec:' || $2, 0))`, executionUID)
	return err
}

func newStepRunID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "sr-" + hex.EncodeToString(b)
}

// MaterializeSteps atomically and idempotently inserts ordered runbook_step_runs
// rows for an execution under a transaction-scoped advisory lock. If rows for
// executionUID already exist, the existing rows are returned untouched so
// concurrent reconciles or retries never clobber operator progress.
func MaterializeSteps(ctx context.Context, ws database.Workspace, executionUID, executionName, runbookName string, steps []runbooksv1alpha1.RunbookStep) ([]StepRun, error) {
	var out []StepRun
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockExecution(ctx, tx, executionUID); err != nil {
			return err
		}
		existing, err := queryStepsTx(ctx, tx, `WHERE workspace = $1 AND execution_uid = $2 ORDER BY step_order`, executionUID)
		if err != nil {
			return err
		}
		if len(existing) > 0 {
			out = existing
			return nil
		}
		for i, st := range steps {
			order := int32(i + 1)
			expected := st.ExpectedMinutes
			if expected <= 0 {
				expected = 5
			}
			id := fmt.Sprintf("%s-%02d-%s", executionUID, order, shortHash(st.ID))
			if len(id) > 120 {
				id = newStepRunID()
			}
			_, err := tx.Exec(ctx, `INSERT INTO runbook_step_runs (
				workspace, id, execution_uid, execution_name, runbook_name,
				step_order, step_id, title, description, command, owner_role,
				expected_minutes, requires_approval, rollback_note, status
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, $8, $9, $10, $11,
				$12, $13, $14, 'pending'
			) ON CONFLICT (workspace, execution_uid, step_order) DO NOTHING`,
				id, executionUID, executionName, runbookName,
				order, st.ID, st.Title, st.Description, st.Command, st.OwnerRole,
				expected, st.RequiresApproval, st.RollbackNote,
			)
			if err != nil {
				return err
			}
		}
		rows, err := queryStepsTx(ctx, tx, `WHERE workspace = $1 AND execution_uid = $2 ORDER BY step_order`, executionUID)
		if err != nil {
			return err
		}
		out = rows
		return nil
	})
	return out, err
}

func shortHash(s string) string {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return fmt.Sprintf("%08x", h)
}

// TransitionStep updates a single step's status inside an advisory-locked
// transaction, enforcing valid transitions, approval-skip guards, and ordering
// guards. Returns the updated step and recomputed execution progress.
func TransitionStep(ctx context.Context, ws database.Workspace, req TransitionRequest) (StepRun, StepProgress, error) {
	now := req.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var updated StepRun
	var progress StepProgress
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockExecution(ctx, tx, req.ExecutionUID); err != nil {
			return err
		}
		all, err := queryStepsTx(ctx, tx, `WHERE workspace = $1 AND execution_uid = $2 ORDER BY step_order`, req.ExecutionUID)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return ErrStepNotFound
		}
		idx := -1
		for i, s := range all {
			if req.StepID != "" && s.StepID == req.StepID {
				idx = i
				break
			}
			if req.StepOrder > 0 && s.StepOrder == req.StepOrder {
				idx = i
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf("%w: stepId=%q stepOrder=%d", ErrStepNotFound, req.StepID, req.StepOrder)
		}
		target := all[idx]
		if err := ValidateStepTransition(target, req.Status, req.OverrideReason, all); err != nil {
			return err
		}

		startedAt := target.StartedAt
		var finishedAt *time.Time
		duration := target.DurationSeconds

		switch req.Status {
		case StepStatusInProgress:
			if startedAt == nil {
				t := now
				startedAt = &t
			}
			finishedAt = nil
		case StepStatusCompleted, StepStatusSkipped, StepStatusFailed:
			if startedAt == nil {
				t := now
				startedAt = &t
			}
			f := now
			if f.Before(*startedAt) {
				f = *startedAt
			}
			finishedAt = &f
			duration = StepDurationSeconds(startedAt, finishedAt)
		}

		operator := strings.TrimSpace(req.Operator)
		if operator == "" {
			operator = target.Operator
		}
		outputNote := strings.TrimSpace(req.OutputNote)
		if outputNote == "" && target.OutputNote != "" {
			outputNote = target.OutputNote
		}
		overrideReason := strings.TrimSpace(req.OverrideReason)
		if overrideReason == "" {
			overrideReason = target.OverrideReason
		}

		_, err = tx.Exec(ctx, `UPDATE runbook_step_runs
			SET status = $3,
				operator = $4,
				output_note = $5,
				override_reason = $6,
				started_at = $7,
				finished_at = $8,
				duration_seconds = $9
			WHERE workspace = $1 AND id = $2`,
			target.ID,
			req.Status,
			operator,
			outputNote,
			overrideReason,
			nullableTime(startedAt),
			nullableTime(finishedAt),
			duration,
		)
		if err != nil {
			return err
		}

		target.Status = req.Status
		target.Operator = operator
		target.OutputNote = outputNote
		target.OverrideReason = overrideReason
		target.StartedAt = startedAt
		target.FinishedAt = finishedAt
		target.DurationSeconds = duration
		all[idx] = target
		updated = target
		progress = ComputeProgress(all)
		return nil
	})
	return updated, progress, err
}

func nullableTime(t *time.Time) sql.NullTime {
	if t == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: t.UTC(), Valid: true}
}

// ListStepsByExecutionUID returns ordered steps for an execution UID.
func ListStepsByExecutionUID(ctx context.Context, ws database.Workspace, executionUID string) ([]StepRun, error) {
	rows, err := ws.Query(ctx, stepSelectSQL+` WHERE workspace = $1 AND execution_uid = $2 ORDER BY step_order`, executionUID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanStepRows(rows.Rows)
}

// ListStepsByExecutionName returns ordered steps for an execution object name.
func ListStepsByExecutionName(ctx context.Context, ws database.Workspace, executionName string) ([]StepRun, error) {
	rows, err := ws.Query(ctx, stepSelectSQL+` WHERE workspace = $1 AND execution_name = $2 ORDER BY step_order`, executionName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanStepRows(rows.Rows)
}

// DeleteByExecutionUID removes all step rows belonging to a deleted execution.
func DeleteByExecutionUID(ctx context.Context, ws database.Workspace, executionUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM runbook_step_runs WHERE workspace = $1 AND execution_uid = $2`, executionUID)
	return err
}

// DeleteByRunbookName removes step rows belonging to a runbook name.
func DeleteByRunbookName(ctx context.Context, ws database.Workspace, runbookName string) error {
	_, err := ws.Exec(ctx, `DELETE FROM runbook_step_runs WHERE workspace = $1 AND runbook_name = $2`, runbookName)
	return err
}

// OverviewStepStats returns step progress aggregates grouped by execution_uid.
func OverviewStepStats(ctx context.Context, ws database.Workspace) (map[string]StepProgress, error) {
	rows, err := ws.Query(ctx, `SELECT
		execution_uid,
		COUNT(*)::int,
		COUNT(*) FILTER (WHERE status = 'completed')::int,
		COUNT(*) FILTER (WHERE status = 'skipped')::int,
		COUNT(*) FILTER (WHERE status = 'failed')::int,
		COUNT(*) FILTER (WHERE status IN ('pending', 'in_progress'))::int,
		COUNT(*) FILTER (WHERE status = 'in_progress')::int
	FROM runbook_step_runs
	WHERE workspace = $1
	GROUP BY execution_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]StepProgress)
	for rows.Next() {
		var uid string
		var p StepProgress
		if err := rows.Scan(&uid, &p.TotalSteps, &p.CompletedSteps, &p.SkippedSteps, &p.FailedSteps, &p.PendingSteps, &p.InProgressSteps); err != nil {
			return nil, err
		}
		done := int64(p.CompletedSteps + p.SkippedSteps + p.FailedSteps)
		p.ProgressBps = ProgressBps(done, int64(p.TotalSteps))
		out[uid] = p
	}
	return out, rows.Err()
}

// StepBottlenecks aggregates step failure counts, skips, and integer average
// durations across the workspace (optionally filtered to one runbook).
func StepBottlenecks(ctx context.Context, ws database.Workspace, runbookName string, limit int) ([]StepBottleneck, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := ws.Query(ctx, `SELECT
		runbook_name,
		step_id,
		MAX(title),
		COUNT(*)::bigint AS total_runs,
		COUNT(*) FILTER (WHERE status = 'failed')::bigint AS failed_runs,
		COUNT(*) FILTER (WHERE status = 'skipped')::bigint AS skipped_runs,
		COALESCE(SUM(duration_seconds) FILTER (WHERE status IN ('completed', 'failed')), 0)::bigint AS sum_duration,
		COUNT(*) FILTER (WHERE status IN ('completed', 'failed'))::bigint AS timed_runs
	FROM runbook_step_runs
	WHERE workspace = $1 AND ($2 = '' OR runbook_name = $2)
	GROUP BY runbook_name, step_id
	ORDER BY failed_runs DESC, skipped_runs DESC, sum_duration DESC
	LIMIT $3`, runbookName, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []StepBottleneck{}
	for rows.Next() {
		var b StepBottleneck
		var sumDuration, timedRuns int64
		if err := rows.Scan(&b.RunbookName, &b.StepID, &b.Title, &b.TotalRuns, &b.FailedRuns, &b.SkippedRuns, &sumDuration, &timedRuns); err != nil {
			return nil, err
		}
		b.AvgDurationSeconds = AvgDurationSeconds(sumDuration, timedRuns)
		b.FailureRateBps = SuccessRateBps(b.FailedRuns, b.TotalRuns)
		out = append(out, b)
	}
	return out, rows.Err()
}

const stepSelectSQL = `SELECT
	id, execution_uid, execution_name, runbook_name,
	step_order, step_id, title, description, command, owner_role,
	expected_minutes, requires_approval, rollback_note,
	status, operator, output_note, override_reason,
	started_at, finished_at, duration_seconds
FROM runbook_step_runs`

func queryStepsTx(ctx context.Context, tx *database.Tx, clause string, args ...any) ([]StepRun, error) {
	rows, err := tx.Query(ctx, stepSelectSQL+" "+clause, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanStepRows(rows)
}

func scanStepRows(rows *sql.Rows) ([]StepRun, error) {
	out := []StepRun{}
	for rows.Next() {
		var s StepRun
		var started, finished sql.NullTime
		if err := rows.Scan(
			&s.ID, &s.ExecutionUID, &s.ExecutionName, &s.RunbookName,
			&s.StepOrder, &s.StepID, &s.Title, &s.Description, &s.Command, &s.OwnerRole,
			&s.ExpectedMinutes, &s.RequiresApproval, &s.RollbackNote,
			&s.Status, &s.Operator, &s.OutputNote, &s.OverrideReason,
			&started, &finished, &s.DurationSeconds,
		); err != nil {
			return nil, err
		}
		if started.Valid {
			t := started.Time.UTC()
			s.StartedAt = &t
		}
		if finished.Valid {
			t := finished.Time.UTC()
			s.FinishedAt = &t
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
