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

package assets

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
)

// Domain sentinel errors returned by store operations.
var (
	ErrSeatCapacityExceeded = errors.New("seat capacity exceeded")
	ErrAssignmentNotFound   = errors.New("active assignment not found")
	ErrInvalidInput         = errors.New("invalid input")
)

// Assignment is one checkout/seat assignment record in asset_assignments.
type Assignment struct {
	ID            string     `json:"id"`
	AssetUID      string     `json:"assetUid"`
	AssetName     string     `json:"assetName"`
	AssigneeName  string     `json:"assigneeName"`
	AssigneeEmail string     `json:"assigneeEmail"`
	Department    string     `json:"department"`
	SeatCount     int32      `json:"seatCount"`
	Status        string     `json:"status"`
	CheckedOutAt  time.Time  `json:"checkedOutAt"`
	DueReturnAt   *time.Time `json:"dueReturnAt,omitempty"`
	ReturnedAt    *time.Time `json:"returnedAt,omitempty"`
	Note          string     `json:"note"`
	RecordedBy    string     `json:"recordedBy"`
}

// MaintenanceEvent is one audit/maintenance/renewal row in asset_maintenance.
type MaintenanceEvent struct {
	ID          string     `json:"id"`
	AssetUID    string     `json:"assetUid"`
	AssetName   string     `json:"assetName"`
	Kind        string     `json:"kind"`
	Summary     string     `json:"summary"`
	CostCents   int64      `json:"costCents"`
	PerformedBy string     `json:"performedBy"`
	PerformedAt time.Time  `json:"performedAt"`
	NextDueAt   *time.Time `json:"nextDueAt,omitempty"`
}

// CheckoutInput describes a checkout or SaaS seat assignment request.
type CheckoutInput struct {
	AssetUID      string
	AssetName     string
	AssigneeName  string
	AssigneeEmail string
	Department    string
	SeatCount     int32
	DueReturnAt   *time.Time
	Note          string
	RecordedBy    string
	Now           time.Time
}

// CheckinInput describes returning an active assignment.
type CheckinInput struct {
	AssetUID     string
	AssignmentID string
	Note         string
	Now          time.Time
}

// MaintenanceInput describes a maintenance/renewal/audit log entry.
type MaintenanceInput struct {
	AssetUID    string
	AssetName   string
	Kind        string
	Summary     string
	CostCents   int64
	PerformedBy string
	PerformedAt *time.Time
	NextDueAt   *time.Time
}

