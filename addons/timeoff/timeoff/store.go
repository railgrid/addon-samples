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

package timeoff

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

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

// lockEmployee acquires a Postgres transaction-scoped advisory lock keyed by
// (workspace, employeeUID) so concurrent leave requests/decisions/adjustments
// for the same employee serialize cleanly and cannot double-book or overdraft.
func lockEmployee(ctx context.Context, tx *database.Tx, employeeUID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':timeoff:' || $2, 0))`, employeeUID)
	return err
}

// employeeTotalsTx computes live integer-hour totals inside an active tx.
func employeeTotalsTx(ctx context.Context, tx *database.Tx, employeeUID string, today time.Time) (EmployeeTotals, error) {
	var totals EmployeeTotals
	todayStr := FormatDate(today)
	err := tx.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'approved' THEN hours ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'pending' THEN hours ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'approved' AND end_date >= $3::date THEN 1 ELSE 0 END), 0)
		FROM leave_requests
		WHERE workspace = $1 AND employee_uid = $2
	`, employeeUID, todayStr).Scan(
		&totals.UsedHours,
		&totals.PendingHours,
		&totals.PendingRequestCount,
		&totals.UpcomingRequestCount,
	)
	if err != nil {
		return EmployeeTotals{}, err
	}
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(delta_hours), 0)
		FROM leave_ledger
		WHERE workspace = $1 AND employee_uid = $2 AND kind IN ('adjustment', 'accrual', 'carryover')
	`, employeeUID).Scan(&totals.AdjustedHours)
	if err != nil {
		return EmployeeTotals{}, err
	}
	return totals, nil
}

// GetEmployeeTotals returns live integer-hour totals for one employee.
func GetEmployeeTotals(ctx context.Context, ws database.Workspace, employeeUID string, asOf time.Time) (EmployeeTotals, error) {
	var out EmployeeTotals
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		var err error
		out, err = employeeTotalsTx(ctx, tx, employeeUID, asOf)
		return err
	})
	return out, err
}

// AllEmployeeTotals returns live totals grouped by employee_uid in two queries.
func AllEmployeeTotals(ctx context.Context, ws database.Workspace, asOf time.Time) (map[string]EmployeeTotals, error) {
	out := map[string]EmployeeTotals{}
	todayStr := FormatDate(asOf)

	rows, err := ws.Query(ctx, `
		SELECT
			employee_uid,
			COALESCE(SUM(CASE WHEN status = 'approved' THEN hours ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'pending' THEN hours ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'approved' AND end_date >= $2::date THEN 1 ELSE 0 END), 0)
		FROM leave_requests
		WHERE workspace = $1
		GROUP BY employee_uid
	`, todayStr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var uid string
		var t EmployeeTotals
		if err := rows.Scan(&uid, &t.UsedHours, &t.PendingHours, &t.PendingRequestCount, &t.UpcomingRequestCount); err != nil {
			return nil, err
		}
		out[uid] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	lrows, err := ws.Query(ctx, `
		SELECT employee_uid, COALESCE(SUM(delta_hours), 0)
		FROM leave_ledger
		WHERE workspace = $1 AND kind IN ('adjustment', 'accrual', 'carryover')
		GROUP BY employee_uid
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lrows.Close() }()
	for lrows.Next() {
		var uid string
		var adj int32
		if err := lrows.Scan(&uid, &adj); err != nil {
			return nil, err
		}
		t := out[uid]
		t.AdjustedHours = adj
		out[uid] = t
	}
	if err := lrows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPolicyTotals returns pending request count and approved hours starting in year.
