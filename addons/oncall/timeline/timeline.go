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

// Package timeline stores and queries workspace-scoped incident timeline events
// in the incident_timeline Postgres table (migrations/0001_create_incident_timeline.sql).
// Every statement runs through database.Workspace so $1 is always the workspace.
package timeline

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

const (
	EventCreated      = "created"
	EventAcknowledged = "acknowledged"
	EventEscalated    = "escalated"
	EventResolved     = "resolved"
	EventNote         = "note"
	EventPostmortem   = "postmortem"
)

// Event is one immutable row in incident_timeline.
type Event struct {
	ID          string    `json:"id"`
	IncidentUID string    `json:"incidentUID"`
	EventType   string    `json:"eventType"`
	Actor       string    `json:"actor"`
	Message     string    `json:"message"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Store abstracts timeline persistence so HTTP handlers and tools can be tested
// without a live Postgres instance.
type Store interface {
	List(ctx context.Context, workspace, incidentUID string, limit int) ([]Event, error)
	Append(ctx context.Context, workspace string, ev Event) (Event, error)
	DeleteForIncident(ctx context.Context, workspace, incidentUID string) error
}

// DBStore adapts *database.DB to Store.
type DBStore struct {
	DB *database.DB
}

// List implements Store.
func (s DBStore) List(ctx context.Context, workspace, incidentUID string, limit int) ([]Event, error) {
	return List(ctx, s.DB.Workspace(workspace), incidentUID, limit)
}

// Append implements Store.
func (s DBStore) Append(ctx context.Context, workspace string, ev Event) (Event, error) {
	return Append(ctx, s.DB.Workspace(workspace), ev)
}

// DeleteForIncident implements Store.
func (s DBStore) DeleteForIncident(ctx context.Context, workspace, incidentUID string) error {
	return DeleteForIncident(ctx, s.DB.Workspace(workspace), incidentUID)
}

// EnsureCreated inserts a deterministic initial timeline event for an incident.
// Re-running it for the same incident UID is a no-op.
func EnsureCreated(ctx context.Context, ws database.Workspace, incidentUID, actor, message string, createdAt time.Time) error {
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	} else {
		createdAt = createdAt.UTC()
	}
	id := "created-" + incidentUID
	_, err := ws.Exec(ctx, `
		INSERT INTO incident_timeline (workspace, incident_uid, id, event_type, actor, message, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (workspace, id) DO NOTHING`,
		incidentUID, id, EventCreated, actor, message, createdAt)
	return err
}

// Append inserts a new timeline row and returns it with populated ID and timestamp.
func Append(ctx context.Context, ws database.Workspace, ev Event) (Event, error) {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	} else {
		ev.CreatedAt = ev.CreatedAt.UTC()
	}
	if ev.Actor == "" {
		ev.Actor = "unknown"
	}
	_, err := ws.Exec(ctx, `
		INSERT INTO incident_timeline (workspace, incident_uid, id, event_type, actor, message, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ev.IncidentUID, ev.ID, ev.EventType, ev.Actor, ev.Message, ev.CreatedAt)
	if err != nil {
		return Event{}, err
	}
	return ev, nil
}

// List returns timeline events for a workspace. When incidentUID is non-empty,
// events are returned oldest-first for reading an incident's chronology;
// otherwise the latest events across the workspace are returned newest-first.
func List(ctx context.Context, ws database.Workspace, incidentUID string, limit int) ([]Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		statement string
		args      []any
	)
	if incidentUID != "" {
		statement = `SELECT id, incident_uid, event_type, actor, message, created_at
			FROM incident_timeline
			WHERE workspace = $1 AND incident_uid = $2
			ORDER BY created_at ASC, id ASC
			LIMIT $3`
		args = []any{incidentUID, limit}
	} else {
		statement = `SELECT id, incident_uid, event_type, actor, message, created_at
			FROM incident_timeline
			WHERE workspace = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2`
		args = []any{limit}
	}
	rows, err := ws.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Event{}
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.ID, &ev.IncidentUID, &ev.EventType, &ev.Actor, &ev.Message, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.CreatedAt = ev.CreatedAt.UTC()
		out = append(out, ev)
	}
	return out, rows.Err()
}

// DeleteForIncident deletes all timeline rows belonging to incidentUID in the workspace.
func DeleteForIncident(ctx context.Context, ws database.Workspace, incidentUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM incident_timeline WHERE workspace = $1 AND incident_uid = $2`, incidentUID)
	return err
}
