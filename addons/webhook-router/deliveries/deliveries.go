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

// Package deliveries holds every SQL statement the webhook-router add-on makes
// against its workspace-scoped Postgres table (webhook_deliveries). Every
// statement runs through database.Workspace so $1 is always the workspace.
package deliveries

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Delivery status values stored in webhook_deliveries.status.
const (
	StatusDelivered = "delivered"
	StatusFiltered  = "filtered"
	StatusRejected  = "rejected"
)

// ErrNotFound is returned when a delivery ID does not exist in the workspace.
var ErrNotFound = errors.New("delivery not found")

// Delivery represents one persisted webhook delivery row.
type Delivery struct {
	ID            string    `json:"id"`
	EndpointUID   string    `json:"endpointUid"`
	EndpointName  string    `json:"endpointName"`
	Source        string    `json:"source"`
	EventType     string    `json:"eventType"`
	Verified      bool      `json:"verified"`
	Status        string    `json:"status"`
	HeadersJSON   string    `json:"headersJson"`
	PayloadJSON   string    `json:"payloadJson"`
	ErrorMessage  string    `json:"errorMessage"`
	ReceivedAt    time.Time `json:"receivedAt"`
	ReplayedCount int       `json:"replayedCount"`
}

// Filter narrows List queries.
type Filter struct {
	Endpoint  string
	EventType string
	Verified  *bool
	Limit     int
}

// Stats aggregates delivery metrics across a workspace.
type Stats struct {
	Total            int64            `json:"total"`
	Verified         int64            `json:"verified"`
	Rejected         int64            `json:"rejected"`
	Filtered         int64            `json:"filtered"`
	Replayed         int64            `json:"replayed"`
	VerificationRate float64          `json:"verificationRate"`
	BySource         map[string]int64 `json:"bySource"`
	ByEventType      map[string]int64 `json:"byEventType"`
}

// Insert persists a new webhook delivery record in ws.
func Insert(ctx context.Context, ws database.Workspace, d Delivery) error {
	_, err := ws.Exec(ctx, `INSERT INTO webhook_deliveries
		(workspace, endpoint_uid, id, endpoint_name, source, event_type, verified, status, headers_json, payload_json, error_message, received_at, replayed_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		d.EndpointUID, d.ID, d.EndpointName, d.Source, d.EventType,
		d.Verified, d.Status, d.HeadersJSON, d.PayloadJSON, d.ErrorMessage,
		d.ReceivedAt.UTC(), d.ReplayedCount,
	)
	return err
}

// Get returns a single delivery by ID within ws, or ErrNotFound if missing.
func Get(ctx context.Context, ws database.Workspace, id string) (*Delivery, error) {
	var d Delivery
	err := ws.QueryRow(ctx, `SELECT id, endpoint_uid, endpoint_name, source, event_type, verified, status,
		headers_json, payload_json, error_message, received_at, replayed_count
		FROM webhook_deliveries
		WHERE workspace = $1 AND id = $2`, id).Scan(
		&d.ID, &d.EndpointUID, &d.EndpointName, &d.Source, &d.EventType,
		&d.Verified, &d.Status, &d.HeadersJSON, &d.PayloadJSON, &d.ErrorMessage,
		&d.ReceivedAt, &d.ReplayedCount,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.ReceivedAt = d.ReceivedAt.UTC()
	return &d, nil
}

// List returns deliveries matching f in ws, newest first.
func List(ctx context.Context, ws database.Workspace, f Filter) ([]Delivery, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	var verifiedFilter sql.NullBool
	if f.Verified != nil {
		verifiedFilter = sql.NullBool{Bool: *f.Verified, Valid: true}
	}
	rows, err := ws.Query(ctx, `SELECT id, endpoint_uid, endpoint_name, source, event_type, verified, status,
		headers_json, payload_json, error_message, received_at, replayed_count
		FROM webhook_deliveries
		WHERE workspace = $1
		  AND ($2 = '' OR endpoint_name = $2)
		  AND ($3 = '' OR event_type = $3)
		  AND ($4::boolean IS NULL OR verified = $4::boolean)
		ORDER BY received_at DESC, id DESC
		LIMIT $5`, f.Endpoint, f.EventType, verifiedFilter, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(
			&d.ID, &d.EndpointUID, &d.EndpointName, &d.Source, &d.EventType,
			&d.Verified, &d.Status, &d.HeadersJSON, &d.PayloadJSON, &d.ErrorMessage,
			&d.ReceivedAt, &d.ReplayedCount,
		); err != nil {
			return nil, err
		}
		d.ReceivedAt = d.ReceivedAt.UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}

// IncrementReplayed increments replayed_count for delivery id and returns the updated row.
func IncrementReplayed(ctx context.Context, ws database.Workspace, id string) (*Delivery, error) {
	var d Delivery
	err := ws.QueryRow(ctx, `UPDATE webhook_deliveries
		SET replayed_count = replayed_count + 1
		WHERE workspace = $1 AND id = $2
		RETURNING id, endpoint_uid, endpoint_name, source, event_type, verified, status,
			headers_json, payload_json, error_message, received_at, replayed_count`, id).Scan(
		&d.ID, &d.EndpointUID, &d.EndpointName, &d.Source, &d.EventType,
		&d.Verified, &d.Status, &d.HeadersJSON, &d.PayloadJSON, &d.ErrorMessage,
		&d.ReceivedAt, &d.ReplayedCount,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.ReceivedAt = d.ReceivedAt.UTC()
	return &d, nil
}

// DeleteByEndpoint removes all deliveries owned by endpointUID in ws.
// Called by the WebhookEndpoint reconciler before releasing its finalizer.
func DeleteByEndpoint(ctx context.Context, ws database.Workspace, endpointUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM webhook_deliveries WHERE workspace = $1 AND endpoint_uid = $2`, endpointUID)
	return err
}