func GetPolicyTotals(ctx context.Context, ws database.Workspace, policyName string, year int) (PolicyTotals, error) {
	yearStart := fmt.Sprintf("%04d-01-01", year)
	yearEnd := fmt.Sprintf("%04d-12-31", year)
	var out PolicyTotals
	err := ws.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'approved' AND start_date >= $3::date AND start_date <= $4::date THEN hours ELSE 0 END), 0)
		FROM leave_requests
		WHERE workspace = $1 AND policy_name = $2
	`, policyName, yearStart, yearEnd).Scan(&out.PendingCount, &out.ApprovedHoursYTD)
	return out, err
}

// AllPolicyTotals returns policy stats grouped by policy_name.
func AllPolicyTotals(ctx context.Context, ws database.Workspace, year int) (map[string]PolicyTotals, error) {
	yearStart := fmt.Sprintf("%04d-01-01", year)
	yearEnd := fmt.Sprintf("%04d-12-31", year)
	rows, err := ws.Query(ctx, `
		SELECT
			policy_name,
			COALESCE(SUM(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'approved' AND start_date >= $2::date AND start_date <= $3::date THEN hours ELSE 0 END), 0)
		FROM leave_requests
		WHERE workspace = $1
		GROUP BY policy_name
	`, yearStart, yearEnd)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]PolicyTotals{}
	for rows.Next() {
		var name string
		var t PolicyTotals
		if err := rows.Scan(&name, &t.PendingCount, &t.ApprovedHoursYTD); err != nil {
			return nil, err
		}
		out[name] = t
	}
	return out, rows.Err()
}

// RequestLeave validates dates, working days, overlap, and balance under a
// per-employee advisory lock. Auto-approves and appends a usage ledger entry
// when !policy.RequiresApproval.
func RequestLeave(ctx context.Context, ws database.Workspace, in RequestLeaveInput) (LeaveRequest, BalanceSummary, error) {
	if in.Employee.UID == "" {
		return LeaveRequest{}, BalanceSummary{}, fmt.Errorf("%w: employee UID is required", ErrInvalidInput)
	}
	if !in.Policy.Active {
		return LeaveRequest{}, BalanceSummary{}, fmt.Errorf("%w: policy %q is inactive", ErrPolicyInactive, in.Policy.Name)
	}
	start, err := ParseDate(in.StartDate)
	if err != nil {
		return LeaveRequest{}, BalanceSummary{}, err
	}
	end, err := ParseDate(in.EndDate)
	if err != nil {
		return LeaveRequest{}, BalanceSummary{}, err
	}
	hours, err := WorkingHours(start, end, in.Policy.Holidays, in.Hours)
	if err != nil {
		return LeaveRequest{}, BalanceSummary{}, err
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if in.EnforceMinNotice && in.Policy.MinNoticeDays > 0 {
		remaining := NoticeDaysRemaining(now, start)
		if remaining < in.Policy.MinNoticeDays {
			return LeaveRequest{}, BalanceSummary{}, fmt.Errorf("%w: policy %q requires %d days notice (got %d)", ErrMinNotice, in.Policy.Name, in.Policy.MinNoticeDays, remaining)
		}
	}

	reqID := strings.TrimSpace(in.ID)
	if reqID == "" {
		reqID = newID("lr")
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) > 2000 {
		reason = reason[:2000]
	}

	status := StatusPending
	var decisionNote, decidedBy string
	var decidedAt *time.Time
	if !in.Policy.RequiresApproval {
		status = StatusApproved
		decisionNote = "Auto-approved by policy"
		decidedBy = "auto-policy"
		t := now
		decidedAt = &t
	}

	var created LeaveRequest
	var summary BalanceSummary
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockEmployee(ctx, tx, in.Employee.UID); err != nil {
			return err
		}

		// Overlap guard against pending and approved requests for this employee.
		var conflictID string
		var conflictStart, conflictEnd time.Time
		overlapErr := tx.QueryRow(ctx, `
			SELECT id, start_date, end_date
			FROM leave_requests
			WHERE workspace = $1
			  AND employee_uid = $2
			  AND status IN ('pending', 'approved')
			  AND start_date <= $4::date
			  AND end_date >= $3::date
			LIMIT 1
		`, in.Employee.UID, FormatDate(start), FormatDate(end)).Scan(&conflictID, &conflictStart, &conflictEnd)
		if overlapErr == nil {
			return fmt.Errorf("%w: overlaps existing request %s (%s to %s)", ErrOverlap, conflictID, FormatDate(conflictStart), FormatDate(conflictEnd))
		}
		if !errors.Is(overlapErr, sql.ErrNoRows) {
			return overlapErr
		}

		// Balance overdraft guard.
		totals, err := employeeTotalsTx(ctx, tx, in.Employee.UID, now)
		if err != nil {
			return err
		}
		current := ComputeBalance(in.Employee.StartingHours, in.Employee.AccruedHours, totals)
		minAllowed := -in.Policy.MaxNegativeHours
		if current.AvailableHours-hours < minAllowed {
			return fmt.Errorf("%w: available %dh, requested %dh, max negative -%dh", ErrInsufficientBalance, current.AvailableHours, hours, in.Policy.MaxNegativeHours)
		}

		if decidedAt != nil {
			err = tx.QueryRow(ctx, `
				INSERT INTO leave_requests (
					workspace, id, employee_uid, employee_name, employee_email,
					department, policy_name, leave_type, start_date, end_date,
					hours, status, reason, decision_note, decided_by, decided_at, created_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::date,$10::date,$11,$12,$13,$14,$15,$16,$17)
				RETURNING created_at
			`,
				reqID, in.Employee.UID, in.Employee.EmployeeName, in.Employee.EmployeeEmail,
				in.Employee.Department, in.Policy.Name, in.Policy.LeaveType, FormatDate(start), FormatDate(end),
				hours, status, reason, decisionNote, decidedBy, *decidedAt, now,
			).Scan(&created.CreatedAt)
		} else {
			err = tx.QueryRow(ctx, `
				INSERT INTO leave_requests (
					workspace, id, employee_uid, employee_name, employee_email,
					department, policy_name, leave_type, start_date, end_date,
					hours, status, reason, decision_note, decided_by, created_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::date,$10::date,$11,$12,$13,$14,$15,$16)
				RETURNING created_at
			`,
				reqID, in.Employee.UID, in.Employee.EmployeeName, in.Employee.EmployeeEmail,
				in.Employee.Department, in.Policy.Name, in.Policy.LeaveType, FormatDate(start), FormatDate(end),
				hours, status, reason, decisionNote, decidedBy, now,
			).Scan(&created.CreatedAt)
		}
		if err != nil {
			return err
		}

		if status == StatusApproved {
			ledgerID := newID("lg")
			note := fmt.Sprintf("Auto-approved %s to %s (%s)", FormatDate(start), FormatDate(end), in.Policy.Name)
			_, err = tx.Exec(ctx, `
				INSERT INTO leave_ledger (
					workspace, id, employee_uid, employee_name, request_id,
					kind, delta_hours, note, recorded_by, created_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			`, ledgerID, in.Employee.UID, in.Employee.EmployeeName, reqID,
				LedgerUsage, -hours, note, decidedBy, now)
			if err != nil {
				return err
			}
		}

		created.ID = reqID
		created.EmployeeUID = in.Employee.UID
		created.EmployeeName = in.Employee.EmployeeName
		created.EmployeeEmail = in.Employee.EmployeeEmail
		created.Department = in.Employee.Department
		created.PolicyName = in.Policy.Name
		created.LeaveType = in.Policy.LeaveType
		created.StartDate = FormatDate(start)
		created.EndDate = FormatDate(end)
		created.Hours = hours
		created.Status = status
		created.Reason = reason
		created.DecisionNote = decisionNote
		created.DecidedBy = decidedBy
		created.DecidedAt = decidedAt

		updatedTotals, err := employeeTotalsTx(ctx, tx, in.Employee.UID, now)
		if err != nil {
			return err
		}
		summary = ComputeBalance(in.Employee.StartingHours, in.Employee.AccruedHours, updatedTotals)
		return nil
	})
	return created, summary, err
}

// DecideLeave approves or denies a pending leave request atomically under
// advisory lock protection, inserting a usage ledger entry on approval.
func DecideLeave(ctx context.Context, ws database.Workspace, in DecideLeaveInput) (LeaveRequest, BalanceSummary, error) {
	decision := strings.ToLower(strings.TrimSpace(in.Decision))
	var targetStatus string
	switch decision {
	case "approve", "approved":
		targetStatus = StatusApproved
	case "deny", "denied":
		targetStatus = StatusDenied
	default:
		return LeaveRequest{}, BalanceSummary{}, fmt.Errorf("%w: decision must be \"approve\" or \"deny\"", ErrInvalidInput)
	}
	if strings.TrimSpace(in.RequestID) == "" {
		return LeaveRequest{}, BalanceSummary{}, fmt.Errorf("%w: requestId is required", ErrInvalidInput)
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	note := strings.TrimSpace(in.DecisionNote)
	if len(note) > 2000 {
		note = note[:2000]
	}

	var updated LeaveRequest
	var summary BalanceSummary
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockEmployee(ctx, tx, in.Employee.UID); err != nil {
			return err
		}
		var startDate, endDate time.Time
		err := tx.QueryRow(ctx, `
			SELECT id, employee_uid, employee_name, employee_email, department,
			       policy_name, leave_type, start_date, end_date, hours, status, reason, created_at
			FROM leave_requests
			WHERE workspace = $1 AND id = $2 AND employee_uid = $3
			FOR UPDATE
		`, in.RequestID, in.Employee.UID).Scan(
			&updated.ID, &updated.EmployeeUID, &updated.EmployeeName, &updated.EmployeeEmail, &updated.Department,
			&updated.PolicyName, &updated.LeaveType, &startDate, &endDate, &updated.Hours, &updated.Status, &updated.Reason, &updated.CreatedAt,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: leave request %q not found", ErrNotFound, in.RequestID)
		}
		if err != nil {
			return err
		}
		if updated.Status != StatusPending {
			return fmt.Errorf("%w: request %s is %s, not pending", ErrInvalidTransition, updated.ID, updated.Status)
		}
		updated.StartDate = FormatDate(startDate)
		updated.EndDate = FormatDate(endDate)

		if targetStatus == StatusApproved {
			// Defense in depth: ensure no overlapping approved request exists.
			var conflictID string
			overlapErr := tx.QueryRow(ctx, `
				SELECT id
				FROM leave_requests
				WHERE workspace = $1
				  AND employee_uid = $2
				  AND id <> $3
				  AND status = 'approved'
				  AND start_date <= $5::date
				  AND end_date >= $4::date
				LIMIT 1
			`, in.Employee.UID, updated.ID, updated.StartDate, updated.EndDate).Scan(&conflictID)
			if overlapErr == nil {
				return fmt.Errorf("%w: conflicts with already approved request %s", ErrOverlap, conflictID)
			}
			if !errors.Is(overlapErr, sql.ErrNoRows) {
				return overlapErr
			}

			// Re-verify balance (this request's hours are already inside pendingHours).
			totals, err := employeeTotalsTx(ctx, tx, in.Employee.UID, now)
			if err != nil {
				return err
			}
			current := ComputeBalance(in.Employee.StartingHours, in.Employee.AccruedHours, totals)
			if current.AvailableHours < -in.Policy.MaxNegativeHours {
				return fmt.Errorf("%w: available %dh is below max negative -%dh", ErrInsufficientBalance, current.AvailableHours, in.Policy.MaxNegativeHours)
			}
		}

		_, err = tx.Exec(ctx, `
			UPDATE leave_requests
			SET status = $3, decision_note = $4, decided_by = $5, decided_at = $6
			WHERE workspace = $1 AND id = $2
		`, updated.ID, targetStatus, note, in.DecidedBy, now)
		if err != nil {
			return err
		}

		if targetStatus == StatusApproved {
			ledgerID := newID("lg")
			ledgerNote := fmt.Sprintf("Approved %s to %s (%s)", updated.StartDate, updated.EndDate, updated.PolicyName)
			if note != "" {
				ledgerNote += " — " + note
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO leave_ledger (
					workspace, id, employee_uid, employee_name, request_id,
					kind, delta_hours, note, recorded_by, created_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			`, ledgerID, updated.EmployeeUID, updated.EmployeeName, updated.ID,
				LedgerUsage, -updated.Hours, ledgerNote, in.DecidedBy, now)
			if err != nil {
				return err
			}
		}

		updated.Status = targetStatus
		updated.DecisionNote = note
		updated.DecidedBy = in.DecidedBy
		t := now
		updated.DecidedAt = &t

		updatedTotals, err := employeeTotalsTx(ctx, tx, in.Employee.UID, now)
		if err != nil {
			return err
		}
		summary = ComputeBalance(in.Employee.StartingHours, in.Employee.AccruedHours, updatedTotals)
		return nil
	})
	return updated, summary, err
}

