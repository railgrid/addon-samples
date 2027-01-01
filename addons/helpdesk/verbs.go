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
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/util/retry"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/helpdesk/helpdesk"
)

type callError struct {
	Status  int
	Code    string
	Message string
}

func (e *callError) Error() string {
	return e.Message
}

func writeCallError(w http.ResponseWriter, err error) {
	var ce *callError
	if errors.As(err, &ce) {
		addon.Fail(w, ce.Status, ce.Code, ce.Message)
		return
	}
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
		return
	}
	if apierrors.IsForbidden(err) {
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
		return
	}
	if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
		addon.Fail(w, http.StatusBadRequest, "InvalidRequest", err.Error())
		return
	}
	addon.Fail(w, http.StatusInternalServerError, "InternalError", err.Error())
}

func enforceAllowed(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) error {
	allowed, err := call.Allowed(ctx, attrs)
	if err != nil {
		return &callError{
			Status:  http.StatusInternalServerError,
			Code:    "AuthorizationCheckFailed",
			Message: fmt.Sprintf("failed to check caller permissions: %v", err),
		}
	}
	if !allowed {
		return &callError{
			Status:  http.StatusForbidden,
			Code:    "Forbidden",
			Message: fmt.Sprintf("caller %q is not permitted to %s %s", callerName(call), attrs.Verb, attrs.Resource),
		}
	}
	return nil
}

func callerName(call addon.Call) string {
	if call.Caller != nil && call.Caller.GetName() != "" {
		return call.Caller.GetName()
	}
	return "agent"
}

func getTypedTicket(ctx context.Context, call addon.Call, name string) (*v1alpha1.Ticket, error) {
	u, err := call.Workspace.Resource(ticketsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var ticket v1alpha1.Ticket
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &ticket); err != nil {
		return nil, err
	}
	return &ticket, nil
}

func toUnstructured(obj any, kind string) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: m}
	u.SetAPIVersion(v1alpha1.SchemeGroupVersion.String())
	u.SetKind(kind)
	return u, nil
}

