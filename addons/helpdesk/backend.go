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
	"net/http"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/helpdesk/helpdesk"
)

func listAllTickets(ctx context.Context, call addon.Call) ([]v1alpha1.Ticket, error) {
	list, err := call.Workspace.Resource(ticketsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]v1alpha1.Ticket, 0, len(list.Items))
	for i := range list.Items {
		var t v1alpha1.Ticket
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func listAllQueues(ctx context.Context, call addon.Call) ([]v1alpha1.SupportQueue, error) {
	list, err := call.Workspace.Resource(queuesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]v1alpha1.SupportQueue, 0, len(list.Items))
	for i := range list.Items {
		var q v1alpha1.SupportQueue
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &q); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, nil
}

func resolveMessagesTicketUID(ctx context.Context, call addon.Call, ticketName, suppliedUID string) (string, error) {
	if ticketName == "" {
		return suppliedUID, nil
	}
	ticket, err := getTypedTicket(ctx, call, ticketName)
	if err != nil {
		return "", err
	}
	if suppliedUID != "" && suppliedUID != string(ticket.UID) {
		return "", &callError{
			Status:  http.StatusBadRequest,
			Code:    "TicketUIDMismatch",
			Message: "ticketUID does not match the specified ticket",
		}
	}
	return string(ticket.UID), nil
}

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "inbox",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodGet {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "GET is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "list",
				}); err != nil {
					writeCallError(w, err)
					return
				}

				q := r.URL.Query()
				filter := helpdesk.InboxFilter{
					Queue:    strings.TrimSpace(q.Get("queue")),
					Status:   strings.TrimSpace(q.Get("status")),
					Priority: strings.TrimSpace(q.Get("priority")),
					Assignee: strings.TrimSpace(q.Get("assignee")),
					Tag:      strings.TrimSpace(q.Get("tag")),
					Query:    strings.TrimSpace(q.Get("q")),
					Limit:    100,
				}
				if b := strings.TrimSpace(q.Get("breached")); b != "" {
					parsed, err := strconv.ParseBool(b)
					if err != nil {
						addon.Fail(w, http.StatusBadRequest, "InvalidQuery", "breached must be true or false")
						return
					}
					filter.Breached = &parsed
				}
				if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
					n, err := strconv.Atoi(rawLimit)
					if err != nil || n < 1 || n > 500 {
						addon.Fail(w, http.StatusBadRequest, "InvalidQuery", "limit must be between 1 and 500")
						return
					}
					filter.Limit = n
				}

				tickets, err := listAllTickets(ctx, call)
				if err != nil {
					writeCallError(w, err)
					return
				}
				items := helpdesk.FilterInbox(tickets, filter, time.Now().UTC())
				addon.Result(w, map[string]any{
					"items": items,
					"total": len(items),
				})
			},
		},
		{
			Name: "messages",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodGet {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "GET is required")
					return
				}
				ctx := r.Context()
				q := r.URL.Query()
				ticketName := strings.TrimSpace(call.Name)
				if ticketName == "" {
					ticketName = strings.TrimSpace(q.Get("ticket"))
				}
				ticketUID := strings.TrimSpace(q.Get("ticketUID"))

				if ticketName == "" && ticketUID == "" {
					addon.Fail(w, http.StatusBadRequest, "MissingTicket", "ticket or ticketUID query parameter is required")
					return
				}

				attr := authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "get",
					Name:     ticketName,
				}
				if ticketName == "" {
					attr.Verb = "list"
				}
				if err := enforceAllowed(ctx, call, attr); err != nil {
					writeCallError(w, err)
					return
				}

				resolvedUID, err := resolveMessagesTicketUID(ctx, call, ticketName, ticketUID)
				if err != nil {
					writeCallError(w, err)
					return
				}
				ticketUID = resolvedUID

				msgs, err := helpdesk.ListMessages(ctx, db.Workspace(call.Cluster), ticketUID, ticketName)
				if err != nil {
					writeCallError(w, err)
					return
				}
				if msgs == nil {
					msgs = []helpdesk.Message{}
				}
				addon.Result(w, map[string]any{
					"ticketName": ticketName,
					"ticketUID":  ticketUID,
					"items":      msgs,
					"total":      len(msgs),
				})
			},
		},
		{
			Name: "metrics",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodGet {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "GET is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "list",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "supportqueues",
					Verb:     "list",
				}); err != nil {
					writeCallError(w, err)
					return
				}

				tickets, err := listAllTickets(ctx, call)
				if err != nil {
					writeCallError(w, err)
					return
				}
				queues, err := listAllQueues(ctx, call)
				if err != nil {
					writeCallError(w, err)
					return
				}

				metrics := helpdesk.ComputeMetrics(tickets, queues, time.Now().UTC())
				addon.Result(w, metrics)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodGet {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "GET is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Verb:     "list",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, gatherIntegrations(ctx, call))
			},
		},
	}
}
