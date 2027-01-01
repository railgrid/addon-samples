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

// Package helpdesk implements domain logic, SLA calculations, metrics
// aggregation, inbox filtering, and Postgres queries for the helpdesk add-on.
package helpdesk

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
)

const (
	DefaultFirstResponseSLASeconds = 3600
	DefaultResolutionSLASeconds    = 86400

	VisibilityPublic   = "public"
	VisibilityInternal = "internal"

	AnnotationFactoryWorkItem  = "helpdesk.samples.railgrid.ai/factory-workitem"
	AnnotationFactoryPipeline  = "helpdesk.samples.railgrid.ai/factory-pipeline"
	AnnotationWorksuiteDoc     = "helpdesk.samples.railgrid.ai/kb-doc"
	AnnotationWorksuiteDocName = "helpdesk.samples.railgrid.ai/kb-doc-title"
	AnnotationPlannerIssue     = "helpdesk.samples.railgrid.ai/planner-issue"
	AnnotationPlannerBoard     = "helpdesk.samples.railgrid.ai/planner-board"
	AnnotationPlannerIssueURL  = "helpdesk.samples.railgrid.ai/planner-issue-url"
)

// Message represents a single reply or internal note on a Ticket thread.
type Message struct {
	Workspace  string    `json:"workspace,omitempty"`
	TicketUID  string    `json:"ticketUID"`
	TicketName string    `json:"ticketName"`
	ID         string    `json:"id"`
	Author     string    `json:"author"`
	Visibility string    `json:"visibility"`
	Body       string    `json:"body"`
	MacroRef   string    `json:"macroRef,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// MessageStats summarizes persisted messages for a single Ticket.
type MessageStats struct {
	Count                   int
	FirstAgentPublicReplyAt *time.Time
	LastMessageAt           *time.Time
}

// InboxFilter constrains inbox queries across Tickets.
type InboxFilter struct {
	Queue    string
	Status   string
	Priority string
	Assignee string
	Tag      string
	Query    string
	Breached *bool
	Limit    int
}

// InboxItem is a summary projection of a Ticket for inbox views and tools.
type InboxItem struct {
	Name               string     `json:"name"`
	UID                string     `json:"uid"`
	QueueRef           string     `json:"queueRef"`
	Subject            string     `json:"subject"`
	Description        string     `json:"description,omitempty"`
	RequesterEmail     string     `json:"requesterEmail"`
	RequesterName      string     `json:"requesterName,omitempty"`
	Priority           string     `json:"priority"`
	Status             string     `json:"status"`
	Assignee           string     `json:"assignee,omitempty"`
	Tags               []string   `json:"tags,omitempty"`
	CSATRating         *int       `json:"csatRating,omitempty"`
	CSATComment        string     `json:"csatComment,omitempty"`
	FirstResponseAt    *time.Time `json:"firstResponseAt,omitempty"`
	ResolvedAt         *time.Time `json:"resolvedAt,omitempty"`
	FirstResponseDueAt *time.Time `json:"firstResponseDueAt,omitempty"`
	ResolutionDueAt    *time.Time `json:"resolutionDueAt,omitempty"`
	SLABreached        bool       `json:"slaBreached"`
	MessageCount       int        `json:"messageCount"`
	LastMessageAt      *time.Time `json:"lastMessageAt,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	FactoryWorkItem    string     `json:"factoryWorkItem,omitempty"`
	FactoryPipeline    string     `json:"factoryPipeline,omitempty"`
	WorksuiteDoc       string     `json:"worksuiteDoc,omitempty"`
	WorksuiteDocTitle  string     `json:"worksuiteDocTitle,omitempty"`
	PlannerIssue       string     `json:"plannerIssue,omitempty"`
	PlannerBoard       string     `json:"plannerBoard,omitempty"`
	PlannerIssueURL    string     `json:"plannerIssueURL,omitempty"`
}

