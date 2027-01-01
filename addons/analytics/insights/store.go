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

// Package insights holds every SQL statement the analytics add-on executes
// against its workspace-scoped insight_snapshots table.
package insights

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

const (
	DefaultLimit = 30
	MaxLimit     = 200
)

// Snapshot is one persisted point-in-time computation of a SavedInsight.
type Snapshot struct {
	ID            string          `json:"id"`
	InsightUID    string          `json:"insightUid"`
	InsightName   string          `json:"insightName"`
	InsightType   string          `json:"insightType"`
	HeadlineValue string          `json:"headlineValue"`
	DeltaPercent  string          `json:"deltaPercent"`
	PayloadJSON   string          `json:"-"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	CapturedAt    time.Time       `json:"capturedAt"`
}

// Store abstracts persistence operations so HTTP handlers and tests can
// swap in fakes when Postgres is unavailable.
type Store interface {
	List(ctx context.Context, ws database.Workspace, insightUID string, limit int) ([]Snapshot, error)
	Summary(ctx context.Context, ws database.Workspace) ([]Snapshot, error)
}

// PostgresStore executes queries against insight_snapshots through database.Workspace.
type PostgresStore struct{}

func (PostgresStore) List(ctx context.Context, ws database.Workspace, insightUID string, limit int) ([]Snapshot, error) {
	return List(ctx, ws, insightUID, limit)
}

func (PostgresStore) Summary(ctx context.Context, ws database.Workspace) ([]Snapshot, error) {
	return Summary(ctx, ws)
}

// NewSnapshotID builds a unique snapshot ID scoped to an insight and timestamp.
func NewSnapshotID(insightUID string, at time.Time) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%d-%s", insightUID, at.UTC().UnixMilli(), hex.EncodeToString(b[:]))
}

// Insert writes a new snapshot row into insight_snapshots.
func Insert(ctx context.Context, ws database.Workspace, s Snapshot) error {
	payload := s.PayloadJSON
	if payload == "" && len(s.Payload) > 0 {
		payload = string(s.Payload)
	}
	if payload == "" {
		payload = "{}"
	}
	if s.CapturedAt.IsZero() {
		s.CapturedAt = time.Now().UTC()
	}
	if s.ID == "" {
		s.ID = NewSnapshotID(s.InsightUID, s.CapturedAt)
	}
	_, err := ws.Exec(ctx, `INSERT INTO insight_snapshots (
		workspace, insight_uid, id, insight_name, insight_type,
		headline_value, delta_percent, payload_json, captured_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		s.InsightUID, s.ID, s.InsightName, s.InsightType,
		s.HeadlineValue, s.DeltaPercent, payload, s.CapturedAt.UTC(),
	)
	return err
}

// List returns snapshots newest first, filtered by insightUID when non-empty.
func List(ctx context.Context, ws database.Workspace, insightUID string, limit int) ([]Snapshot, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	if insightUID != "" {
		return query(ctx, ws, `SELECT insight_uid, id, insight_name, insight_type,
			headline_value, delta_percent, payload_json, captured_at
			FROM insight_snapshots
			WHERE workspace = $1 AND insight_uid = $2
			ORDER BY captured_at DESC
			LIMIT $3`, insightUID, limit)
	}
	return query(ctx, ws, `SELECT insight_uid, id, insight_name, insight_type,
		headline_value, delta_percent, payload_json, captured_at
		FROM insight_snapshots
		WHERE workspace = $1
		ORDER BY captured_at DESC
		LIMIT $2`, limit)
}

// Summary returns the latest snapshot for each SavedInsight in the workspace.
func Summary(ctx context.Context, ws database.Workspace) ([]Snapshot, error) {
	return query(ctx, ws, `SELECT DISTINCT ON (insight_uid)
		insight_uid, id, insight_name, insight_type,
		headline_value, delta_percent, payload_json, captured_at
		FROM insight_snapshots
		WHERE workspace = $1
		ORDER BY insight_uid, captured_at DESC`,
	)
}

// DeleteByInsight removes every snapshot owned by insightUID.
func DeleteByInsight(ctx context.Context, ws database.Workspace, insightUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM insight_snapshots WHERE workspace = $1 AND insight_uid = $2`, insightUID)
	return err
}

func query(ctx context.Context, ws database.Workspace, statement string, args ...any) ([]Snapshot, error) {
	rows, err := ws.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Snapshot{}
	for rows.Next() {
		var s Snapshot
		if err := rows.Scan(
			&s.InsightUID, &s.ID, &s.InsightName, &s.InsightType,
			&s.HeadlineValue, &s.DeltaPercent, &s.PayloadJSON, &s.CapturedAt,
		); err != nil {
			return nil, err
		}
		s.CapturedAt = s.CapturedAt.UTC()
		if json.Valid([]byte(s.PayloadJSON)) {
			s.Payload = json.RawMessage(s.PayloadJSON)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
