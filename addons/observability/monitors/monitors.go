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

// Package monitors handles workspace-scoped Postgres persistence for synced
// telemetry monitors. Every SQL statement runs through database.Workspace so
// $1 is always the workspace logical cluster.
package monitors

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/observability/providers"
)

// Monitor is one synced row from telemetry_monitors.
type Monitor struct {
	ID         string    `json:"id"`
	SourceUID  string    `json:"sourceUID"`
	SourceName string    `json:"sourceName"`
	MonitorID  string    `json:"monitorID"`
	Name       string    `json:"name"`
	State      string    `json:"state"`
	Service    string    `json:"service"`
	Query      string    `json:"query"`
	Message    string    `json:"message"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Filter narrows List queries.
type Filter struct {
	State   string
	Service string
	Query   string
	Limit   int
}

// StateCounts summarizes monitor totals by canonical state.
type StateCounts struct {
	Total int `json:"total"`
	Alert int `json:"alert"`
	Warn  int `json:"warn"`
	OK    int `json:"ok"`
}

// Overview is returned by GET /overview.
type Overview struct {
	Counts         StateCounts `json:"counts"`
	ActiveSilences int         `json:"activeSilences"`
	Firing         []Monitor   `json:"firing"`
}

// Store defines the operations needed by backend endpoints and MCP tools.
type Store interface {
	List(ctx context.Context, ws database.Workspace, f Filter) ([]Monitor, error)
	GetOverview(ctx context.Context, ws database.Workspace, activeSilences int) (*Overview, error)
}

// PostgresStore implements Store against Postgres via sdk/database.
type PostgresStore struct{}

// NewPostgresStore constructs a PostgresStore.
func NewPostgresStore() PostgresStore { return PostgresStore{} }

// RowID returns the stable primary-key id for a monitor belonging to a source.
func RowID(sourceUID, monitorID string) string {
	return sourceUID + ":" + monitorID
}

// ReplaceForSource replaces all monitors owned by sourceUID in a single
// transaction so readers never observe half-synced state.
func ReplaceForSource(ctx context.Context, ws database.Workspace, sourceUID, sourceName string, items []providers.Monitor) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM telemetry_monitors WHERE workspace = $1 AND source_uid = $2`, sourceUID); err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		ids := make([]string, len(items))
		monitorIDs := make([]string, len(items))
		names := make([]string, len(items))
		states := make([]string, len(items))
		services := make([]string, len(items))
		queries := make([]string, len(items))
		messages := make([]string, len(items))
		updatedAts := make([]time.Time, len(items))
		now := time.Now().UTC()
		for i, m := range items {
			ids[i] = RowID(sourceUID, m.MonitorID)
			monitorIDs[i] = m.MonitorID
			names[i] = m.Name
			states[i] = providers.NormalizeState(m.State)
			services[i] = m.Service
			queries[i] = m.Query
			messages[i] = m.Message
			ts := m.UpdatedAt.UTC()
			if ts.IsZero() {
				ts = now
			}
			updatedAts[i] = ts
		}
		_, err := tx.Exec(ctx, `INSERT INTO telemetry_monitors
			(workspace, source_uid, id, source_name, monitor_id, name, state, service, query, message, updated_at)
			SELECT $1, $2, id, $3, mid, nm, st, svc, q, msg, ts
			FROM unnest($4::text[], $5::text[], $6::text[], $7::text[], $8::text[], $9::text[], $10::text[], $11::timestamptz[])
				AS t(id, mid, nm, st, svc, q, msg, ts)`,
			sourceUID,
			sourceName,
			pq.Array(ids),
			pq.Array(monitorIDs),
			pq.Array(names),
			pq.Array(states),
			pq.Array(services),
			pq.Array(queries),
			pq.Array(messages),
			pq.Array(updatedAts),
		)
		return err
	})
}

// DeleteForSource removes all monitors owned by sourceUID. Called before the
// TelemetrySource finalizer is removed.
func DeleteForSource(ctx context.Context, ws database.Workspace, sourceUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM telemetry_monitors WHERE workspace = $1 AND source_uid = $2`, sourceUID)
	return err
}

// List returns monitors in the workspace matching Filter, firing alerts first.
func (PostgresStore) List(ctx context.Context, ws database.Workspace, f Filter) ([]Monitor, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	state := strings.TrimSpace(f.State)
	if state != "" {
		state = providers.NormalizeState(state)
	}
	service := strings.TrimSpace(f.Service)
	pattern := ""
	if q := strings.TrimSpace(f.Query); q != "" {
		pattern = "%" + strings.ToLower(q) + "%"
	}
	rows, err := ws.Query(ctx, `SELECT id, source_uid, source_name, monitor_id, name, state, service, query, message, updated_at
		FROM telemetry_monitors
		WHERE workspace = $1
		  AND ($2 = '' OR state = $2)
		  AND ($3 = '' OR LOWER(service) = LOWER($3))
		  AND ($4 = '' OR LOWER(name) LIKE $4 OR LOWER(message) LIKE $4 OR LOWER(service) LIKE $4 OR LOWER(query) LIKE $4)
		ORDER BY CASE state WHEN 'Alert' THEN 0 WHEN 'Warn' THEN 1 ELSE 2 END, updated_at DESC, name ASC
		LIMIT $5`, state, service, pattern, f.Limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Monitor{}
	for rows.Next() {
		var m Monitor
		if err := rows.Scan(&m.ID, &m.SourceUID, &m.SourceName, &m.MonitorID, &m.Name, &m.State, &m.Service, &m.Query, &m.Message, &m.UpdatedAt); err != nil {
			return nil, err
		}
		m.UpdatedAt = m.UpdatedAt.UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetOverview returns state counts and up to 10 firing/alert highlights.
func (s PostgresStore) GetOverview(ctx context.Context, ws database.Workspace, activeSilences int) (*Overview, error) {
	rows, err := ws.Query(ctx, `SELECT state, COUNT(*) FROM telemetry_monitors WHERE workspace = $1 GROUP BY state`)
	if err != nil {
		return nil, fmt.Errorf("count monitors: %w", err)
	}
	var counts StateCounts
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			_ = rows.Close()
			return nil, err
		}
		switch providers.NormalizeState(state) {
		case providers.StateAlert:
			counts.Alert += n
		case providers.StateWarn:
			counts.Warn += n
		default:
			counts.OK += n
		}
		counts.Total += n
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	firing, err := s.List(ctx, ws, Filter{State: providers.StateAlert, Limit: 10})
	if err != nil {
		return nil, err
	}
	return &Overview{
		Counts:         counts,
		ActiveSilences: activeSilences,
		Firing:         firing,
	}, nil
}
