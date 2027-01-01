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

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/helpdesk/helpdesk"
)

var nonAlnumDash = regexp.MustCompile(`[^a-z0-9-]+`)

func slugifyTicketName(subject string) string {
	s := strings.ToLower(strings.TrimSpace(subject))
	s = nonAlnumDash.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 36 {
		s = strings.TrimRight(s[:36], "-")
	}
	if s == "" {
		s = "ticket"
	}
	var b [3]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%s", s, hex.EncodeToString(b[:]))
}

func decodeToolArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_inbox",
			Title:       "List helpdesk inbox",
			Description: "Filter and prioritize helpdesk tickets across queues, status, priority, assignee, tags, SLA breach state, and search text.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"queue":    map[string]any{"type": "string", "description": "Filter by SupportQueue name."},
					"status":   map[string]any{"type": "string", "enum": []string{"open", "pending", "resolved", "closed"}},
					"priority": map[string]any{"type": "string", "enum": []string{"low", "normal", "high", "urgent"}},
					"assignee": map[string]any{"type": "string", "description": "Filter by assigned agent."},
					"tag":      map[string]any{"type": "string", "description": "Filter by ticket tag."},
					"breached": map[string]any{"type": "boolean", "description": "Filter by SLA breach status."},
					"query":    map[string]any{"type": "string", "description": "Case-insensitive text search across subject, description, requester, assignee, and tags."},
					"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "list",
				}); err != nil {
					return nil, err
				}
				var args struct {
					Queue    string `json:"queue"`
					Status   string `json:"status"`
					Priority string `json:"priority"`
					Assignee string `json:"assignee"`
					Tag      string `json:"tag"`
					Breached *bool  `json:"breached"`
					Query    string `json:"query"`
					Limit    int    `json:"limit"`
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				limit := args.Limit
				if limit <= 0 || limit > 200 {
					limit = 50
				}
				tickets, err := listAllTickets(ctx, call)
				if err != nil {
					return nil, err
				}
				items := helpdesk.FilterInbox(tickets, helpdesk.InboxFilter{
					Queue:    strings.TrimSpace(args.Queue),
					Status:   strings.TrimSpace(args.Status),
					Priority: strings.TrimSpace(args.Priority),
					Assignee: strings.TrimSpace(args.Assignee),
					Tag:      strings.TrimSpace(args.Tag),
					Breached: args.Breached,
					Query:    strings.TrimSpace(args.Query),
					Limit:    limit,
				}, time.Now().UTC())
				return map[string]any{
					"items": items,
					"total": len(items),
				}, nil
			},
		},
		{
			Name:        "get_ticket_thread",
			Title:       "Get ticket thread",
			Description: "Read a Ticket's full metadata, SLA timers, CSAT rating, and chronological conversation messages.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Ticket object name."},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Name string `json:"name"`
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     name,
					Verb:     "get",
				}); err != nil {
					return nil, err
				}
				ticket, err := getTypedTicket(ctx, call, name)
				if err != nil {
					return nil, err
				}
				msgs, err := helpdesk.ListMessages(ctx, db.Workspace(call.Cluster), string(ticket.UID), ticket.Name)
				if err != nil {
					return nil, err
				}
				if msgs == nil {
					msgs = []helpdesk.Message{}
				}
				return map[string]any{
					"ticket":   helpdesk.TicketToInboxItem(*ticket, time.Now().UTC()),
					"messages": msgs,
				}, nil
			},
		},
		{
			Name:        "create_ticket",
			Title:       "Create ticket",
			Description: "Create a new Ticket in a SupportQueue with requester details, priority, optional assignee, and tags.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"queueRef", "subject", "requesterEmail"},
				"properties": map[string]any{
					"name":           map[string]any{"type": "string", "description": "Optional DNS-1123 Ticket name; auto-generated if omitted."},
					"queueRef":       map[string]any{"type": "string", "description": "SupportQueue name."},
					"subject":        map[string]any{"type": "string", "description": "Short summary of the customer request."},
					"description":    map[string]any{"type": "string", "description": "Detailed customer description."},
					"requesterEmail": map[string]any{"type": "string", "description": "Customer email address."},
					"requesterName":  map[string]any{"type": "string", "description": "Customer display name."},
					"priority":       map[string]any{"type": "string", "enum": []string{"low", "normal", "high", "urgent"}},
					"assignee":       map[string]any{"type": "string", "description": "Agent assigned to the ticket (defaults to the queue's defaultAssignee)."},
					"tags":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "create",
				}); err != nil {
					return nil, err
				}
				var args struct {
					Name           string   `json:"name"`
					QueueRef       string   `json:"queueRef"`
					Subject        string   `json:"subject"`
					Description    string   `json:"description"`
					RequesterEmail string   `json:"requesterEmail"`
					RequesterName  string   `json:"requesterName"`
					Priority       string   `json:"priority"`
					Assignee       string   `json:"assignee"`
					Tags           []string `json:"tags"`
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				queueRef := strings.TrimSpace(args.QueueRef)
				subject := strings.TrimSpace(args.Subject)
				requesterEmail := strings.TrimSpace(args.RequesterEmail)
				if queueRef == "" || subject == "" || requesterEmail == "" {
					return nil, errors.New("queueRef, subject, and requesterEmail are required")
				}
				priority := helpdesk.NormalizedPriority(strings.TrimSpace(args.Priority))
				if !helpdesk.ValidPriority(priority) {
					return nil, fmt.Errorf("invalid priority %q: must be low, normal, high, or urgent", priority)
				}

				qUnstr, err := call.Workspace.Resource(queuesGVR).Get(ctx, queueRef, metav1.GetOptions{})
				if err != nil {
					if apierrors.IsNotFound(err) {
						return nil, fmt.Errorf("SupportQueue %q not found", queueRef)
					}
					return nil, err
				}
				var queue v1alpha1.SupportQueue
				if err := runtime.DefaultUnstructuredConverter.FromUnstructured(qUnstr.Object, &queue); err != nil {
					return nil, err
				}

				assignee := strings.TrimSpace(args.Assignee)
				if assignee == "" {
					assignee = queue.Spec.DefaultAssignee
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					name = slugifyTicketName(subject)
				}

				ticket := &v1alpha1.Ticket{
					ObjectMeta: metav1.ObjectMeta{
						Name: name,
					},
					Spec: v1alpha1.TicketSpec{
						QueueRef:       queueRef,
						Subject:        subject,
						Description:    strings.TrimSpace(args.Description),
						RequesterEmail: requesterEmail,
						RequesterName:  strings.TrimSpace(args.RequesterName),
						Priority:       priority,
						Status:         v1alpha1.TicketStatusOpen,
						Assignee:       assignee,
						Tags:           helpdesk.MergeTags(nil, args.Tags),
					},
				}
				u, err := toUnstructured(ticket, "Ticket")
				if err != nil {
					return nil, err
				}
				created, err := call.Workspace.Resource(ticketsGVR).Create(ctx, u, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				var out v1alpha1.Ticket
				if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &out); err != nil {
					return nil, err
				}
				return map[string]any{
					"ticket": helpdesk.TicketToInboxItem(out, time.Now().UTC()),
				}, nil
			},
		},
		{
			Name:        "reply_to_ticket",
			Title:       "Reply to ticket",
			Description: "Post a public customer reply or internal agent note to a Ticket thread.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "body"},
				"properties": map[string]any{
					"name":       map[string]any{"type": "string", "description": "Ticket object name."},
					"body":       map[string]any{"type": "string", "description": "Reply or note content."},
					"visibility": map[string]any{"type": "string", "enum": []string{"public", "internal"}, "description": "Message visibility (default public)."},
					"author":     map[string]any{"type": "string", "description": "Optional author override (defaults to authenticated caller)."},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Name       string `json:"name"`
					Body       string `json:"body"`
					Visibility string `json:"visibility"`
					Author     string `json:"author"`
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     name,
					Verb:     "update",
				}); err != nil {
					return nil, err
				}
				return performReply(ctx, db, call, name, replyRequest{
					Body:       args.Body,
					Visibility: args.Visibility,
					Author:     args.Author,
				})
			},
		},
		{
			Name:        "transition_ticket",
			Title:       "Transition ticket status",
			Description: "Change a Ticket's workflow status (open, pending, resolved, closed).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "status"},
				"properties": map[string]any{
					"name":   map[string]any{"type": "string", "description": "Ticket object name."},
					"status": map[string]any{"type": "string", "enum": []string{"open", "pending", "resolved", "closed"}},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Name   string `json:"name"`
					Status string `json:"status"`
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     name,
					Verb:     "update",
				}); err != nil {
					return nil, err
				}
				updated, err := performTransition(ctx, call, name, args.Status)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"ticket": helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
				}, nil
			},
		},
		{
			Name:        "assign_ticket",
			Title:       "Assign ticket",
			Description: "Assign or unassign a Ticket to a support agent.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "assignee"},
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "description": "Ticket object name."},
					"assignee": map[string]any{"type": "string", "description": "Agent username/email, or empty string to unassign."},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Name     string `json:"name"`
					Assignee string `json:"assignee"`
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     name,
					Verb:     "update",
				}); err != nil {
					return nil, err
				}
				updated, err := performAssign(ctx, call, name, args.Assignee)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"ticket": helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
				}, nil
			},
		},
		{
			Name:        "apply_macro",
			Title:       "Apply reply macro",
			Description: "Apply a ReplyMacro to a Ticket: posts its canned reply, optionally transitions status, and merges macro tags.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"ticket", "macro"},
				"properties": map[string]any{
					"ticket":     map[string]any{"type": "string", "description": "Ticket object name."},
					"macro":      map[string]any{"type": "string", "description": "ReplyMacro object name."},
					"visibility": map[string]any{"type": "string", "enum": []string{"public", "internal"}, "description": "Optional visibility override (default public)."},
					"author":     map[string]any{"type": "string", "description": "Optional author override (defaults to authenticated caller)."},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Ticket     string `json:"ticket"`
					Macro      string `json:"macro"`
					Visibility string `json:"visibility"`
					Author     string `json:"author"`
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				ticketName := strings.TrimSpace(args.Ticket)
				macroName := strings.TrimSpace(args.Macro)
				if ticketName == "" || macroName == "" {
					return nil, errors.New("ticket and macro are required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     ticketName,
					Verb:     "update",
				}); err != nil {
					return nil, err
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "replymacros",
					Name:     macroName,
					Verb:     "get",
				}); err != nil {
					return nil, err
				}

				mUnstr, err := call.Workspace.Resource(macrosGVR).Get(ctx, macroName, metav1.GetOptions{})
				if err != nil {
					return nil, err
				}
				var macro v1alpha1.ReplyMacro
				if err := runtime.DefaultUnstructuredConverter.FromUnstructured(mUnstr.Object, &macro); err != nil {
					return nil, err
				}

				replyRes, err := performReply(ctx, db, call, ticketName, replyRequest{
					Body:       macro.Spec.Body,
					Visibility: args.Visibility,
					Author:     args.Author,
					MacroRef:   macro.Name,
				})
				if err != nil {
					return nil, err
				}

				if len(macro.Spec.Tags) > 0 {
					if _, err := updateTicketSpec(ctx, call, ticketName, func(t *v1alpha1.Ticket) error {
						t.Spec.Tags = helpdesk.MergeTags(t.Spec.Tags, macro.Spec.Tags)
						return nil
					}); err != nil {
						return nil, err
					}
				}

				var finalTicket *v1alpha1.Ticket
				if macro.Spec.SetStatus != "" {
					finalTicket, err = performTransition(ctx, call, ticketName, macro.Spec.SetStatus)
					if err != nil {
						return nil, err
					}
				} else {
					finalTicket, err = getTypedTicket(ctx, call, ticketName)
					if err != nil {
						return nil, err
					}
				}

				return map[string]any{
					"macro":   macro.Name,
					"message": replyRes.Message,
					"ticket":  helpdesk.TicketToInboxItem(*finalTicket, time.Now().UTC()),
				}, nil
			},
		},
		{
			Name:        "get_helpdesk_metrics",
			Title:       "Get helpdesk metrics",
			Description: "Return workspace-wide ticket counts, SLA breach rate, average first-response/resolution times, CSAT average, and per-queue breakdown.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "list",
				}); err != nil {
					return nil, err
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "supportqueues",
					Verb:     "list",
				}); err != nil {
					return nil, err
				}
				tickets, err := listAllTickets(ctx, call)
				if err != nil {
					return nil, err
				}
				queues, err := listAllQueues(ctx, call)
				if err != nil {
					return nil, err
				}
				return helpdesk.ComputeMetrics(tickets, queues, time.Now().UTC()), nil
			},
		},
		{
			Name:        "get_integrations",
			Title:       "Get platform integrations",
			Description: "Inspect live availability and summaries of connected Factory, Planner, Worksuite, Code, and Agents add-ons in the current workspace.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "list",
				}); err != nil {
					return nil, err
				}
				return gatherIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "escalate_ticket_to_factory",
			Title:       "Escalate ticket to Factory WorkItem",
			Description: "Create a Draft Factory WorkItem (never Active) on a Pipeline with full ticket context, customer info, and reproduction steps, and link it back to the ticket.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":               map[string]any{"type": "string", "description": "Ticket object name."},
					"pipelineRef":        map[string]any{"type": "string", "description": "Optional Factory Pipeline name; defaults to the first available pipeline."},
					"title":              map[string]any{"type": "string", "description": "Optional WorkItem title override."},
					"reproductionSteps":  map[string]any{"type": "string", "description": "Reproduction steps and observed impact."},
					"acceptanceCriteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"priority":           map[string]any{"type": "integer", "description": "Optional numeric WorkItem priority."},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Name string `json:"name"`
					escalateFactoryRequest
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     name,
					Verb:     "update",
				}); err != nil {
					return nil, err
				}
				return performEscalateFactory(ctx, db, call, name, args.escalateFactoryRequest)
			},
		},
		{
			Name:        "publish_kb_doc",
			Title:       "Publish KB doc to Worksuite",
			Description: "Create a troubleshooting and root-cause knowledge base article in Worksuite from a Ticket thread.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":                 map[string]any{"type": "string", "description": "Ticket object name."},
					"library":              map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (defaults to discovered library or virtual 'default')."},
					"title":                map[string]any{"type": "string", "description": "Optional KB article title."},
					"rootCause":            map[string]any{"type": "string", "description": "Root cause analysis summary."},
					"resolution":           map[string]any{"type": "string", "description": "Resolution steps confirmed for customers."},
					"includeInternalNotes": map[string]any{"type": "boolean", "description": "Include internal agent notes in the article timeline (default false)."},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Name string `json:"name"`
					publishKBDocRequest
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     name,
					Verb:     "update",
				}); err != nil {
					return nil, err
				}
				return performPublishKBDoc(ctx, db, call, name, args.publishKBDocRequest)
			},
		},
		{
			Name:        "link_planner_issue",
			Title:       "Link Planner issue",
			Description: "Link a Ticket to an existing Planner Issue and optionally post a triage comment via boards/add-comment when a Board is configured.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "issue"},
				"properties": map[string]any{
					"name":       map[string]any{"type": "string", "description": "Ticket object name."},
					"issue":      map[string]any{"type": "string", "description": "Planner Issue resource name or upstream issue key."},
					"board":      map[string]any{"type": "string", "description": "Optional Planner Board name for posting a comment."},
					"comment":    map[string]any{"type": "string", "description": "Optional comment body to post on the Planner issue."},
					"addComment": map[string]any{"type": "boolean", "description": "Post a default triage comment when true."},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var args struct {
					Name string `json:"name"`
					linkPlannerRequest
				}
				if err := decodeToolArgs(raw, &args); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     name,
					Verb:     "update",
				}); err != nil {
					return nil, err
				}
				return performLinkPlanner(ctx, db, call, name, args.linkPlannerRequest)
			},
		},
	}
}
