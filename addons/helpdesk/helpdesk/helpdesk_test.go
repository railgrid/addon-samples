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

package helpdesk

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
)

func TestSLADeadlinesAndBreach(t *testing.T) {
	created := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	queue := &v1alpha1.SupportQueue{
		Spec: v1alpha1.SupportQueueSpec{
			DisplayName:             "Billing",
			FirstResponseSLASeconds: 1800,
			ResolutionSLASeconds:    7200,
		},
	}
	firstDue, resDue := ComputeSLADeadlines(created, queue)
	if !firstDue.Equal(created.Add(30 * time.Minute)) {
		t.Fatalf("unexpected firstDue: %v", firstDue)
	}
	if !resDue.Equal(created.Add(2 * time.Hour)) {
		t.Fatalf("unexpected resDue: %v", resDue)
	}

	ticket := &v1alpha1.Ticket{
		ObjectMeta: metav1.ObjectMeta{Name: "tkt-1", CreationTimestamp: metav1.NewTime(created)},
		Spec:       v1alpha1.TicketSpec{Status: v1alpha1.TicketStatusOpen},
	}

	// Before first response due: not breached, next check is firstDue + 1s.
	now := created.Add(10 * time.Minute)
	if IsSLABreached(ticket, firstDue, resDue, now) {
		t.Fatalf("expected ticket not breached at +10m")
	}
	next := NextSLACheckAfter(ticket, firstDue, resDue, now)
	if next != 20*time.Minute+time.Second {
		t.Fatalf("expected next check in 20m1s, got %v", next)
	}

	// After first response due with no reply: breached, no further requeue.
	if !IsSLABreached(ticket, firstDue, resDue, created.Add(31*time.Minute)) {
		t.Fatalf("expected ticket breached after firstDue")
	}
	if got := NextSLACheckAfter(ticket, firstDue, resDue, created.Add(31*time.Minute)); got != 0 {
		t.Fatalf("expected no requeue once breached, got %v", got)
	}

	// Timely first response met -> next check moves to resolutionDue.
	fr := metav1.NewTime(created.Add(15 * time.Minute))
	ticket.Status.FirstResponseAt = &fr
	now2 := created.Add(45 * time.Minute)
	if IsSLABreached(ticket, firstDue, resDue, now2) {
		t.Fatalf("expected ticket not breached after timely first response")
	}
	next2 := NextSLACheckAfter(ticket, firstDue, resDue, now2)
	if next2 != 75*time.Minute+time.Second {
		t.Fatalf("expected next check in 75m1s, got %v", next2)
	}

	// Resolved in time -> never breached and no requeue.
	ticket.Spec.Status = v1alpha1.TicketStatusResolved
	res := metav1.NewTime(created.Add(90 * time.Minute))
	ticket.Status.ResolvedAt = &res
	if IsSLABreached(ticket, firstDue, resDue, created.Add(10*time.Hour)) {
		t.Fatalf("expected resolved ticket not breached")
	}
	if got := NextSLACheckAfter(ticket, firstDue, resDue, created.Add(90*time.Minute)); got != 0 {
		t.Fatalf("expected no requeue when resolved, got %v", got)
	}
}

func TestFilterInboxAndComputeMetrics(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	r5 := 5
	r3 := 3
	fr1 := metav1.NewTime(now.Add(-90 * time.Minute))
	res1 := metav1.NewTime(now.Add(-30 * time.Minute))

	queues := []v1alpha1.SupportQueue{
		{ObjectMeta: metav1.ObjectMeta{Name: "billing"}, Spec: v1alpha1.SupportQueueSpec{DisplayName: "Billing"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "tech"}, Spec: v1alpha1.SupportQueueSpec{DisplayName: "Technical"}},
	}
	tickets := []v1alpha1.Ticket{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "t-1", CreationTimestamp: metav1.NewTime(now.Add(-2 * time.Hour))},
			Spec: v1alpha1.TicketSpec{
				QueueRef:       "billing",
				Subject:        "Double charge",
				RequesterEmail: "a@example.com",
				Priority:       v1alpha1.TicketPriorityUrgent,
				Status:         v1alpha1.TicketStatusResolved,
				CSATRating:     &r5,
				Tags:           []string{"refund", "vip"},
			},
			Status: v1alpha1.TicketStatus{
				FirstResponseAt: &fr1,
				ResolvedAt:      &res1,
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "t-2", CreationTimestamp: metav1.NewTime(now.Add(-3 * time.Hour))},
			Spec: v1alpha1.TicketSpec{
				QueueRef:       "tech",
				Subject:        "API 500 error",
				RequesterEmail: "b@example.com",
				Priority:       v1alpha1.TicketPriorityHigh,
				Status:         v1alpha1.TicketStatusOpen,
				Assignee:       "alice",
				CSATRating:     &r3,
				Tags:           []string{"api"},
			},
			Status: v1alpha1.TicketStatus{SLABreached: true},
		},
	}

	items := FilterInbox(tickets, InboxFilter{Status: v1alpha1.TicketStatusOpen}, now)
	if len(items) != 1 || items[0].Name != "t-2" {
		t.Fatalf("expected only t-2 in open inbox, got %+v", items)
	}

	metrics := ComputeMetrics(tickets, queues, now)
	if metrics.TotalTickets != 2 || metrics.OpenTickets != 1 || metrics.ResolvedTickets != 1 {
		t.Fatalf("unexpected counts: %+v", metrics)
	}
	if metrics.BreachedTickets != 1 || metrics.SLABreachRate != 50 {
		t.Fatalf("unexpected breach metrics: %+v", metrics)
	}
	if metrics.RatedTickets != 2 || metrics.AvgCSAT != 4 {
		t.Fatalf("unexpected CSAT metrics: %+v", metrics)
	}
	if metrics.AvgFirstResponseSeconds != 1800 || metrics.AvgResolutionSeconds != 5400 {
		t.Fatalf("unexpected timing metrics: %+v", metrics)
	}
}