// QueueMetrics summarizes ticket volume, breaches, and CSAT for one SupportQueue.
type QueueMetrics struct {
	QueueName     string  `json:"queueName"`
	DisplayName   string  `json:"displayName"`
	TotalCount    int     `json:"totalCount"`
	OpenCount     int     `json:"openCount"`
	BreachedCount int     `json:"breachedCount"`
	RatedCount    int     `json:"ratedCount"`
	AvgCSAT       float64 `json:"avgCSAT"`
}

// Metrics summarizes workspace-wide helpdesk SLA and CSAT performance.
type Metrics struct {
	TotalTickets            int            `json:"totalTickets"`
	OpenTickets             int            `json:"openTickets"`
	PendingTickets          int            `json:"pendingTickets"`
	ResolvedTickets         int            `json:"resolvedTickets"`
	ClosedTickets           int            `json:"closedTickets"`
	BreachedTickets         int            `json:"breachedTickets"`
	SLABreachRate           float64        `json:"slaBreachRate"`
	AvgFirstResponseSeconds float64        `json:"avgFirstResponseSeconds"`
	AvgResolutionSeconds    float64        `json:"avgResolutionSeconds"`
	RatedTickets            int            `json:"ratedTickets"`
	AvgCSAT                 float64        `json:"avgCSAT"`
	ByPriority              map[string]int `json:"byPriority"`
	ByQueue                 []QueueMetrics `json:"byQueue"`
}

// NewMessageID generates a unique sortable message ID.
func NewMessageID() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating message id: %w", err)
	}
	return fmt.Sprintf("msg-%d-%s", time.Now().UTC().UnixMilli(), hex.EncodeToString(b[:])), nil
}

// ValidPriority reports whether p is an allowed ticket priority.
func ValidPriority(p string) bool {
	switch p {
	case v1alpha1.TicketPriorityLow,
		v1alpha1.TicketPriorityNormal,
		v1alpha1.TicketPriorityHigh,
		v1alpha1.TicketPriorityUrgent:
		return true
	default:
		return false
	}
}

// ValidStatus reports whether s is an allowed ticket status.
func ValidStatus(s string) bool {
	switch s {
	case v1alpha1.TicketStatusOpen,
		v1alpha1.TicketStatusPending,
		v1alpha1.TicketStatusResolved,
		v1alpha1.TicketStatusClosed:
		return true
	default:
		return false
	}
}

// ValidVisibility reports whether v is an allowed message visibility.
func ValidVisibility(v string) bool {
	return v == VisibilityPublic || v == VisibilityInternal
}

// NormalizedPriority returns p or "normal" when empty.
func NormalizedPriority(p string) string {
	if p == "" {
		return v1alpha1.TicketPriorityNormal
	}
	return p
}

// NormalizedStatus returns s or "open" when empty.
func NormalizedStatus(s string) string {
	if s == "" {
		return v1alpha1.TicketStatusOpen
	}
	return s
}

// ComputeSLADeadlines returns first-response and resolution deadlines from creation time.
func ComputeSLADeadlines(createdAt time.Time, queue *v1alpha1.SupportQueue) (firstResponseDue, resolutionDue time.Time) {
	firstSec := DefaultFirstResponseSLASeconds
	resSec := DefaultResolutionSLASeconds
	if queue != nil {
		if queue.Spec.FirstResponseSLASeconds > 0 {
			firstSec = queue.Spec.FirstResponseSLASeconds
		}
		if queue.Spec.ResolutionSLASeconds > 0 {
			resSec = queue.Spec.ResolutionSLASeconds
		}
	}
	base := createdAt.UTC()
	return base.Add(time.Duration(firstSec) * time.Second), base.Add(time.Duration(resSec) * time.Second)
}

// IsSLABreached returns true if either first-response or resolution SLA is breached at now.
func IsSLABreached(ticket *v1alpha1.Ticket, firstResponseDue, resolutionDue, now time.Time) bool {
	if ticket == nil {
		return false
	}
	status := NormalizedStatus(ticket.Spec.Status)
	active := status == v1alpha1.TicketStatusOpen || status == v1alpha1.TicketStatusPending

	if ticket.Status.FirstResponseAt != nil {
		if ticket.Status.FirstResponseAt.Time.After(firstResponseDue) {
			return true
		}
	} else if active && now.After(firstResponseDue) {
		return true
	}

	if ticket.Status.ResolvedAt != nil {
		if ticket.Status.ResolvedAt.Time.After(resolutionDue) {
			return true
		}
	} else if active && now.After(resolutionDue) {
		return true
	}

	return false
}

