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

// Package renders persists render metadata and keyframe thumbnails in the
// add-on's Postgres database. Every query runs through database.Workspace so
// $1 is always the workspace cluster ID.
package renders

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// KeyframeSummary is metadata for a stored storyboard/keyframe thumbnail.
type KeyframeSummary struct {
	ID        string    `json:"id"`
	Frame     int       `json:"frame"`
	MediaType string    `json:"mediaType"`
	CreatedAt time.Time `json:"createdAt"`
}

// KeyframeInput is an encoded image frame attached to a render record.
type KeyframeInput struct {
	Frame     int
	MediaType string
	Data      []byte
}

// Render is a recorded client-side MP4 export or storyboard snapshot.
type Render struct {
	ID              string            `json:"id"`
	VideoProjectUID string            `json:"videoProjectUid"`
	VideoProject    string            `json:"videoProject"`
	CompositionID   string            `json:"compositionId"`
	Mode            string            `json:"mode"`
	FPS             int               `json:"fps"`
	Width           int               `json:"width"`
	Height          int               `json:"height"`
	DurationFrames  int               `json:"durationFrames"`
	Codec           string            `json:"codec,omitempty"`
	FileSizeBytes   int64             `json:"fileSizeBytes,omitempty"`
	PropsJSON       string            `json:"propsJson,omitempty"`
	CreatedBy       string            `json:"createdBy,omitempty"`
	CreatedAt       time.Time         `json:"createdAt"`
	Keyframes       []KeyframeSummary `json:"keyframes"`
}