// CancelLeave cancels a pending or approved leave request. If the request was
// approved, an immutable refund row is appended to leave_ledger atomically.
func CancelLeave(ctx context.Context, ws database.Workspace, in CancelLeaveInput) (LeaveRequest, BalanceSummary, error) {
	if strings.TrimSpace(in.RequestID) == "" {
		return LeaveRequest{}, BalanceSummary{}, fmt.Errorf("%w: requestId is required", ErrInvalidInput)
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	note := strings.TrimSpace(in.Note)
	if len(note) > 2000 {
		note = note[:2000]
	}

	var updated LeaveRequest
	var summary BalanceSummary
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockEmployee(ctx, tx, in.Employee.UID); err != nil {
			return err
		}
		var startDate, endDate time.Time
		err := tx.QueryRow(ctx, `
			SELECT id, employee_uid, employee_name, employee_email, department,
			       policy_name, leave_type, start_date, end_date, hours, status, reason, created_at
			FROM leave_requests
			WHERE workspace = $1 AND id = $2 AND employee_uid = $3
			FOR UPDATE
		`, in.RequestID, in.Employee.UID).Scan(
			&updated.ID, &updated.EmployeeUID, &updated.EmployeeName, &updated.EmployeeEmail, &updated.Department,
			&updated.PolicyName, &updated.LeaveType, &startDate, &endDate, &updated.Hours, &updated.Status, &updated.Reason, &updated.CreatedAt,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: leave request %q not found", ErrNotFound, in.RequestID)
		}
		if err != nil {
			return err
		}
		if updated.Status != StatusPending && updated.Status != StatusApproved {
			return fmt.Errorf("%w: cannot cancel request %s in status %s", ErrInvalidTransition, updated.ID, updated.Status)
		}
		wasApproved := updated.Status == StatusApproved
		updated.StartDate = FormatDate(startDate)
		updated.EndDate = FormatDate(endDate)

		_, err = tx.Exec(ctx, `
			UPDATE leave_requests
			SET status = 'cancelled', decision_note = $3, decided_by = $4, decided_at = $5
			WHERE workspace = $1 AND id = $2
		`, updated.ID, note, in.CancelledBy, now)
		if err != nil {
			return err
		}

		if wasApproved {
			ledgerID := newID("lg")
			ledgerNote := fmt.Sprintf("Refund for cancelled leave %s to %s", updated.StartDate, updated.EndDate)
			if note != "" {
				ledgerNote += " — " + note
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO leave_ledger (
					workspace, id, employee_uid, employee_name, request_id,
					kind, delta_hours, note, recorded_by, created_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			`, ledgerID, updated.EmployeeUID, updated.EmployeeName, updated.ID,
				LedgerRefund, updated.Hours, ledgerNote, in.CancelledBy, now)
			if err != nil {
				return err
			}
		}

		updated.Status = StatusCancelled
		updated.DecisionNote = note
		updated.DecidedBy = in.CancelledBy
		t := now
		updated.DecidedAt = &t

		updatedTotals, err := employeeTotalsTx(ctx, tx, in.Employee.UID, now)
		if err != nil {
			return err
		}
		summary = ComputeBalance(in.Employee.StartingHours, in.Employee.AccruedHours, updatedTotals)
		return nil
	})
	return updated, summary, err
}

// AdjustBalance records an immutable adjustment, accrual, or carryover entry
// in leave_ledger.
func AdjustBalance(ctx context.Context, ws database.Workspace, in AdjustBalanceInput) (LedgerEntry, BalanceSummary, error) {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	switch kind {
	case LedgerAdjustment, LedgerAccrual, LedgerCarryover:
	default:
		return LedgerEntry{}, BalanceSummary{}, fmt.Errorf("%w: kind must be adjustment, accrual, or carryover", ErrInvalidInput)
	}
	if in.DeltaHours == 0 || in.DeltaHours < -2080 || in.DeltaHours > 2080 {
		return LedgerEntry{}, BalanceSummary{}, fmt.Errorf("%w: deltaHours must be non-zero and within [-2080, 2080]", ErrInvalidInput)
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	entryID := strings.TrimSpace(in.ID)
	if entryID == "" {
		entryID = newID("lg")
	}
	note := strings.TrimSpace(in.Note)
	if len(note) > 2000 {
		note = note[:2000]
	}

	var entry LedgerEntry
	var summary BalanceSummary
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockEmployee(ctx, tx, in.Employee.UID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO leave_ledger (
				workspace, id, employee_uid, employee_name, request_id,
				kind, delta_hours, note, recorded_by, created_at
			) VALUES ($1,$2,$3,$4,NULL,$5,$6,$7,$8,$9)
			RETURNING created_at
		`, entryID, in.Employee.UID, in.Employee.EmployeeName, kind, in.DeltaHours, note, in.RecordedBy, now).Scan(&entry.CreatedAt)
		if err != nil {
			return err
		}
		entry.ID = entryID
		entry.EmployeeUID = in.Employee.UID
		entry.EmployeeName = in.Employee.EmployeeName
		entry.Kind = kind
		entry.DeltaHours = in.DeltaHours
		entry.Note = note
		entry.RecordedBy = in.RecordedBy

		totals, err := employeeTotalsTx(ctx, tx, in.Employee.UID, now)
		if err != nil {
			return err
		}
		summary = ComputeBalance(in.Employee.StartingHours, in.Employee.AccruedHours, totals)
		return nil
	})
	return entry, summary, err
}

// ListRequests queries leave_requests matching filter.
func ListRequests(ctx context.Context, ws database.Workspace, f RequestFilter) ([]LeaveRequest, error) {
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	var fromArg, toArg any
	if f.From != "" {
		if _, err := ParseDate(f.From); err != nil {
			return nil, err
		}
		fromArg = f.From
	}
	if f.To != "" {
		if _, err := ParseDate(f.To); err != nil {
			return nil, err
		}
		toArg = f.To
	}
	rows, err := ws.Query(ctx, `
		SELECT id, employee_uid, employee_name, employee_email, department,
		       policy_name, leave_type, start_date, end_date, hours, status,
		       reason, decision_note, decided_by, decided_at, created_at
		FROM leave_requests
		WHERE workspace = $1
		  AND ($2 = '' OR employee_uid = $2)
		  AND ($3 = '' OR policy_name = $3)
		  AND ($4 = '' OR department = $4)
		  AND ($5 = '' OR status = $5)
		  AND ($6::date IS NULL OR end_date >= $6::date)
		  AND ($7::date IS NULL OR start_date <= $7::date)
		ORDER BY start_date ASC, created_at ASC
		LIMIT $8
	`, f.EmployeeUID, f.PolicyName, f.Department, f.Status, fromArg, toArg, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []LeaveRequest{}
	for rows.Next() {
		var r LeaveRequest
		var startDate, endDate time.Time
		var decidedAt sql.NullTime
		if err := rows.Scan(
			&r.ID, &r.EmployeeUID, &r.EmployeeName, &r.EmployeeEmail, &r.Department,
			&r.PolicyName, &r.LeaveType, &startDate, &endDate, &r.Hours, &r.Status,
			&r.Reason, &r.DecisionNote, &r.DecidedBy, &decidedAt, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		r.StartDate = FormatDate(startDate)
		r.EndDate = FormatDate(endDate)
		r.CreatedAt = r.CreatedAt.UTC()
		if decidedAt.Valid {
			t := decidedAt.Time.UTC()
			r.DecidedAt = &t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListLedger returns immutable ledger entries for one employee, newest first.
func ListLedger(ctx context.Context, ws database.Workspace, employeeUID string, limit int) ([]LedgerEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := ws.Query(ctx, `
		SELECT id, employee_uid, employee_name, request_id, kind, delta_hours, note, recorded_by, created_at
		FROM leave_ledger
		WHERE workspace = $1 AND ($2 = '' OR employee_uid = $2)
		ORDER BY created_at DESC, id DESC
		LIMIT $3
	`, employeeUID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []LedgerEntry{}
	for rows.Next() {
		var e LedgerEntry
		var reqID sql.NullString
		if err := rows.Scan(&e.ID, &e.EmployeeUID, &e.EmployeeName, &reqID, &e.Kind, &e.DeltaHours, &e.Note, &e.RecordedBy, &e.CreatedAt); err != nil {
			return nil, err
		}
		if reqID.Valid {
			v := reqID.String
			e.RequestID = &v
		}
		e.CreatedAt = e.CreatedAt.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// LedgerSum returns SUM(delta_hours) for an employee (audit check invariant:
// equals adjustedHours - usedHours).
func LedgerSum(ctx context.Context, ws database.Workspace, employeeUID string) (int32, error) {
	var sum int32
	err := ws.QueryRow(ctx, `
		SELECT COALESCE(SUM(delta_hours), 0)
		FROM leave_ledger
		WHERE workspace = $1 AND employee_uid = $2
	`, employeeUID).Scan(&sum)
	return sum, err
}

// DeleteEmployeeData deletes all ledger and request rows belonging to employeeUID.
func DeleteEmployeeData(ctx context.Context, ws database.Workspace, employeeUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM leave_ledger WHERE workspace = $1 AND employee_uid = $2`, employeeUID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM leave_requests WHERE workspace = $1 AND employee_uid = $2`, employeeUID)
		return err
	})
}

// DeletePolicyData deletes leave_requests for policyName and any ledger rows
// referencing those requests.
func DeletePolicyData(ctx context.Context, ws database.Workspace, policyName string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `
			DELETE FROM leave_ledger
			WHERE workspace = $1 AND request_id IN (
				SELECT id FROM leave_requests WHERE workspace = $1 AND policy_name = $2
			)
		`, policyName); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM leave_requests WHERE workspace = $1 AND policy_name = $2`, policyName)
		return err
	})
}
