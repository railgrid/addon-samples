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

package monitors_test

import (
	"testing"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/addon-samples/addons/observability/migrations"
	"github.com/railgrid/addon-samples/addons/observability/monitors"
	"github.com/railgrid/addon-samples/addons/observability/providers"
)

func TestMonitorsPostgres(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA := db.Workspace("team-a")
	teamB := db.Workspace("team-b")
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	err := monitors.ReplaceForSource(ctx, teamA, "uid-1", "demo", []providers.Monitor{
		{MonitorID: "m1", Name: "API 5xx", State: "Alert", Service: "api-gateway", Query: "q1", Message: "5xx spike", UpdatedAt: now},
		{MonitorID: "m2", Name: "CPU High", State: "Warn", Service: "auth", Query: "q2", Message: "cpu 78%", UpdatedAt: now},
		{MonitorID: "m3", Name: "Ingest OK", State: "OK", Service: "ingest", Query: "q3", Message: "healthy", UpdatedAt: now},
	})
	if err != nil {
		t.Fatalf("ReplaceForSource teamA: %v", err)
	}
	err = monitors.ReplaceForSource(ctx, teamB, "uid-2", "other", []providers.Monitor{
		{MonitorID: "m9", Name: "Secret Alert", State: "Alert", Service: "billing", Query: "q9", Message: "other ws", UpdatedAt: now},
	})
	if err != nil {
		t.Fatalf("ReplaceForSource teamB: %v", err)
	}

	store := monitors.NewPostgresStore()
	ov, err := store.GetOverview(ctx, teamA, 2)
	if err != nil {
		t.Fatalf("GetOverview: %v", err)
	}
	if ov.Counts.Total != 3 || ov.Counts.Alert != 1 || ov.Counts.Warn != 1 || ov.Counts.OK != 1 || ov.ActiveSilences != 2 {
		t.Fatalf("unexpected overview: %+v", ov)
	}

	filtered, err := store.List(ctx, teamA, monitors.Filter{State: "Alert", Query: "spike"})
	if err != nil || len(filtered) != 1 || filtered[0].MonitorID != "m1" {
		t.Fatalf("unexpected filtered monitors: %+v err=%v", filtered, err)
	}

	if err := monitors.DeleteForSource(ctx, teamA, "uid-1"); err != nil {
		t.Fatalf("DeleteForSource: %v", err)
	}
	remainingA, err := store.List(ctx, teamA, monitors.Filter{})
	if err != nil || len(remainingA) != 0 {
		t.Fatalf("expected teamA empty after delete, got %+v err=%v", remainingA, err)
	}
	remainingB, err := store.List(ctx, teamB, monitors.Filter{})
	if err != nil || len(remainingB) != 1 {
		t.Fatalf("expected teamB unaffected, got %+v err=%v", remainingB, err)
	}
}
