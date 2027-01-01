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

package okrs

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
)

// Checkin is an immutable historical progress update on a KeyResult.
type Checkin struct {
	ID            string    `json:"id"`
	KRUID         string    `json:"krUid"`
	KRName        string    `json:"krName"`
	ObjectiveUID  string    `json:"objectiveUid"`
	ObjectiveName string    `json:"objectiveName"`
	Author        string    `json:"author"`
	PreviousValue int64     `json:"previousValue"`
	NewValue      int64     `json:"newValue"`
	ProgressPct   int       `json:"progressPct"`
	Confidence    string    `json:"confidence"`
	Note          string    `json:"note"`
	CreatedAt     time.Time `json:"createdAt"`
}

// CheckinFilter narrows ListCheckins.
type CheckinFilter struct {
	KRName        string
	KRUID         string
	ObjectiveName string
	ObjectiveUID  string
	Since         *time.Time
	Limit         int
}

func newCheckinID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "chk-" + hex.EncodeToString(b[:]), nil
}

// RecordCheckin inserts a new immutable check-in row in the workspace.
func RecordCheckin(ctx context.Context, ws database.Workspace, in Checkin) (Checkin, error) {
	if in.ID == "" {
		id, err := newCheckinID()
		if err != nil {
			return Checkin{}, err
		}
		in.ID = id
	}
	if in.Confidence == "" {
		in.Confidence = okrv1alpha1.ConfidenceMedium
	}
	if _, ok := ValidConfidence(in.Confidence); !ok {
		return Checkin{}, fmt.Errorf("confidence must be high, medium, or low")
	}
	in.ProgressPct = clampPct(in.ProgressPct)
	if in.CreatedAt.IsZero() {
		in.CreatedAt = time.Now().UTC()
	} else {
		in.CreatedAt = in.CreatedAt.UTC()
	}

	_, err := ws.Exec(ctx, `INSERT INTO okr_checkins (
			workspace, id, kr_uid, kr_name, objective_uid, objective_name,
			author, previous_value, new_value, progress_pct, confidence, note, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		in.ID, in.KRUID, in.KRName, in.ObjectiveUID, in.ObjectiveName,
		in.Author, in.PreviousValue, in.NewValue, in.ProgressPct, in.Confidence, in.Note, in.CreatedAt,
	)
	if err != nil {
		return Checkin{}, err
	}
	return in, nil
}

// ListCheckins returns check-ins matching filter, newest first.
func ListCheckins(ctx context.Context, ws database.Workspace, f CheckinFilter) ([]Checkin, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	var since any
	if f.Since != nil && !f.Since.IsZero() {
		since = f.Since.UTC()
	}
	rows, err := ws.Query(ctx, `SELECT id, kr_uid, kr_name, objective_uid, objective_name,
			author, previous_value, new_value, progress_pct, confidence, note, created_at
		FROM okr_checkins
		WHERE workspace = $1
		  AND ($2 = '' OR kr_name = $2)
		  AND ($3 = '' OR kr_uid = $3)
		  AND ($4 = '' OR objective_name = $4)
		  AND ($5 = '' OR objective_uid = $5)
		  AND ($6::timestamptz IS NULL OR created_at >= $6::timestamptz)
		ORDER BY created_at DESC, id DESC
		LIMIT $7`,
		f.KRName, f.KRUID, f.ObjectiveName, f.ObjectiveUID, since, limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Checkin{}
	for rows.Next() {
		var c Checkin
		if err := rows.Scan(
			&c.ID, &c.KRUID, &c.KRName, &c.ObjectiveUID, &c.ObjectiveName,
			&c.Author, &c.PreviousValue, &c.NewValue, &c.ProgressPct, &c.Confidence, &c.Note, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		c.CreatedAt = c.CreatedAt.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// StatsForKeyResult returns total check-in count and latest check-in timestamp for a KR UID.
func StatsForKeyResult(ctx context.Context, ws database.Workspace, krUID string) (int32, *time.Time, error) {
	var count int32
	var last sql.NullTime
	err := ws.QueryRow(ctx, `SELECT count(*)::int, max(created_at)
		FROM okr_checkins
		WHERE workspace = $1 AND kr_uid = $2`, krUID).Scan(&count, &last)
	if err != nil {
		return 0, nil, err
	}
	if !last.Valid {
		return count, nil, nil
	}
	t := last.Time.UTC()
	return count, &t, nil
}

// StatsForObjective returns the latest check-in timestamp for an Objective UID.
func StatsForObjective(ctx context.Context, ws database.Workspace, objectiveUID string) (*time.Time, error) {
	var last sql.NullTime
	err := ws.QueryRow(ctx, `SELECT max(created_at)
		FROM okr_checkins
		WHERE workspace = $1 AND objective_uid = $2`, objectiveUID).Scan(&last)
	if err != nil {
		return nil, err
	}
	if !last.Valid {
		return nil, nil
	}
	t := last.Time.UTC()
	return &t, nil
}

// CountCheckinsSince returns the number of check-ins created at or after since.
func CountCheckinsSince(ctx context.Context, ws database.Workspace, since time.Time) (int, error) {
	var count int
	err := ws.QueryRow(ctx, `SELECT count(*)::int
		FROM okr_checkins
		WHERE workspace = $1 AND created_at >= $2`, since.UTC()).Scan(&count)
	return count, err
}

// DeleteKeyResultRows removes all check-in rows for a deleted KeyResult UID.
func DeleteKeyResultRows(ctx context.Context, ws database.Workspace, krUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM okr_checkins WHERE workspace = $1 AND kr_uid = $2`, krUID)
	return err
}

// DeleteObjectiveRows removes all check-in rows for a deleted Objective UID.
func DeleteObjectiveRows(ctx context.Context, ws database.Workspace, objectiveUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM okr_checkins WHERE workspace = $1 AND objective_uid = $2`, objectiveUID)
	return err
}
