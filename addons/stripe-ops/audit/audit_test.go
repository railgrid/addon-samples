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

package audit_test

import (
	"testing"

	"github.com/railgrid/addon-samples/addons/stripe-ops/audit"
	"github.com/railgrid/addon-samples/addons/stripe-ops/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestAuditEventsLifecycleAndIsolation(t *testing.T) {
	// Gracefully skips when RAILGRID_TEST_POSTGRES_URL is unset.
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	e1, err := audit.Append(ctx, wsA, "uid-1", audit.EventRequested, "alice", "Drafted refund for ch_mock_101")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := audit.Append(ctx, wsA, "uid-1", audit.EventApprovedAndIssued, "bob", "Approved after invoice check"); err != nil {
		t.Fatal(err)
	}
	if _, err := audit.Append(ctx, wsA, "uid-2", audit.EventRejected, "bob", "Outside window"); err != nil {
		t.Fatal(err)
	}
	if _, err := audit.Append(ctx, wsB, "uid-1", audit.EventRequested, "carol", "Same UID in another workspace"); err != nil {
		t.Fatal(err)
	}

	events, err := audit.List(ctx, wsA, "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events in ws-alpha/uid-1, got %d", len(events))
	}
	if events[0].ID != e1.ID || events[0].EventType != audit.EventRequested {
		t.Fatalf("unexpected first event: %+v", events[0])
	}
	if events[1].EventType != audit.EventApprovedAndIssued || events[1].Actor != "bob" {
		t.Fatalf("unexpected second event: %+v", events[1])
	}

	if err := audit.Delete(ctx, wsA, "uid-1"); err != nil {
		t.Fatal(err)
	}
	after, err := audit.List(ctx, wsA, "uid-1")
	if err != nil || len(after) != 0 {
		t.Fatalf("expected empty list after delete, got %v, %v", after, err)
	}

	otherWS, err := audit.List(ctx, wsB, "uid-1")
	if err != nil || len(otherWS) != 1 {
		t.Fatalf("expected ws-beta/uid-1 untouched, got %v, %v", otherWS, err)
	}
	otherObj, err := audit.List(ctx, wsA, "uid-2")
	if err != nil || len(otherObj) != 1 {
		t.Fatalf("expected ws-alpha/uid-2 untouched, got %v, %v", otherObj, err)
	}
}
