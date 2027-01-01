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

package insights_test

import (
	"testing"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"

	"github.com/railgrid/addon-samples/addons/analytics/insights"
	"github.com/railgrid/addon-samples/addons/analytics/migrations"
)

func TestSnapshotsLifecycle(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	team, other := db.Workspace("team1"), db.Workspace("team2")
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	if err := insights.Insert(ctx, team, insights.Snapshot{
		ID:            "s1",
		InsightUID:    "uid-dau",
		InsightName:   "dau-trend",
		InsightType:   "trend",
		HeadlineValue: "1,200",
		DeltaPercent:  "+4.2%",
		PayloadJSON:   `{"provider":"mock"}`,
		CapturedAt:    t0,
	}); err != nil {
		t.Fatal(err)
	}
	if err := insights.Insert(ctx, team, insights.Snapshot{
		ID:            "s2",
		InsightUID:    "uid-dau",
		InsightName:   "dau-trend",
		InsightType:   "trend",
		HeadlineValue: "1,350",
		DeltaPercent:  "+12.5%",
		PayloadJSON:   `{"provider":"mock"}`,
		CapturedAt:    t0.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := insights.Insert(ctx, team, insights.Snapshot{
		ID:            "s3",
		InsightUID:    "uid-funnel",
		InsightName:   "onboarding-funnel",
		InsightType:   "funnel",
		HeadlineValue: "34.2%",
		DeltaPercent:  "+2.1%",
		PayloadJSON:   `{"provider":"mock"}`,
		CapturedAt:    t0.Add(30 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := insights.Insert(ctx, other, insights.Snapshot{
		ID:            "s-other",
		InsightUID:    "uid-dau",
		InsightName:   "other-dau",
		InsightType:   "trend",
		HeadlineValue: "99",
		DeltaPercent:  "-1.0%",
		PayloadJSON:   `{"provider":"mock"}`,
		CapturedAt:    t0,
	}); err != nil {
		t.Fatal(err)
	}

	listed, err := insights.List(ctx, team, "uid-dau", 10)
	if err != nil || len(listed) != 2 || listed[0].ID != "s2" {
		t.Fatalf("expected [s2, s1], got %+v %v", listed, err)
	}

	summary, err := insights.Summary(ctx, team)
	if err != nil || len(summary) != 2 {
		t.Fatalf("expected 2 summary items, got %+v %v", summary, err)
	}

	if err := insights.DeleteByInsight(ctx, team, "uid-dau"); err != nil {
		t.Fatal(err)
	}
	after, err := insights.List(ctx, team, "uid-dau", 10)
	if err != nil || len(after) != 0 {
		t.Fatalf("expected 0 snapshots after delete, got %+v %v", after, err)
	}
	otherRows, err := insights.List(ctx, other, "uid-dau", 10)
	if err != nil || len(otherRows) != 1 {
		t.Fatalf("expected other workspace untouched, got %+v %v", otherRows, err)
	}
}
