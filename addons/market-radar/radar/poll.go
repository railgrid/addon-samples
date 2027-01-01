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
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	radarv1alpha1 "github.com/railgrid/addon-samples/addons/market-radar/apis/v1alpha1"
)

// PollSource fetches updates for src, idempotently upserts them into ws, and
// returns the poll summary. Shared by the reconciler, poll-now verb, and
// poll_source MCP tool.
func PollSource(ctx context.Context, ws database.Workspace, fetcher *Fetcher, src *radarv1alpha1.WatchSource, now time.Time) (PollResult, error) {
	sourceUID := string(src.UID)
	if sourceUID == "" {
		sourceUID = src.Name
	}
	fetched, err := fetcher.Fetch(ctx, src, src.Status.ContentHash, now)
	if err != nil {
		return PollResult{}, err
	}

	newItems, err := UpsertItems(ctx, ws, sourceUID, src.Name, src.Spec.Category, fetched.Items, now)
	if err != nil {
		return PollResult{}, err
	}
	totalItems, err := CountBySource(ctx, ws, sourceUID)
	if err != nil {
		return PollResult{}, err
	}

	return PollResult{
		NewItems:     newItems,
		TotalItems:   totalItems,
		ContentHash:  fetched.ContentHash,
		LastPolledAt: now.UTC().Truncate(time.Second),
	}, nil
}