// AssetCounts summarizes Postgres ledger metrics for a single asset.
type AssetCounts struct {
	SeatsUsed        int32
	AssignmentCount  int32
	MaintenanceCount int32
	PrimaryAssignee  string
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

// Checkout atomically reserves seats for an asset inside a transaction protected
// by a workspace+asset Postgres advisory lock so concurrent callers cannot
// oversubscribe totalSeats.
func Checkout(ctx context.Context, ws database.Workspace, in CheckoutInput, totalSeats int32) (Assignment, AssetCounts, error) {
	in.AssigneeName = strings.TrimSpace(in.AssigneeName)
	in.AssigneeEmail = strings.TrimSpace(in.AssigneeEmail)
	in.Department = strings.TrimSpace(in.Department)
	in.Note = strings.TrimSpace(in.Note)
	if in.AssetUID == "" || in.AssetName == "" {
		return Assignment{}, AssetCounts{}, fmt.Errorf("%w: asset uid and name are required", ErrInvalidInput)
	}
	if in.AssigneeName == "" {
		return Assignment{}, AssetCounts{}, fmt.Errorf("%w: assigneeName is required", ErrInvalidInput)
	}
	if in.SeatCount <= 0 {
		in.SeatCount = 1
	}
	if totalSeats <= 0 {
		totalSeats = 1
	}
	now := in.Now.UTC()
	if in.Now.IsZero() {
		now = time.Now().UTC()
	}

	var out Assignment
	var counts AssetCounts
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		// Serialize concurrent checkouts for the same (workspace, asset_uid).
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1 || ':asset:' || $2))`, in.AssetUID); err != nil {
			return err
		}
		var activeSeats int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(SUM(seat_count), 0) FROM asset_assignments WHERE workspace = $1 AND asset_uid = $2 AND status = 'active'`,
			in.AssetUID,
		).Scan(&activeSeats); err != nil {
			return err
		}
		if activeSeats+int64(in.SeatCount) > int64(totalSeats) {
			available := int64(totalSeats) - activeSeats
			if available < 0 {
				available = 0
			}
			return fmt.Errorf("%w: requested %d seat(s), only %d of %d available", ErrSeatCapacityExceeded, in.SeatCount, available, totalSeats)
		}

		id := newID("asg")
		var due sql.NullTime
		if in.DueReturnAt != nil {
			due = sql.NullTime{Time: in.DueReturnAt.UTC(), Valid: true}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO asset_assignments
			(workspace, id, asset_uid, asset_name, assignee_name, assignee_email, department, seat_count, status, checked_out_at, due_return_at, note, recorded_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'active', $9, $10, $11, $12)`,
			id, in.AssetUID, in.AssetName, in.AssigneeName, in.AssigneeEmail, in.Department,
			in.SeatCount, now, due, in.Note, in.RecordedBy,
		); err != nil {
			return err
		}

		out = Assignment{
			ID:            id,
			AssetUID:      in.AssetUID,
			AssetName:     in.AssetName,
			AssigneeName:  in.AssigneeName,
			AssigneeEmail: in.AssigneeEmail,
			Department:    in.Department,
			SeatCount:     in.SeatCount,
			Status:        "active",
			CheckedOutAt:  now,
			DueReturnAt:   in.DueReturnAt,
			Note:          in.Note,
			RecordedBy:    in.RecordedBy,
		}
		var err error
		counts, err = assetCountsTx(ctx, tx, in.AssetUID)
		return err
	})
	if err != nil {
		return Assignment{}, AssetCounts{}, err
	}
	return out, counts, nil
}

// Checkin marks an active assignment returned (by AssignmentID, or the most
// recent active assignment when omitted) and returns updated counts.
func Checkin(ctx context.Context, ws database.Workspace, in CheckinInput) (Assignment, AssetCounts, error) {
	if in.AssetUID == "" {
		return Assignment{}, AssetCounts{}, fmt.Errorf("%w: asset uid is required", ErrInvalidInput)
	}
	now := in.Now.UTC()
	if in.Now.IsZero() {
		now = time.Now().UTC()
	}

	var out Assignment
	var counts AssetCounts
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1 || ':asset:' || $2))`, in.AssetUID); err != nil {
			return err
		}

		var targetID string
		var checkedOutAt time.Time
		if strings.TrimSpace(in.AssignmentID) != "" {
			err := tx.QueryRow(ctx,
				`SELECT id, checked_out_at FROM asset_assignments WHERE workspace = $1 AND asset_uid = $2 AND id = $3 AND status = 'active'`,
				in.AssetUID, strings.TrimSpace(in.AssignmentID),
			).Scan(&targetID, &checkedOutAt)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrAssignmentNotFound
			}
			if err != nil {
				return err
			}
		} else {
			err := tx.QueryRow(ctx,
				`SELECT id, checked_out_at FROM asset_assignments WHERE workspace = $1 AND asset_uid = $2 AND status = 'active' ORDER BY checked_out_at DESC, id DESC LIMIT 1`,
				in.AssetUID,
			).Scan(&targetID, &checkedOutAt)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrAssignmentNotFound
			}
			if err != nil {
				return err
			}
		}
		// Ensure CHECK (returned_at >= checked_out_at) holds even under tight test clocks.
		retAt := now
		if retAt.Before(checkedOutAt) {
			retAt = checkedOutAt
		}

		var due, ret sql.NullTime
		appendNote := strings.TrimSpace(in.Note)
		err := tx.QueryRow(ctx, `UPDATE asset_assignments
			SET status = 'returned',
			    returned_at = $4,
			    note = CASE WHEN $5 = '' THEN note WHEN note = '' THEN $5 ELSE note || E'\n' || $5 END
			WHERE workspace = $1 AND asset_uid = $2 AND id = $3 AND status = 'active'
			RETURNING id, asset_uid, asset_name, assignee_name, assignee_email, department, seat_count, status, checked_out_at, due_return_at, returned_at, note, recorded_by`,
			in.AssetUID, targetID, retAt, appendNote,
		).Scan(
			&out.ID, &out.AssetUID, &out.AssetName, &out.AssigneeName, &out.AssigneeEmail,
			&out.Department, &out.SeatCount, &out.Status, &out.CheckedOutAt,
			&due, &ret, &out.Note, &out.RecordedBy,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAssignmentNotFound
		}
		if err != nil {
			return err
		}
		out.CheckedOutAt = out.CheckedOutAt.UTC()
		if due.Valid {
			t := due.Time.UTC()
			out.DueReturnAt = &t
		}
		if ret.Valid {
			t := ret.Time.UTC()
			out.ReturnedAt = &t
		}
		counts, err = assetCountsTx(ctx, tx, in.AssetUID)
		return err
	})
	if err != nil {
		return Assignment{}, AssetCounts{}, err
	}
	return out, counts, nil
}