// Create inserts a Render row and any attached Keyframe thumbnails in a single
// transaction.
func Create(ctx context.Context, ws database.Workspace, r Render, keyframes []KeyframeInput) (*Render, error) {
	if r.ID == "" {
		r.ID = newID("rnd")
	}
	if r.Mode == "" {
		r.Mode = "mp4-client"
	}
	if r.Mode != "mp4-client" && r.Mode != "storyboard" {
		return nil, fmt.Errorf("invalid mode %q: must be mp4-client or storyboard", r.Mode)
	}
	if r.FPS <= 0 || r.Width <= 0 || r.Height <= 0 || r.DurationFrames <= 0 {
		return nil, errors.New("fps, width, height, and durationFrames must be positive")
	}
	var propsArg any
	if r.PropsJSON != "" {
		if !json.Valid([]byte(r.PropsJSON)) {
			return nil, errors.New("propsJson must be valid JSON")
		}
		propsArg = r.PropsJSON
	}

	var created Render
	created = r
	created.Keyframes = make([]KeyframeSummary, 0, len(keyframes))

	err := ws.Tx(ctx, func(tx *database.Tx) error {
		var codec, createdBy sql.NullString
		var fileSize sql.NullInt64
		var props sql.NullString
		if r.Codec != "" {
			codec = sql.NullString{String: r.Codec, Valid: true}
		}
		if r.CreatedBy != "" {
			createdBy = sql.NullString{String: r.CreatedBy, Valid: true}
		}
		if r.FileSizeBytes > 0 {
			fileSize = sql.NullInt64{Int64: r.FileSizeBytes, Valid: true}
		}

		err := tx.QueryRow(ctx, `INSERT INTO renders (
				workspace, id, video_project_uid, video_project, composition_id,
				mode, fps, width, height, duration_frames,
				codec, file_size_bytes, props_json, created_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::jsonb, $14)
			RETURNING created_at, COALESCE(props_json::text, '')`,
			r.ID, r.VideoProjectUID, r.VideoProject, r.CompositionID,
			r.Mode, r.FPS, r.Width, r.Height, r.DurationFrames,
			codec, fileSize, propsArg, createdBy,
		).Scan(&created.CreatedAt, &props)
		if err != nil {
			return err
		}
		created.CreatedAt = created.CreatedAt.UTC()
		created.PropsJSON = props.String

		for _, kf := range keyframes {
			if len(kf.Data) == 0 {
				continue
			}
			mt := kf.MediaType
			if mt == "" {
				mt = "image/jpeg"
			}
			kfID := newID("kf")
			var kfCreated time.Time
			err := tx.QueryRow(ctx, `INSERT INTO keyframes (
					workspace, id, render_id, video_project, composition_id,
					frame, media_type, image_bytes
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				RETURNING created_at`,
				kfID, r.ID, r.VideoProject, r.CompositionID,
				kf.Frame, mt, kf.Data,
			).Scan(&kfCreated)
			if err != nil {
				return err
			}
			created.Keyframes = append(created.Keyframes, KeyframeSummary{
				ID:        kfID,
				Frame:     kf.Frame,
				MediaType: mt,
				CreatedAt: kfCreated.UTC(),
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

// List returns renders for the workspace (optionally filtered by videoProject),
// newest first, with keyframe thumbnail summaries attached.
func List(ctx context.Context, ws database.Workspace, videoProject string, limit int) ([]Render, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := ws.Query(ctx, `SELECT id, video_project_uid, video_project, composition_id,
			mode, fps, width, height, duration_frames,
			COALESCE(codec, ''), COALESCE(file_size_bytes, 0),
			COALESCE(props_json::text, ''), COALESCE(created_by, ''), created_at
		FROM renders
		WHERE workspace = $1 AND ($2 = '' OR video_project = $2)
		ORDER BY created_at DESC
		LIMIT $3`, videoProject, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Render{}
	byID := map[string]int{}
	ids := []string{}
	for rows.Next() {
		var r Render
		if err := rows.Scan(
			&r.ID, &r.VideoProjectUID, &r.VideoProject, &r.CompositionID,
			&r.Mode, &r.FPS, &r.Width, &r.Height, &r.DurationFrames,
			&r.Codec, &r.FileSizeBytes, &r.PropsJSON, &r.CreatedBy, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		r.CreatedAt = r.CreatedAt.UTC()
		r.Keyframes = []KeyframeSummary{}
		byID[r.ID] = len(out)
		ids = append(ids, r.ID)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}

	kfRows, err := ws.Query(ctx, `SELECT id, render_id, frame, media_type, created_at
		FROM keyframes
		WHERE workspace = $1 AND render_id = ANY($2)
		ORDER BY render_id, frame ASC`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = kfRows.Close() }()
	for kfRows.Next() {
		var renderID string
		var kf KeyframeSummary
		if err := kfRows.Scan(&kf.ID, &renderID, &kf.Frame, &kf.MediaType, &kf.CreatedAt); err != nil {
			return nil, err
		}
		kf.CreatedAt = kf.CreatedAt.UTC()
		if idx, ok := byID[renderID]; ok {
			out[idx].Keyframes = append(out[idx].Keyframes, kf)
		}
	}
	return out, kfRows.Err()
}

// Delete removes one render (and cascades to its keyframes).
func Delete(ctx context.Context, ws database.Workspace, id string) (bool, error) {
	res, err := ws.Exec(ctx, `DELETE FROM renders WHERE workspace = $1 AND id = $2`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteByProjectUID removes all renders and keyframes owned by a deleted
// VideoProject object.
func DeleteByProjectUID(ctx context.Context, ws database.Workspace, uid string) error {
	_, err := ws.Exec(ctx, `DELETE FROM renders WHERE workspace = $1 AND video_project_uid = $2`, uid)
	return err
}

// GetKeyframe fetches raw thumbnail bytes and media type for a keyframe ID.
func GetKeyframe(ctx context.Context, ws database.Workspace, id string) (string, []byte, bool, error) {
	var mediaType string
	var data []byte
	err := ws.QueryRow(ctx, `SELECT media_type, image_bytes FROM keyframes WHERE workspace = $1 AND id = $2`, id).
		Scan(&mediaType, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	return mediaType, data, true, nil
}

func newID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return prefix + "-" + hex.EncodeToString(buf[:])
}
