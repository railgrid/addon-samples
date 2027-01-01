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

package radar

import (
	"context"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// UpsertItems idempotently inserts fetched items for a WatchSource into
// radar_items using (workspace, fingerprint) uniqueness. Returns the number of
// newly inserted items.
func UpsertItems(
	ctx context.Context,
	ws database.Workspace,
	sourceUID, sourceName, category string,
	fetched []FetchedItem,
	discoveredAt time.Time,
) (int, error) {
	if len(fetched) == 0 {
		return 0, nil
	}
	inserted := 0
	disc := discoveredAt.UTC()
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		for _, item := range fetched {
			id := ItemID(item.Fingerprint)
			res, err := tx.Exec(ctx, `INSERT INTO radar_items (
				workspace, source_uid, id, source_name, category, title, url, summary, published_at, discovered_at, fingerprint
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT (workspace, fingerprint) DO NOTHING`,
				sourceUID, id, sourceName, category, item.Title, item.URL, item.Summary, item.PublishedAt.UTC(), disc, item.Fingerprint,
			)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err == nil && n > 0 {
				inserted += int(n)
			}
		}
		return nil
	})
	return inserted, err
}

// CountBySource returns the total number of stored items owned by sourceUID.
func CountBySource(ctx context.Context, ws database.Workspace, sourceUID string) (int, error) {
	var count int
	err := ws.QueryRow(ctx, `SELECT COUNT(*) FROM radar_items WHERE workspace = $1 AND source_uid = $2`, sourceUID).Scan(&count)
	return count, err
}

// DeleteBySource removes all stored items owned by sourceUID before its
// WatchSource finalizer is released.
func DeleteBySource(ctx context.Context, ws database.Workspace, sourceUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM radar_items WHERE workspace = $1 AND source_uid = $2`, sourceUID)
	return err
}

// Search queries radar_items across the workspace matching Filter.
func Search(ctx context.Context, ws database.Workspace, f Filter) ([]Item, error) {
	sinceDays := ClampSinceDays(f.SinceDays)
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	since := time.Now().UTC().Add(-time.Duration(sinceDays) * 24 * time.Hour)
	category := strings.TrimSpace(f.Category)
	source := strings.TrimSpace(f.Source)
	q := strings.TrimSpace(f.Query)
	pattern := ""
	if q != "" {
		pattern = "%" + q + "%"
	}

	rows, err := ws.Query(ctx, `SELECT id, source_uid, source_name, category, title, url, summary, published_at, discovered_at, fingerprint
		FROM radar_items
		WHERE workspace = $1
		  AND discovered_at >= $2
		  AND ($3 = '' OR category = $3)
		  AND ($4 = '' OR source_name = $4 OR source_uid = $4)
		  AND ($5 = '' OR title ILIKE $5 OR summary ILIKE $5 OR source_name ILIKE $5)
		ORDER BY published_at DESC, discovered_at DESC
		LIMIT $6`, since, category, source, pattern, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(
			&it.ID, &it.SourceUID, &it.SourceName, &it.Category,
			&it.Title, &it.URL, &it.Summary, &it.PublishedAt, &it.DiscoveredAt, &it.Fingerprint,
		); err != nil {
			return nil, err
		}
		it.PublishedAt = it.PublishedAt.UTC()
		it.DiscoveredAt = it.DiscoveredAt.UTC()
		items = append(items, it)
	}
	return items, rows.Err()
}

// BuildDigest returns grouped summary counts by category and source plus the newest
// items discovered within the last sinceDays days.
func BuildDigest(ctx context.Context, ws database.Workspace, sinceDays int, newestLimit int) (Digest, error) {
	days := ClampSinceDays(sinceDays)
	if newestLimit <= 0 || newestLimit > 50 {
		newestLimit = 10
	}
	since := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)

	out := Digest{
		SinceDays:  days,
		ByCategory: []CategoryCount{},
		BySource:   []SourceCount{},
		Newest:     []Item{},
	}

	if err := ws.QueryRow(ctx, `SELECT COUNT(*) FROM radar_items WHERE workspace = $1 AND discovered_at >= $2`, since).Scan(&out.TotalItems); err != nil {
		return out, err
	}

	catRows, err := ws.Query(ctx, `SELECT category, COUNT(*) AS cnt
		FROM radar_items
		WHERE workspace = $1 AND discovered_at >= $2
		GROUP BY category
		ORDER BY cnt DESC, category ASC`, since)
	if err != nil {
		return out, err
	}
	defer func() { _ = catRows.Close() }()
	for catRows.Next() {
		var c CategoryCount
		if err := catRows.Scan(&c.Category, &c.Count); err != nil {
			return out, err
		}
		out.ByCategory = append(out.ByCategory, c)
	}
	if err := catRows.Err(); err != nil {
		return out, err
	}

	srcRows, err := ws.Query(ctx, `SELECT source_name, category, COUNT(*) AS cnt
		FROM radar_items
		WHERE workspace = $1 AND discovered_at >= $2
		GROUP BY source_name, category
		ORDER BY cnt DESC, source_name ASC`, since)
	if err != nil {
		return out, err
	}
	defer func() { _ = srcRows.Close() }()
	for srcRows.Next() {
		var s SourceCount
		if err := srcRows.Scan(&s.SourceName, &s.Category, &s.Count); err != nil {
			return out, err
		}
		out.BySource = append(out.BySource, s)
	}
	if err := srcRows.Err(); err != nil {
		return out, err
	}

	newest, err := Search(ctx, ws, Filter{SinceDays: days, Limit: newestLimit})
	if err != nil {
		return out, err
	}
	out.Newest = newest
	return out, nil
}