func updateTicketSpec(ctx context.Context, call addon.Call, name string, mutate func(*v1alpha1.Ticket) error) (*v1alpha1.Ticket, error) {
	var updated *v1alpha1.Ticket
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		t, err := getTypedTicket(ctx, call, name)
		if err != nil {
			return err
		}
		if err := mutate(t); err != nil {
			return err
		}
		u, err := toUnstructured(t, "Ticket")
		if err != nil {
			return err
		}
		res, err := call.Workspace.Resource(ticketsGVR).Update(ctx, u, metav1.UpdateOptions{})
		if err != nil {
			return err
		}
		var out v1alpha1.Ticket
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
			return err
		}
		updated = &out
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func updateTicketStatus(ctx context.Context, call addon.Call, name string, mutate func(*v1alpha1.Ticket) bool) (*v1alpha1.Ticket, error) {
	var updated *v1alpha1.Ticket
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		t, err := getTypedTicket(ctx, call, name)
		if err != nil {
			return err
		}
		if !mutate(t) {
			updated = t
			return nil
		}
		u, err := toUnstructured(t, "Ticket")
		if err != nil {
			return err
		}
		res, err := call.Workspace.Resource(ticketsGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
		if err != nil {
			return err
		}
		var out v1alpha1.Ticket
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
			return err
		}
		updated = &out
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

type replyRequest struct {
	Body       string `json:"body"`
	Visibility string `json:"visibility,omitempty"`
	Author     string `json:"author,omitempty"`
	MacroRef   string `json:"macroRef,omitempty"`
}

type replyResult struct {
	Message helpdesk.Message   `json:"message"`
	Ticket  helpdesk.InboxItem `json:"ticket"`
}

func performReply(ctx context.Context, db *database.DB, call addon.Call, ticketName string, in replyRequest) (*replyResult, error) {
	if ticketName == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingTicketName", Message: "ticket name is required"}
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "InvalidBody", Message: "reply body is required"}
	}
	visibility := strings.TrimSpace(in.Visibility)
	if visibility == "" {
		visibility = helpdesk.VisibilityPublic
	}
	if !helpdesk.ValidVisibility(visibility) {
		return nil, &callError{Status: http.StatusBadRequest, Code: "InvalidVisibility", Message: "visibility must be 'public' or 'internal'"}
	}
	author := strings.TrimSpace(in.Author)
	if author == "" {
		author = callerName(call)
	}

	ticket, err := getTypedTicket(ctx, call, ticketName)
	if err != nil {
		return nil, err
	}

	msgID, err := helpdesk.NewMessageID()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	msg := helpdesk.Message{
		Workspace:  call.Cluster,
		TicketUID:  string(ticket.UID),
		TicketName: ticket.Name,
		ID:         msgID,
		Author:     author,
		Visibility: visibility,
		Body:       body,
		MacroRef:   strings.TrimSpace(in.MacroRef),
		CreatedAt:  now,
	}

	ws := db.Workspace(call.Cluster)
	if err := helpdesk.InsertMessage(ctx, ws, msg); err != nil {
		return nil, err
	}

	stats, statsErr := helpdesk.TicketMessageStats(ctx, ws, string(ticket.UID), ticket.Spec.RequesterEmail)

	updated, err := updateTicketStatus(ctx, call, ticket.Name, func(t *v1alpha1.Ticket) bool {
		if statsErr == nil {
			t.Status.MessageCount = stats.Count
			if stats.LastMessageAt != nil {
				ts := metav1.NewTime(*stats.LastMessageAt)
				t.Status.LastMessageAt = &ts
			}
		} else {
			t.Status.MessageCount++
			ts := metav1.NewTime(now)
			t.Status.LastMessageAt = &ts
		}
		if visibility == helpdesk.VisibilityPublic && !strings.EqualFold(author, t.Spec.RequesterEmail) && t.Status.FirstResponseAt == nil {
			ts := metav1.NewTime(now)
			t.Status.FirstResponseAt = &ts
		}
		if t.Status.FirstResponseDueAt != nil && t.Status.ResolutionDueAt != nil {
			t.Status.SLABreached = helpdesk.IsSLABreached(t, t.Status.FirstResponseDueAt.Time, t.Status.ResolutionDueAt.Time, now)
		}
		return true
	})
	if err != nil {
		return nil, err
	}

	return &replyResult{
		Message: msg,
		Ticket:  helpdesk.TicketToInboxItem(*updated, now),
	}, nil
}

type transitionRequest struct {
	Status string `json:"status"`
}