// ReturnAllActive marks all active assignments for an asset returned (used on
// forced retirement so seat counts remain consistent).
func ReturnAllActive(ctx context.Context, ws database.Workspace, assetUID, note string, now time.Time) (int64, AssetCounts, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var returned int64
	var counts AssetCounts
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1 || ':asset:' || $2))`, assetUID); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `UPDATE asset_assignments
			SET status = 'returned',
			    returned_at = GREATEST($3, checked_out_at),
			    note = CASE WHEN $4 = '' THEN note WHEN note = '' THEN $4 ELSE note || E'\n' || $4 END
			WHERE workspace = $1 AND asset_uid = $2 AND status = 'active'`,
			assetUID, now.UTC(), strings.TrimSpace(note),
		)
		if err != nil {
			return err
		}
		returned, _ = res.RowsAffected()
		counts, err = assetCountsTx(ctx, tx, assetUID)
		return err
	})
	return returned, counts, err
}

// LogMaintenance appends a maintenance/renewal/audit entry for an asset.
func LogMaintenance(ctx context.Context, ws database.Workspace, in MaintenanceInput) (MaintenanceEvent, AssetCounts, error) {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Summary = strings.TrimSpace(in.Summary)
	in.PerformedBy = strings.TrimSpace(in.PerformedBy)
	if in.AssetUID == "" || in.AssetName == "" {
		return MaintenanceEvent{}, AssetCounts{}, fmt.Errorf("%w: asset uid and name are required", ErrInvalidInput)
	}
	if !ValidMaintenanceKind(in.Kind) {
		return MaintenanceEvent{}, AssetCounts{}, fmt.Errorf("%w: kind must be repair, inspection, firmware, renewal, or incident", ErrInvalidInput)
	}
	if in.Summary == "" {
		return MaintenanceEvent{}, AssetCounts{}, fmt.Errorf("%w: summary is required", ErrInvalidInput)
	}
	if in.CostCents < 0 {
		return MaintenanceEvent{}, AssetCounts{}, fmt.Errorf("%w: costCents must be >= 0", ErrInvalidInput)
	}
	performedAt := time.Now().UTC()
	if in.PerformedAt != nil && !in.PerformedAt.IsZero() {
		performedAt = in.PerformedAt.UTC()
	}
	var nextDue sql.NullTime
	if in.NextDueAt != nil && !in.NextDueAt.IsZero() {
		nextDue = sql.NullTime{Time: in.NextDueAt.UTC(), Valid: true}
	}

	id := newID("mnt")
	var out MaintenanceEvent
	var counts AssetCounts
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO asset_maintenance
			(workspace, id, asset_uid, asset_name, kind, summary, cost_cents, performed_by, performed_at, next_due_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			id, in.AssetUID, in.AssetName, in.Kind, in.Summary, in.CostCents, in.PerformedBy, performedAt, nextDue,
		); err != nil {
			return err
		}
		out = MaintenanceEvent{
			ID:          id,
			AssetUID:    in.AssetUID,
			AssetName:   in.AssetName,
			Kind:        in.Kind,
			Summary:     in.Summary,
			CostCents:   in.CostCents,
			PerformedBy: in.PerformedBy,
			PerformedAt: performedAt,
			NextDueAt:   in.NextDueAt,
		}
		var err error
		counts, err = assetCountsTx(ctx, tx, in.AssetUID)
		return err
	})
	return out, counts, err
}

// GetAssetCounts returns reconciled ledger counts for a single asset.
func GetAssetCounts(ctx context.Context, ws database.Workspace, assetUID string) (AssetCounts, error) {
	var counts AssetCounts
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		var err error
		counts, err = assetCountsTx(ctx, tx, assetUID)
		return err
	})
	return counts, err
}

func assetCountsTx(ctx context.Context, tx *database.Tx, assetUID string) (AssetCounts, error) {
	var c AssetCounts
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(SUM(CASE WHEN status = 'active' THEN seat_count ELSE 0 END), 0), COUNT(*)
		 FROM asset_assignments WHERE workspace = $1 AND asset_uid = $2`,
		assetUID,
	).Scan(&c.SeatsUsed, &c.AssignmentCount); err != nil {
		return AssetCounts{}, err
	}
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM asset_maintenance WHERE workspace = $1 AND asset_uid = $2`,
		assetUID,
	).Scan(&c.MaintenanceCount); err != nil {
		return AssetCounts{}, err
	}
	if c.SeatsUsed > 0 {
		var name, email string
		var activeRows int
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*), COALESCE(MAX(assignee_name), ''), COALESCE(MAX(assignee_email), '')
			 FROM asset_assignments WHERE workspace = $1 AND asset_uid = $2 AND status = 'active'`,
			assetUID,
		).Scan(&activeRows, &name, &email); err == nil && activeRows > 0 {
			if activeRows == 1 {
				if email != "" {
					c.PrimaryAssignee = email
				} else {
					c.PrimaryAssignee = name
				}
			} else {
				c.PrimaryAssignee = fmt.Sprintf("%d assignees (%d seats)", activeRows, c.SeatsUsed)
			}
		}
	}
	return c, nil
}

