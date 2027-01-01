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

package deliveries_test

import (
	"testing"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/addon-samples/addons/webhook-router/deliveries"
	"github.com/railgrid/addon-samples/addons/webhook-router/migrations"
)

func TestDeliveriesWorkspaceIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	teamA, teamB := db.Workspace("team-a"), db.Workspace("team-b")
	now := time.Now().UTC().Truncate(time.Microsecond)

	if err := deliveries.Insert(ctx, teamA, deliveries.Delivery{
		ID:           "dlv_1",
		EndpointUID:  "uid-stripe",
		EndpointName: "stripe-billing",
		Source:       "stripe",
		EventType:    "invoice.paid",
		Verified:     true,
		Status:       deliveries.StatusDelivered,
		HeadersJSON:  `{"X-Signature-256":"sha256=abc"}`,
		PayloadJSON:  `{"amount":4200}`,
		ReceivedAt:   now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := deliveries.Insert(ctx, teamA, deliveries.Delivery{
		ID:           "dlv_2",
		EndpointUID:  "uid-stripe",
		EndpointName: "stripe-billing",
		Source:       "stripe",
		EventType:    "charge.failed",
		Verified:     false,
		Status:       deliveries.StatusRejected,
		HeadersJSON:  `{}`,
		PayloadJSON:  `{"reason":"bad sig"}`,
		ErrorMessage: "invalid HMAC-SHA256 signature",
		ReceivedAt:   now.Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	if err := deliveries.Insert(ctx, teamB, deliveries.Delivery{
		ID:           "dlv_3",
		EndpointUID:  "uid-gh",
		EndpointName: "github-main",
		Source:       "github",
		EventType:    "push",
		Verified:     true,
		Status:       deliveries.StatusDelivered,
		HeadersJSON:  `{}`,
		PayloadJSON:  `{"ref":"refs/heads/main"}`,
		ReceivedAt:   now,
	}); err != nil {
		t.Fatal(err)
	}

	listed, err := deliveries.List(ctx, teamA, deliveries.Filter{Limit: 50})
	if err != nil || len(listed) != 2 || listed[0].ID != "dlv_2" {
		t.Fatalf("teamA list: %+v, %v", listed, err)
	}
	verifiedOnly := true
	onlyVerified, err := deliveries.List(ctx, teamA, deliveries.Filter{Verified: &verifiedOnly})
	if err != nil || len(onlyVerified) != 1 || onlyVerified[0].ID != "dlv_1" {
		t.Fatalf("teamA verified list: %+v, %v", onlyVerified, err)
	}
	if _, err := deliveries.Get(ctx, teamB, "dlv_1"); err != deliveries.ErrNotFound {
		t.Fatalf("expected teamB not to see teamA delivery, got %v", err)
	}
	replayed, err := deliveries.IncrementReplayed(ctx, teamA, "dlv_1")
	if err != nil || replayed.ReplayedCount != 1 {
		t.Fatalf("IncrementReplayed: %+v, %v", replayed, err)
	}
	stats, err := deliveries.StatsSummary(ctx, teamA)
	if err != nil || stats.Total != 2 || stats.Verified != 1 || stats.Rejected != 1 || stats.Replayed != 1 || stats.VerificationRate != 50 {
		t.Fatalf("StatsSummary: %+v, %v", stats, err)
	}
	if err := deliveries.DeleteByEndpoint(ctx, teamA, "uid-stripe"); err != nil {
		t.Fatal(err)
	}
	after, err := deliveries.List(ctx, teamA, deliveries.Filter{})
	if err != nil || len(after) != 0 {
		t.Fatalf("expected teamA rows deleted, got %+v, %v", after, err)
	}
	other, err := deliveries.List(ctx, teamB, deliveries.Filter{})
	if err != nil || len(other) != 1 {
		t.Fatalf("expected teamB row intact, got %+v, %v", other, err)
	}
}