// NextSLACheckAfter returns the duration until the next un-met open SLA deadline,
// or 0 if no future deadline check is needed (already breached, closed/resolved, or both met).
func NextSLACheckAfter(ticket *v1alpha1.Ticket, firstResponseDue, resolutionDue, now time.Time) time.Duration {
	if ticket == nil {
		return 0
	}
	status := NormalizedStatus(ticket.Spec.Status)
	if status != v1alpha1.TicketStatusOpen && status != v1alpha1.TicketStatusPending {
		return 0
	}
	if IsSLABreached(ticket, firstResponseDue, resolutionDue, now) {
		return 0
	}

	var next time.Time
	if ticket.Status.FirstResponseAt == nil && firstResponseDue.After(now) {
		next = firstResponseDue
	}
	if ticket.Status.ResolvedAt == nil && resolutionDue.After(now) {
		if next.IsZero() || resolutionDue.Before(next) {
			next = resolutionDue
		}
	}
	if next.IsZero() {
		return 0
	}
	// Add 1 second so now.After(deadline) evaluates true when the requeue fires.
	return next.Sub(now) + time.Second
}

// TicketToInboxItem converts a Ticket CRD to an InboxItem projection.
func TicketToInboxItem(t v1alpha1.Ticket, now time.Time) InboxItem {
	item := InboxItem{
		Name:           t.Name,
		UID:            string(t.UID),
		QueueRef:       t.Spec.QueueRef,
		Subject:        t.Spec.Subject,
		Description:    t.Spec.Description,
		RequesterEmail: t.Spec.RequesterEmail,
		RequesterName:  t.Spec.RequesterName,
		Priority:       NormalizedPriority(t.Spec.Priority),
		Status:         NormalizedStatus(t.Spec.Status),
		Assignee:       t.Spec.Assignee,
		Tags:           append([]string(nil), t.Spec.Tags...),
		CSATRating:     t.Spec.CSATRating,
		CSATComment:    t.Spec.CSATComment,
		SLABreached:    t.Status.SLABreached,
		MessageCount:   t.Status.MessageCount,
		CreatedAt:      t.CreationTimestamp.Time.UTC(),
	}
	if ann := t.Annotations; len(ann) > 0 {
		item.FactoryWorkItem = ann[AnnotationFactoryWorkItem]
		item.FactoryPipeline = ann[AnnotationFactoryPipeline]
		item.WorksuiteDoc = ann[AnnotationWorksuiteDoc]
		item.WorksuiteDocTitle = ann[AnnotationWorksuiteDocName]
		item.PlannerIssue = ann[AnnotationPlannerIssue]
		item.PlannerBoard = ann[AnnotationPlannerBoard]
		item.PlannerIssueURL = ann[AnnotationPlannerIssueURL]
	}
	if t.Status.FirstResponseAt != nil {
		ts := t.Status.FirstResponseAt.Time.UTC()
		item.FirstResponseAt = &ts
	}
	if t.Status.ResolvedAt != nil {
		ts := t.Status.ResolvedAt.Time.UTC()
		item.ResolvedAt = &ts
	}
	if t.Status.FirstResponseDueAt != nil {
		ts := t.Status.FirstResponseDueAt.Time.UTC()
		item.FirstResponseDueAt = &ts
	}
	if t.Status.ResolutionDueAt != nil {
		ts := t.Status.ResolutionDueAt.Time.UTC()
		item.ResolutionDueAt = &ts
	}
	if t.Status.LastMessageAt != nil {
		ts := t.Status.LastMessageAt.Time.UTC()
		item.LastMessageAt = &ts
	}
	if !item.SLABreached && item.FirstResponseDueAt != nil && item.ResolutionDueAt != nil {
		item.SLABreached = IsSLABreached(&t, *item.FirstResponseDueAt, *item.ResolutionDueAt, now)
	}
	return item
}

