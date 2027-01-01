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

package triage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Entry is one row from error_triage_log.
type Entry struct {
	ID        string    `json:"id"`
	IssueUID  string    `json:"issueUID"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"createdAt"`
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating triage log id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// Record inserts an immutable audit row into error_triage_log for the workspace
// bound to ws ($1).
func Record(ctx context.Context, ws database.Workspace, issueUID, action, actor, detail string, createdAt time.Time) (Entry, error) {
	id, err := newID()
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{
		ID:        id,
		IssueUID:  issueUID,
		Action:    action,
		Actor:     actor,
		Detail:    detail,
		CreatedAt: createdAt.UTC(),
	}
	_, err = ws.Exec(ctx, `INSERT INTO error_triage_log (workspace, issue_uid, id, action, actor, detail, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		entry.IssueUID, entry.ID, entry.Action, entry.Actor, entry.Detail, entry.CreatedAt,
	)
	if err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// List returns up to limit triage log rows for issueUID, newest first.
func List(ctx context.Context, ws database.Workspace, issueUID string, limit int) ([]Entry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := ws.Query(ctx, `SELECT id, issue_uid, action, actor, detail, created_at
		FROM error_triage_log
		WHERE workspace = $1 AND issue_uid = $2
		ORDER BY created_at DESC, id DESC
		LIMIT $3`,
		issueUID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.IssueUID, &e.Action, &e.Actor, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Delete removes every triage log row owned by issueUID in ws.
// Called by the ErrorIssue reconciler before releasing its finalizer.
func Delete(ctx context.Context, ws database.Workspace, issueUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM error_triage_log WHERE workspace = $1 AND issue_uid = $2`, issueUID)
	return err
}
