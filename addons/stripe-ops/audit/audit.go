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

// Package audit stores and retrieves workspace-scoped RefundRequest audit
// events in Postgres. Every SQL statement runs through a database.Workspace
// so $1 is always the caller's or reconciler's workspace.
package audit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

const (
	EventRequested         = "requested"
	EventApprovedAndIssued = "approved_and_issued"
	EventRejected          = "rejected"
	EventFailed            = "failed"
	EventPolicyBlocked     = "policy_blocked"
)

// Event is one immutable row in refund_audit_events.
type Event struct {
	ID        string    `json:"id"`
	ObjectUID string    `json:"objectUID"`
	EventType string    `json:"eventType"`
	Actor     string    `json:"actor"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"createdAt"`
}

// NewID generates a random hex identifier suitable for (workspace, id).
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating audit event id: %w", err)
	}
	return "evt_" + hex.EncodeToString(b[:]), nil
}

// Append records an audit event for the RefundRequest identified by objectUID.
func Append(ctx context.Context, ws database.Workspace, objectUID, eventType, actor, detail string) (Event, error) {
	id, err := NewID()
	if err != nil {
		return Event{}, err
	}
	now := time.Now().UTC()
	evt := Event{
		ID:        id,
		ObjectUID: objectUID,
		EventType: strings.TrimSpace(eventType),
		Actor:     strings.TrimSpace(actor),
		Detail:    strings.TrimSpace(detail),
		CreatedAt: now,
	}
	if evt.Actor == "" {
		evt.Actor = "system"
	}
	err = ws.QueryRow(ctx, `INSERT INTO refund_audit_events
		(workspace, object_uid, id, event_type, actor, detail, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at`,
		evt.ObjectUID, evt.ID, evt.EventType, evt.Actor, evt.Detail, evt.CreatedAt,
	).Scan(&evt.CreatedAt)
	if err != nil {
		return Event{}, err
	}
	return evt, nil
}

// List returns every audit event for objectUID in chronological order.
func List(ctx context.Context, ws database.Workspace, objectUID string) ([]Event, error) {
	rows, err := ws.Query(ctx, `SELECT id, object_uid, event_type, actor, detail, created_at
		FROM refund_audit_events
		WHERE workspace = $1 AND object_uid = $2
		ORDER BY created_at ASC, id ASC`, objectUID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	events := []Event{}
	for rows.Next() {
		var evt Event
		if err := rows.Scan(&evt.ID, &evt.ObjectUID, &evt.EventType, &evt.Actor, &evt.Detail, &evt.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, evt)
	}
	return events, rows.Err()
}

// Delete removes every audit event owned by objectUID in the workspace.
func Delete(ctx context.Context, ws database.Workspace, objectUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM refund_audit_events WHERE workspace = $1 AND object_uid = $2`, objectUID)
	return err
}