func performTransition(ctx context.Context, call addon.Call, ticketName, targetStatus string) (*v1alpha1.Ticket, error) {
	if ticketName == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingTicketName", Message: "ticket name is required"}
	}
	targetStatus = strings.TrimSpace(targetStatus)
	if !helpdesk.ValidStatus(targetStatus) {
		return nil, &callError{Status: http.StatusBadRequest, Code: "InvalidStatus", Message: fmt.Sprintf("invalid status %q: must be open, pending, resolved, or closed", targetStatus)}
	}

	updated, err := updateTicketSpec(ctx, call, ticketName, func(t *v1alpha1.Ticket) error {
		t.Spec.Status = targetStatus
		return nil
	})
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	updated, err = updateTicketStatus(ctx, call, ticketName, func(t *v1alpha1.Ticket) bool {
		changed := false
		if targetStatus == v1alpha1.TicketStatusResolved || targetStatus == v1alpha1.TicketStatusClosed {
			if t.Status.ResolvedAt == nil {
				ts := metav1.NewTime(now)
				t.Status.ResolvedAt = &ts
				changed = true
			}
		} else if t.Status.ResolvedAt != nil {
			t.Status.ResolvedAt = nil
			changed = true
		}
		if t.Status.FirstResponseDueAt != nil && t.Status.ResolutionDueAt != nil {
			breached := helpdesk.IsSLABreached(t, t.Status.FirstResponseDueAt.Time, t.Status.ResolutionDueAt.Time, now)
			if t.Status.SLABreached != breached {
				t.Status.SLABreached = breached
				changed = true
			}
		}
		return changed
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

type assignRequest struct {
	Assignee string `json:"assignee"`
}

func performAssign(ctx context.Context, call addon.Call, ticketName, assignee string) (*v1alpha1.Ticket, error) {
	if ticketName == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingTicketName", Message: "ticket name is required"}
	}
	return updateTicketSpec(ctx, call, ticketName, func(t *v1alpha1.Ticket) error {
		t.Spec.Assignee = strings.TrimSpace(assignee)
		return nil
	})
}

type rateRequest struct {
	Rating  int    `json:"rating"`
	Comment string `json:"comment,omitempty"`
}

func performRate(ctx context.Context, call addon.Call, ticketName string, rating int, comment string) (*v1alpha1.Ticket, error) {
	if ticketName == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingTicketName", Message: "ticket name is required"}
	}
	if rating < 1 || rating > 5 {
		return nil, &callError{Status: http.StatusBadRequest, Code: "InvalidRating", Message: "rating must be between 1 and 5"}
	}
	r := rating
	return updateTicketSpec(ctx, call, ticketName, func(t *v1alpha1.Ticket) error {
		t.Spec.CSATRating = &r
		t.Spec.CSATComment = strings.TrimSpace(comment)
		return nil
	})
}

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "tickets",
			Name:     "reply",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "POST is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     call.Name,
					Verb:     "update",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				var in replyRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
					return
				}
				res, err := performReply(ctx, db, call, call.Name, in)
				if err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "tickets",
			Name:     "transition",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "POST is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     call.Name,
					Verb:     "update",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				var in transitionRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
					return
				}
				updated, err := performTransition(ctx, call, call.Name, in.Status)
				if err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, map[string]any{
					"ticket": helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
				})
			},
		},
		{
			Resource: "tickets",
			Name:     "assign",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "POST is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     call.Name,
					Verb:     "update",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				var in assignRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
					return
				}
				updated, err := performAssign(ctx, call, call.Name, in.Assignee)
				if err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, map[string]any{
					"ticket": helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
				})
			},
		},
		{
			Resource: "tickets",
			Name:     "rate",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "POST is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     call.Name,
					Verb:     "update",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				var in rateRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
					return
				}
				updated, err := performRate(ctx, call, call.Name, in.Rating, in.Comment)
				if err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, map[string]any{
					"ticket": helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
				})
			},
		},
		{
			Resource: "tickets",
			Name:     "escalate-factory",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "POST is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     call.Name,
					Verb:     "update",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				var in escalateFactoryRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
					return
				}
				res, err := performEscalateFactory(ctx, db, call, call.Name, in)
				if err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "tickets",
			Name:     "publish-kb-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "POST is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     call.Name,
					Verb:     "update",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				var in publishKBDocRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
					return
				}
				res, err := performPublishKBDoc(ctx, db, call, call.Name, in)
				if err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "tickets",
			Name:     "link-planner",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "POST is required")
					return
				}
				ctx := r.Context()
				if err := enforceAllowed(ctx, call, authorizationv1.ResourceAttributes{
					Group:    v1alpha1.GroupName,
					Version:  v1alpha1.Version,
					Resource: "tickets",
					Name:     call.Name,
					Verb:     "update",
				}); err != nil {
					writeCallError(w, err)
					return
				}
				var in linkPlannerRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
					return
				}
				res, err := performLinkPlanner(ctx, db, call, call.Name, in)
				if err != nil {
					writeCallError(w, err)
					return
				}
				addon.Result(w, res)
			},
		},
	}
}
