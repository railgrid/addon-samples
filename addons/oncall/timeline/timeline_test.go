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

package timeline_test

import (
	"testing"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"

	"github.com/railgrid/addon-samples/addons/oncall/migrations"
	"github.com/railgrid/addon-samples/addons/oncall/timeline"
)

func TestIncidentTimelineWorkspaceIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA := db.Workspace("team-a")
	teamB := db.Workspace("team-b")

	base := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if err := timeline.EnsureCreated(ctx, teamA, "uid-1", "controller", "Incident opened.", base); err != nil {
		t.Fatal(err)
	}
	// Idempotent repeat.
	if err := timeline.EnsureCreated(ctx, teamA, "uid-1", "controller", "Incident opened.", base); err != nil {
		t.Fatal(err)
	}
	if _, err := timeline.Append(ctx, teamA, timeline.Event{
		IncidentUID: "uid-1",
		EventType:   timeline.EventAcknowledged,
		Actor:       "alice",
		Message:     "Investigating latency spike.",
		CreatedAt:   base.Add(2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := timeline.Append(ctx, teamB, timeline.Event{
		IncidentUID: "uid-1",
		EventType:   timeline.EventNote,
		Actor:       "mallory",
		Message:     "Should never leak into team-a.",
		CreatedAt:   base.Add(3 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	gotA, err := timeline.List(ctx, teamA, "uid-1", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotA) != 2 || gotA[0].EventType != timeline.EventCreated || gotA[1].EventType != timeline.EventAcknowledged {
		t.Fatalf("unexpected team-a timeline: %+v", gotA)
	}

	if err := timeline.DeleteForIncident(ctx, teamA, "uid-1"); err != nil {
		t.Fatal(err)
	}
	afterDelete, err := timeline.List(ctx, teamA, "uid-1", 50)
	if err != nil || len(afterDelete) != 0 {
		t.Fatalf("expected empty team-a timeline after delete, got %+v (%v)", afterDelete, err)
	}

	gotB, err := timeline.List(ctx, teamB, "uid-1", 50)
	if err != nil || len(gotB) != 1 || gotB[0].Actor != "mallory" {
		t.Fatalf("expected team-b timeline intact, got %+v (%v)", gotB, err)
	}
}