func priorityWeight(p string) int {
	switch NormalizedPriority(p) {
	case v1alpha1.TicketPriorityUrgent:
		return 4
	case v1alpha1.TicketPriorityHigh:
		return 3
	case v1alpha1.TicketPriorityNormal:
		return 2
	case v1alpha1.TicketPriorityLow:
		return 1
	default:
		return 0
	}
}

func statusWeight(s string) int {
	switch NormalizedStatus(s) {
	case v1alpha1.TicketStatusOpen:
		return 0
	case v1alpha1.TicketStatusPending:
		return 1
	case v1alpha1.TicketStatusResolved:
		return 2
	case v1alpha1.TicketStatusClosed:
		return 3
	default:
		return 4
	}
}

// FilterInbox filters and orders tickets for inbox display.
func FilterInbox(tickets []v1alpha1.Ticket, f InboxFilter, now time.Time) []InboxItem {
	q := strings.ToLower(strings.TrimSpace(f.Query))
	items := make([]InboxItem, 0, len(tickets))
	for _, t := range tickets {
		item := TicketToInboxItem(t, now)
		if f.Queue != "" && item.QueueRef != f.Queue {
			continue
		}
		if f.Status != "" && item.Status != f.Status {
			continue
		}
		if f.Priority != "" && item.Priority != f.Priority {
			continue
		}
		if f.Assignee != "" && !strings.EqualFold(item.Assignee, f.Assignee) {
			continue
		}
		if f.Tag != "" && !containsFold(item.Tags, f.Tag) {
			continue
		}
		if f.Breached != nil && item.SLABreached != *f.Breached {
			continue
		}
		if q != "" && !matchesQuery(item, q) {
			continue
		}
		items = append(items, item)
	}

	sort.SliceStable(items, func(i, j int) bool {
		if si, sj := statusWeight(items[i].Status), statusWeight(items[j].Status); si != sj {
			return si < sj
		}
		if items[i].SLABreached != items[j].SLABreached {
			return items[i].SLABreached
		}
		if pi, pj := priorityWeight(items[i].Priority), priorityWeight(items[j].Priority); pi != pj {
			return pi > pj
		}
		ti := items[i].CreatedAt
		if items[i].LastMessageAt != nil {
			ti = *items[i].LastMessageAt
		}
		tj := items[j].CreatedAt
		if items[j].LastMessageAt != nil {
			tj = *items[j].LastMessageAt
		}
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return items[i].Name < items[j].Name
	})

	if f.Limit > 0 && len(items) > f.Limit {
		items = items[:f.Limit]
	}
	return items
}

func containsFold(list []string, target string) bool {
	for _, v := range list {
		if strings.EqualFold(v, target) {
			return true
		}
	}
	return false
}

