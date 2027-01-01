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

package helpdesk_test

import (
	"testing"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"

	"github.com/railgrid/addon-samples/addons/helpdesk/helpdesk"
	"github.com/railgrid/addon-samples/addons/helpdesk/migrations"
)

func TestMessagesPostgresLifecycleAndIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsAlpha := db.Workspace("ws-alpha")
	wsBeta := db.Workspace("ws-beta")

	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	// Requester initial message (should NOT count as first public agent reply).
	if err := helpdesk.InsertMessage(ctx, wsAlpha, helpdesk.Message{
		TicketUID:  "tkt-uid-1",
		TicketName: "tkt-1",
		ID:         "msg-1",
		Author:     "customer@acme.io",
		Visibility: helpdesk.VisibilityPublic,
		Body:       "SSO login loops after secret rotation.",
		CreatedAt:  base,
	}); err != nil {
		t.Fatalf("insert msg-1: %v", err)
	}
	// Internal note by agent (should NOT count as first public agent reply).
	if err := helpdesk.InsertMessage(ctx, wsAlpha, helpdesk.Message{
		TicketUID:  "tkt-uid-1",
		TicketName: "tkt-1",
		ID:         "msg-2",
		Author:     "devon@railgrid.io",
		Visibility: helpdesk.VisibilityInternal,
		Body:       "Checking ingress logs.",
		CreatedAt:  base.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("insert msg-2: %v", err)
	}
	// First public agent reply (MUST become FirstAgentPublicReplyAt).
	firstAgentAt := base.Add(5 * time.Minute)
	if err := helpdesk.InsertMessage(ctx, wsAlpha, helpdesk.Message{
		TicketUID:  "tkt-uid-1",
		TicketName: "tkt-1",
		ID:         "msg-3",
		Author:     "devon@railgrid.io",
		Visibility: helpdesk.VisibilityPublic,
		Body:       "We reproduced the issue and are shipping a fix.",
		MacroRef:   "ack-investigating",
		CreatedAt:  firstAgentAt,
	}); err != nil {
		t.Fatalf("insert msg-3: %v", err)
	}
	// Same ticket_uid and id in a second workspace must remain strictly isolated.
	if err := helpdesk.InsertMessage(ctx, wsBeta, helpdesk.Message{
		TicketUID:  "tkt-uid-1",
		TicketName: "tkt-1",
		ID:         "msg-1",
		Author:     "mallory@beta.io",
		Visibility: helpdesk.VisibilityInternal,
		Body:       "Confidential beta note",
		CreatedAt:  base.Add(10 * time.Minute),
	}); err != nil {
		t.Fatalf("insert beta msg: %v", err)
	}

	alphaMsgs, err := helpdesk.ListMessages(ctx, wsAlpha, "tkt-uid-1", "tkt-1")
	if err != nil {
		t.Fatalf("list alpha: %v", err)
	}
	if len(alphaMsgs) != 3 {
		t.Fatalf("alpha len = %d, want 3", len(alphaMsgs))
	}
	if alphaMsgs[0].ID != "msg-1" || alphaMsgs[2].MacroRef != "ack-investigating" {
		t.Fatalf("unexpected ordering/fields: %+v", alphaMsgs)
	}

	stats, err := helpdesk.TicketMessageStats(ctx, wsAlpha, "tkt-uid-1", "customer@acme.io")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Count != 3 {
		t.Fatalf("stats.Count = %d, want 3", stats.Count)
	}
	if stats.FirstAgentPublicReplyAt == nil || !stats.FirstAgentPublicReplyAt.Equal(firstAgentAt) {
		t.Fatalf("FirstAgentPublicReplyAt = %v, want %v", stats.FirstAgentPublicReplyAt, firstAgentAt)
	}
	if stats.LastMessageAt == nil || !stats.LastMessageAt.Equal(firstAgentAt) {
		t.Fatalf("LastMessageAt = %v, want %v", stats.LastMessageAt, firstAgentAt)
	}

	// Finalizer cleanup on ws-alpha must NOT touch ws-beta.
	if err := helpdesk.DeleteTicketMessages(ctx, wsAlpha, "tkt-uid-1"); err != nil {
		t.Fatalf("delete alpha messages: %v", err)
	}
	alphaAfter, err := helpdesk.ListMessages(ctx, wsAlpha, "tkt-uid-1", "tkt-1")
	if err != nil || len(alphaAfter) != 0 {
		t.Fatalf("alpha after delete: %+v, err=%v", alphaAfter, err)
	}
	betaAfter, err := helpdesk.ListMessages(ctx, wsBeta, "tkt-uid-1", "tkt-1")
	if err != nil || len(betaAfter) != 1 || betaAfter[0].Body != "Confidential beta note" {
		t.Fatalf("beta must survive alpha delete: %+v, err=%v", betaAfter, err)
	}
}

func TestMessagesRowLevelSecurity(t *testing.T) {
	url := databasetest.URLAs(t, "helpdesk_rls_user")
	db, err := database.Open(t.Context(), database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := t.Context()
	if err := helpdesk.InsertMessage(ctx, db.Workspace("ws-one"), helpdesk.Message{
		TicketUID:  "u1",
		TicketName: "t1",
		ID:         "m1",
		Author:     "a@one.io",
		Visibility: helpdesk.VisibilityPublic,
		Body:       "One secret",
	}); err != nil {
		t.Fatalf("insert ws-one: %v", err)
	}
	if err := helpdesk.InsertMessage(ctx, db.Workspace("ws-two"), helpdesk.Message{
		TicketUID:  "u1",
		TicketName: "t1",
		ID:         "m2",
		Author:     "b@two.io",
		Visibility: helpdesk.VisibilityPublic,
		Body:       "Two secret",
	}); err != nil {
		t.Fatalf("insert ws-two: %v", err)
	}

	one, err := helpdesk.ListMessages(ctx, db.Workspace("ws-one"), "u1", "t1")
	if err != nil || len(one) != 1 || one[0].Body != "One secret" {
		t.Fatalf("RLS ws-one: %+v, %v", one, err)
	}
	two, err := helpdesk.ListMessages(ctx, db.Workspace("ws-two"), "u1", "t1")
	if err != nil || len(two) != 1 || two[0].Body != "Two secret" {
		t.Fatalf("RLS ws-two: %+v, %v", two, err)
	}
}