// ListAssignments returns assignment history for an asset, newest first.
func ListAssignments(ctx context.Context, ws database.Workspace, assetUID string) ([]Assignment, error) {
	rows, err := ws.Query(ctx, `SELECT id, asset_uid, asset_name, assignee_name, assignee_email, department,
		seat_count, status, checked_out_at, due_return_at, returned_at, note, recorded_by
		FROM asset_assignments
		WHERE workspace = $1 AND asset_uid = $2
		ORDER BY CASE WHEN status = 'active' THEN 0 ELSE 1 END, checked_out_at DESC, id DESC`,
		assetUID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Assignment{}
	for rows.Next() {
		var a Assignment
		var due, ret sql.NullTime
		if err := rows.Scan(
			&a.ID, &a.AssetUID, &a.AssetName, &a.AssigneeName, &a.AssigneeEmail, &a.Department,
			&a.SeatCount, &a.Status, &a.CheckedOutAt, &due, &ret, &a.Note, &a.RecordedBy,
		); err != nil {
			return nil, err
		}
		a.CheckedOutAt = a.CheckedOutAt.UTC()
		if due.Valid {
			t := due.Time.UTC()
			a.DueReturnAt = &t
		}
		if ret.Valid {
			t := ret.Time.UTC()
			a.ReturnedAt = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListMaintenance returns maintenance/renewal events for an asset, newest first.
func ListMaintenance(ctx context.Context, ws database.Workspace, assetUID string) ([]MaintenanceEvent, error) {
	rows, err := ws.Query(ctx, `SELECT id, asset_uid, asset_name, kind, summary, cost_cents, performed_by, performed_at, next_due_at
		FROM asset_maintenance
		WHERE workspace = $1 AND asset_uid = $2
		ORDER BY performed_at DESC, id DESC`,
		assetUID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []MaintenanceEvent{}
	for rows.Next() {
		var m MaintenanceEvent
		var nextDue sql.NullTime
		if err := rows.Scan(&m.ID, &m.AssetUID, &m.AssetName, &m.Kind, &m.Summary, &m.CostCents, &m.PerformedBy, &m.PerformedAt, &nextDue); err != nil {
			return nil, err
		}
		m.PerformedAt = m.PerformedAt.UTC()
		if nextDue.Valid {
			t := nextDue.Time.UTC()
			m.NextDueAt = &t
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// AllAssetCounts returns ledger summaries keyed by asset_uid for the workspace.
func AllAssetCounts(ctx context.Context, ws database.Workspace) (map[string]AssetCounts, error) {
	out := map[string]AssetCounts{}
	rows, err := ws.Query(ctx, `SELECT asset_uid,
		COALESCE(SUM(CASE WHEN status = 'active' THEN seat_count ELSE 0 END), 0),
		COUNT(*)
		FROM asset_assignments WHERE workspace = $1 GROUP BY asset_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var uid string
		var c AssetCounts
		if err := rows.Scan(&uid, &c.SeatsUsed, &c.AssignmentCount); err != nil {
			return nil, err
		}
		out[uid] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	mrows, err := ws.Query(ctx, `SELECT asset_uid, COUNT(*) FROM asset_maintenance WHERE workspace = $1 GROUP BY asset_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = mrows.Close() }()
	for mrows.Next() {
		var uid string
		var cnt int32
		if err := mrows.Scan(&uid, &cnt); err != nil {
			return nil, err
		}
		c := out[uid]
		c.MaintenanceCount = cnt
		out[uid] = c
	}
	return out, mrows.Err()
}

// UpcomingMaintenanceDue returns maintenance events with next_due_at within
// the specified horizon from now (including overdue).
func UpcomingMaintenanceDue(ctx context.Context, ws database.Workspace, now time.Time, horizonDays int) ([]MaintenanceEvent, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if horizonDays <= 0 {
		horizonDays = 60
	}
	cutoff := now.UTC().AddDate(0, 0, horizonDays)
	rows, err := ws.Query(ctx, `SELECT id, asset_uid, asset_name, kind, summary, cost_cents, performed_by, performed_at, next_due_at
		FROM asset_maintenance
		WHERE workspace = $1 AND next_due_at IS NOT NULL AND next_due_at <= $2
		ORDER BY next_due_at ASC
		LIMIT 100`,
		cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []MaintenanceEvent{}
	for rows.Next() {
		var m MaintenanceEvent
		var nextDue sql.NullTime
		if err := rows.Scan(&m.ID, &m.AssetUID, &m.AssetName, &m.Kind, &m.Summary, &m.CostCents, &m.PerformedBy, &m.PerformedAt, &nextDue); err != nil {
			return nil, err
		}
		m.PerformedAt = m.PerformedAt.UTC()
		if nextDue.Valid {
			t := nextDue.Time.UTC()
			m.NextDueAt = &t
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteAssetData deletes all assignment and maintenance rows owned by assetUID.
func DeleteAssetData(ctx context.Context, ws database.Workspace, assetUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM asset_assignments WHERE workspace = $1 AND asset_uid = $2`, assetUID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM asset_maintenance WHERE workspace = $1 AND asset_uid = $2`, assetUID); err != nil {
			return err
		}
		return nil
	})
}
