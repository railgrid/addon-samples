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

package statuspage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// NewID generates a random sortable-safe identifier for timeline updates.
func NewID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return fmt.Sprintf("upd_%d_%s", time.Now().UTC().UnixMilli(), hex.EncodeToString(b))
}

// InsertUpdate appends a timeline update row to statuspage_updates.
func InsertUpdate(ctx context.Context, ws database.Workspace, u IncidentUpdate) (IncidentUpdate, error) {
	if err := ValidateIncidentStatus(u.Status); err != nil {
		return IncidentUpdate{}, err
	}
	u.Message = strings.TrimSpace(u.Message)
	if u.Message == "" {
		return IncidentUpdate{}, fmt.Errorf("update message cannot be empty")
	}
	if strings.TrimSpace(u.Author) == "" {
		u.Author = "system"
	}
	if u.ID == "" {
		u.ID = NewID()
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	} else {
		u.CreatedAt = u.CreatedAt.UTC()
	}
	_, err := ws.Exec(ctx, `
		INSERT INTO statuspage_updates (workspace, incident_uid, incident_name, id, status, message, author, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		u.IncidentUID, u.IncidentName, u.ID, u.Status, u.Message, u.Author, u.CreatedAt,
	)
	if err != nil {
		return IncidentUpdate{}, err
	}
	return u, nil
}

// ListUpdates returns timeline updates in chronological order (oldest first).
// Filter by incidentUID and/or incidentName when non-empty.
func ListUpdates(ctx context.Context, ws database.Workspace, incidentUID, incidentName string) ([]IncidentUpdate, error) {
	rows, err := ws.Query(ctx, `
		SELECT incident_uid, incident_name, id, status, message, author, created_at
		FROM statuspage_updates
		WHERE workspace = $1
		  AND ($2 = '' OR incident_uid = $2)
		  AND ($3 = '' OR incident_name = $3)
		ORDER BY created_at ASC, id ASC`,
		incidentUID, incidentName,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []IncidentUpdate{}
	for rows.Next() {
		var u IncidentUpdate
		if err := rows.Scan(&u.IncidentUID, &u.IncidentName, &u.ID, &u.Status, &u.Message, &u.Author, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.CreatedAt = u.CreatedAt.UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

// IncidentUpdateStats returns the persisted update count and latest timestamp.
func IncidentUpdateStats(ctx context.Context, ws database.Workspace, incidentUID string) (int32, *time.Time, error) {
	var count int32
	var last *time.Time
	err := ws.QueryRow(ctx, `
		SELECT COUNT(*)::int, MAX(created_at)
		FROM statuspage_updates
		WHERE workspace = $1 AND incident_uid = $2`,
		incidentUID,
	).Scan(&count, &last)
	if err != nil {
		return 0, nil, err
	}
	if last != nil {
		u := last.UTC()
		last = &u
	}
	return count, last, nil
}

// DeleteIncidentUpdates removes every timeline update owned by incidentUID.
func DeleteIncidentUpdates(ctx context.Context, ws database.Workspace, incidentUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM statuspage_updates WHERE workspace = $1 AND incident_uid = $2`, incidentUID)
	return err
}

// UpsertDailyUptime inserts or updates a single day's uptime sample for a component.
func UpsertDailyUptime(ctx context.Context, ws database.Workspace, s DailyUptime) (DailyUptime, error) {
	day, err := ValidateUptimeSample(s.Day, s.UptimePct, s.DowntimeMinutes, s.IncidentsCount)
	if err != nil {
		return DailyUptime{}, err
	}
	s.Day = day
	_, err = ws.Exec(ctx, `
		INSERT INTO statuspage_daily_uptime (workspace, component_uid, component_name, day, uptime_pct, downtime_minutes, incidents_count)
		VALUES ($1, $2, $3, $4::date, $5, $6, $7)
		ON CONFLICT (workspace, component_uid, day) DO UPDATE SET
			component_name = EXCLUDED.component_name,
			uptime_pct = EXCLUDED.uptime_pct,
			downtime_minutes = EXCLUDED.downtime_minutes,
			incidents_count = EXCLUDED.incidents_count`,
		s.ComponentUID, s.ComponentName, s.Day, s.UptimePct, s.DowntimeMinutes, s.IncidentsCount,
	)
	if err != nil {
		return DailyUptime{}, err
	}
	return s, nil
}

// ListComponentUptime returns daily uptime samples for a component over the last
// `days` calendar days (inclusive of refDay), ordered oldest to newest.
func ListComponentUptime(ctx context.Context, ws database.Workspace, componentUID, componentName string, days int, ref time.Time) ([]DailyUptime, error) {
	if days <= 0 {
		days = 90
	}
	if days > 365 {
		days = 365
	}
	since := ref.UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	rows, err := ws.Query(ctx, `
		SELECT component_uid, component_name, to_char(day, 'YYYY-MM-DD'), uptime_pct::double precision, downtime_minutes, incidents_count
		FROM statuspage_daily_uptime
		WHERE workspace = $1
		  AND ($2 = '' OR component_uid = $2)
		  AND ($3 = '' OR component_name = $3)
		  AND day >= $4::date
		ORDER BY day ASC, component_name ASC`,
		componentUID, componentName, since,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []DailyUptime{}
	for rows.Next() {
		var s DailyUptime
		if err := rows.Scan(&s.ComponentUID, &s.ComponentName, &s.Day, &s.UptimePct, &s.DowntimeMinutes, &s.IncidentsCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListWorkspaceUptimeMap loads daily uptime rows for all components in the
// workspace over the last `days` calendar days, keyed by component UID.
func ListWorkspaceUptimeMap(ctx context.Context, ws database.Workspace, days int, ref time.Time) (map[string][]DailyUptime, error) {
	rows, err := ListComponentUptime(ctx, ws, "", "", days, ref)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]DailyUptime)
	for _, r := range rows {
		out[r.ComponentUID] = append(out[r.ComponentUID], r)
	}
	return out, nil
}

// DeleteComponentUptime removes every daily uptime sample owned by componentUID.
func DeleteComponentUptime(ctx context.Context, ws database.Workspace, componentUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM statuspage_daily_uptime WHERE workspace = $1 AND component_uid = $2`, componentUID)
	return err
}