func matchesQuery(item InboxItem, q string) bool {
	if strings.Contains(strings.ToLower(item.Name), q) ||
		strings.Contains(strings.ToLower(item.Subject), q) ||
		strings.Contains(strings.ToLower(item.Description), q) ||
		strings.Contains(strings.ToLower(item.RequesterEmail), q) ||
		strings.Contains(strings.ToLower(item.RequesterName), q) ||
		strings.Contains(strings.ToLower(item.Assignee), q) {
		return true
	}
	for _, tag := range item.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

// MergeTags returns a deduplicated slice of tags preserving order.
func MergeTags(existing, extra []string) []string {
	seen := make(map[string]struct{}, len(existing)+len(extra))
	out := make([]string, 0, len(existing)+len(extra))
	for _, t := range existing {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	for _, t := range extra {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out
}

// ComputeMetrics aggregates SLA, status, priority, and CSAT metrics across tickets and queues.
func ComputeMetrics(tickets []v1alpha1.Ticket, queues []v1alpha1.SupportQueue, now time.Time) Metrics {
	m := Metrics{
		ByPriority: map[string]int{
			v1alpha1.TicketPriorityLow:    0,
			v1alpha1.TicketPriorityNormal: 0,
			v1alpha1.TicketPriorityHigh:   0,
			v1alpha1.TicketPriorityUrgent: 0,
		},
	}

	queueMap := make(map[string]*QueueMetrics, len(queues))
	queueOrder := make([]string, 0, len(queues))
	for _, q := range queues {
		queueMap[q.Name] = &QueueMetrics{
			QueueName:   q.Name,
			DisplayName: q.Spec.DisplayName,
		}
		queueOrder = append(queueOrder, q.Name)
	}
	queueSpecs := make(map[string]*v1alpha1.SupportQueue, len(queues))
	for i := range queues {
		queueSpecs[queues[i].Name] = &queues[i]
	}

	var firstRespSum float64
	var firstRespCount int
	var resSum float64
	var resCount int
	var csatSum float64
	queueCSATSum := make(map[string]float64)

	for i := range tickets {
		t := &tickets[i]
		m.TotalTickets++

		status := NormalizedStatus(t.Spec.Status)
		switch status {
		case v1alpha1.TicketStatusOpen:
			m.OpenTickets++
		case v1alpha1.TicketStatusPending:
			m.PendingTickets++
		case v1alpha1.TicketStatusResolved:
			m.ResolvedTickets++
		case v1alpha1.TicketStatusClosed:
			m.ClosedTickets++
		}

		prio := NormalizedPriority(t.Spec.Priority)
		m.ByPriority[prio]++

		breached := t.Status.SLABreached
		if !breached {
			qSpec := queueSpecs[t.Spec.QueueRef]
			firstDue, resDue := ComputeSLADeadlines(t.CreationTimestamp.Time, qSpec)
			breached = IsSLABreached(t, firstDue, resDue, now)
		}
		if breached {
			m.BreachedTickets++
		}

		if t.Status.FirstResponseAt != nil && !t.CreationTimestamp.IsZero() {
			sec := t.Status.FirstResponseAt.Time.Sub(t.CreationTimestamp.Time).Seconds()
			if sec >= 0 {
				firstRespSum += sec
				firstRespCount++
			}
		}
		if t.Status.ResolvedAt != nil && !t.CreationTimestamp.IsZero() {
			sec := t.Status.ResolvedAt.Time.Sub(t.CreationTimestamp.Time).Seconds()
			if sec >= 0 {
				resSum += sec
				resCount++
			}
		}
		if t.Spec.CSATRating != nil {
			m.RatedTickets++
			csatSum += float64(*t.Spec.CSATRating)
		}

		qm, ok := queueMap[t.Spec.QueueRef]
		if !ok {
			qm = &QueueMetrics{
				QueueName:   t.Spec.QueueRef,
				DisplayName: t.Spec.QueueRef,
			}
			queueMap[t.Spec.QueueRef] = qm
			queueOrder = append(queueOrder, t.Spec.QueueRef)
		}
		qm.TotalCount++
		if status == v1alpha1.TicketStatusOpen || status == v1alpha1.TicketStatusPending {
			qm.OpenCount++
		}
		if breached {
			qm.BreachedCount++
		}
		if t.Spec.CSATRating != nil {
			qm.RatedCount++
			queueCSATSum[t.Spec.QueueRef] += float64(*t.Spec.CSATRating)
		}
	}

	if m.TotalTickets > 0 {
		m.SLABreachRate = round2(float64(m.BreachedTickets) * 100 / float64(m.TotalTickets))
	}
	if firstRespCount > 0 {
		m.AvgFirstResponseSeconds = round2(firstRespSum / float64(firstRespCount))
	}
	if resCount > 0 {
		m.AvgResolutionSeconds = round2(resSum / float64(resCount))
	}
	if m.RatedTickets > 0 {
		m.AvgCSAT = round2(csatSum / float64(m.RatedTickets))
	}

	sort.Strings(queueOrder)
	m.ByQueue = make([]QueueMetrics, 0, len(queueOrder))
	for _, name := range queueOrder {
		qm := queueMap[name]
		if qm.RatedCount > 0 {
			qm.AvgCSAT = round2(queueCSATSum[name] / float64(qm.RatedCount))
		}
		m.ByQueue = append(m.ByQueue, *qm)
	}

	return m
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// InsertMessage inserts a single ticket message into the workspace's Postgres rows.
func InsertMessage(ctx context.Context, ws database.Workspace, msg Message) error {
	if !ValidVisibility(msg.Visibility) {
		return fmt.Errorf("invalid visibility %q: must be public or internal", msg.Visibility)
	}
	if msg.ID == "" {
		id, err := NewMessageID()
		if err != nil {
			return err
		}
		msg.ID = id
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	}
	_, err := ws.Exec(ctx, `
		INSERT INTO helpdesk_messages (
			workspace, ticket_uid, ticket_name, id, author, visibility, body, macro_ref, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`,
		msg.TicketUID,
		msg.TicketName,
		msg.ID,
		msg.Author,
		msg.Visibility,
		msg.Body,
		msg.MacroRef,
		msg.CreatedAt.UTC(),
	)
	return err
}

// ListMessages returns all messages for a ticket ordered chronologically.
func ListMessages(ctx context.Context, ws database.Workspace, ticketUID, ticketName string) ([]Message, error) {
	if ticketUID == "" && ticketName == "" {
		return nil, errors.New("ticketUID or ticketName is required")
	}

	var query string
	var arg string
	if ticketUID != "" {
		query = `
			SELECT workspace, ticket_uid, ticket_name, id, author, visibility, body, macro_ref, created_at
			FROM helpdesk_messages
			WHERE workspace = $1 AND ticket_uid = $2
			ORDER BY created_at ASC, id ASC
		`
		arg = ticketUID
	} else {
		query = `
			SELECT workspace, ticket_uid, ticket_name, id, author, visibility, body, macro_ref, created_at
			FROM helpdesk_messages
			WHERE workspace = $1 AND ticket_name = $2
			ORDER BY created_at ASC, id ASC
		`
		arg = ticketName
	}

	rows, err := ws.Query(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(
			&m.Workspace,
			&m.TicketUID,
			&m.TicketName,
			&m.ID,
			&m.Author,
			&m.Visibility,
			&m.Body,
			&m.MacroRef,
			&m.CreatedAt,
		); err != nil {
			return nil, err
		}
		m.CreatedAt = m.CreatedAt.UTC()
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// TicketMessageStats computes message count, first public agent reply time, and last message time.
func TicketMessageStats(ctx context.Context, ws database.Workspace, ticketUID, requesterEmail string) (MessageStats, error) {
	var stats MessageStats
	if ticketUID == "" {
		return stats, nil
	}
	var count int
	var firstAgent sql.NullTime
	var lastMsg sql.NullTime
	err := ws.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			MIN(created_at) FILTER (WHERE visibility = 'public' AND lower(author) <> lower($3)),
			MAX(created_at)
		FROM helpdesk_messages
		WHERE workspace = $1 AND ticket_uid = $2
	`, ticketUID, requesterEmail).Scan(&count, &firstAgent, &lastMsg)
	if err != nil {
		return stats, err
	}
	stats.Count = count
	if firstAgent.Valid {
		t := firstAgent.Time.UTC()
		stats.FirstAgentPublicReplyAt = &t
	}
	if lastMsg.Valid {
		t := lastMsg.Time.UTC()
		stats.LastMessageAt = &t
	}
	return stats, nil
}

// DeleteTicketMessages removes all persisted messages belonging to a deleted Ticket.
func DeleteTicketMessages(ctx context.Context, ws database.Workspace, ticketUID string) error {
	if ticketUID == "" {
		return nil
	}
	_, err := ws.Exec(ctx, `DELETE FROM helpdesk_messages WHERE workspace = $1 AND ticket_uid = $2`, ticketUID)
	return err
}