// Stats computes workspace-wide delivery totals, verification rate, and
// counts grouped by source and event type.
func StatsSummary(ctx context.Context, ws database.Workspace) (Stats, error) {
	stats := Stats{
		BySource:    map[string]int64{},
		ByEventType: map[string]int64{},
	}
	if err := ws.QueryRow(ctx, `SELECT
		COUNT(*),
		COALESCE(SUM(CASE WHEN verified THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 'rejected' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 'filtered' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(replayed_count), 0)
		FROM webhook_deliveries
		WHERE workspace = $1`).Scan(
		&stats.Total, &stats.Verified, &stats.Rejected, &stats.Filtered, &stats.Replayed,
	); err != nil {
		return Stats{}, err
	}
	if stats.Total > 0 {
		stats.VerificationRate = math.Round((float64(stats.Verified)/float64(stats.Total))*10000) / 100
	}

	srcRows, err := ws.Query(ctx, `SELECT source, COUNT(*) FROM webhook_deliveries
		WHERE workspace = $1 GROUP BY source ORDER BY source`)
	if err != nil {
		return Stats{}, err
	}
	for srcRows.Next() {
		var key string
		var count int64
		if err := srcRows.Scan(&key, &count); err != nil {
			_ = srcRows.Close()
			return Stats{}, err
		}
		stats.BySource[key] = count
	}
	if err := srcRows.Err(); err != nil {
		_ = srcRows.Close()
		return Stats{}, err
	}
	_ = srcRows.Close()

	evtRows, err := ws.Query(ctx, `SELECT event_type, COUNT(*) FROM webhook_deliveries
		WHERE workspace = $1 GROUP BY event_type ORDER BY event_type`)
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = evtRows.Close() }()
	for evtRows.Next() {
		var key string
		var count int64
		if err := evtRows.Scan(&key, &count); err != nil {
			return Stats{}, err
		}
		stats.ByEventType[key] = count
	}
	return stats, evtRows.Err()
}
