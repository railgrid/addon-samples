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

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/incidents"
	"github.com/railgrid/addon-samples/addons/oncall/timeline"
)

func verbs(db *database.DB) []addon.Verb {
	store := timeline.DBStore{DB: db}
	return []addon.Verb{
		{
			Resource: incidentsGVR.Resource,
			Name:     "ack",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, "ack") {
					return
				}
				var in struct {
					Note string `json:"note"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				inc, ev, status, code, err := performAck(r.Context(), call.Workspace, store, call.Cluster, call.Name, callerName(call), in.Note, time.Now().UTC())
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, map[string]any{"incident": inc, "event": ev})
			},
		},
		{
			Resource: incidentsGVR.Resource,
			Name:     "escalate",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, "escalate") {
					return
				}
				var in struct {
					Target string `json:"target"`
					Note   string `json:"note"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				inc, ev, status, code, err := performEscalate(r.Context(), call.Workspace, store, call.Cluster, call.Name, callerName(call), in.Target, in.Note, time.Now().UTC())
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, map[string]any{"incident": inc, "event": ev})
			},
		},
		{
			Resource: incidentsGVR.Resource,
			Name:     "resolve",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, "resolve") {
					return
				}
				var in struct {
					Note            string `json:"note"`
					PostmortemDraft string `json:"postmortemDraft"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				inc, ev, status, code, err := performResolve(r.Context(), call.Workspace, store, call.Cluster, call.Name, callerName(call), in.Note, in.PostmortemDraft, time.Now().UTC())
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, map[string]any{"incident": inc, "event": ev})
			},
		},
		{
			Resource: incidentsGVR.Resource,
			Name:     "add-note",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, "add-note") {
					return
				}
				var in struct {
					Message string `json:"message"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				ev, status, code, err := performAddNote(r.Context(), call.Workspace, store, call.Cluster, call.Name, callerName(call), in.Message, time.Now().UTC())
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, map[string]any{"event": ev})
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, verb string) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only, not %s", verb, r.Method))
	return false
}

func callerName(call addon.Call) string {
	if call.Caller != nil {
		if name := strings.TrimSpace(call.Caller.GetName()); name != "" {
			return name
		}
	}
	return "unknown"
}

func getIncident(ctx context.Context, workspace dynamic.Interface, name string) (*oncallv1alpha1.Incident, error) {
	raw, err := workspace.Resource(incidentsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var inc oncallv1alpha1.Incident
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw.Object, &inc); err != nil {
		return nil, err
	}
	return &inc, nil
}

func updateIncidentStatus(ctx context.Context, workspace dynamic.Interface, inc *oncallv1alpha1.Incident) (*oncallv1alpha1.Incident, error) {
	rawMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(inc)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: rawMap}
	updated, err := workspace.Resource(incidentsGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out oncallv1alpha1.Incident
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func performAck(ctx context.Context, workspace dynamic.Interface, store timeline.Store, cluster, name, actor, note string, now time.Time) (*oncallv1alpha1.Incident, timeline.Event, int, string, error) {
	inc, err := getIncident(ctx, workspace, name)
	if err != nil {
		return nil, timeline.Event{}, http.StatusNotFound, "NotFound", fmt.Errorf("incident %q not found: %w", name, err)
	}
	if err := incidents.Ack(inc, actor, now); err != nil {
		return nil, timeline.Event{}, transitionHTTPStatus(err), transitionCode(err), err
	}
	updated, err := updateIncidentStatus(ctx, workspace, inc)
	if err != nil {
		return nil, timeline.Event{}, http.StatusConflict, "StatusUpdateFailed", fmt.Errorf("updating incident status: %w", err)
	}
	msg := "Incident acknowledged."
	if trimmed := strings.TrimSpace(note); trimmed != "" {
		msg = "Incident acknowledged: " + trimmed
	}
	ev, err := store.Append(ctx, cluster, timeline.Event{
		IncidentUID: string(updated.UID),
		EventType:   timeline.EventAcknowledged,
		Actor:       actor,
		Message:     msg,
		CreatedAt:   now,
	})
	if err != nil {
		return updated, timeline.Event{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	return updated, ev, http.StatusOK, "", nil
}

func performEscalate(ctx context.Context, workspace dynamic.Interface, store timeline.Store, cluster, name, actor, target, note string, now time.Time) (*oncallv1alpha1.Incident, timeline.Event, int, string, error) {
	inc, err := getIncident(ctx, workspace, name)
	if err != nil {
		return nil, timeline.Event{}, http.StatusNotFound, "NotFound", fmt.Errorf("incident %q not found: %w", name, err)
	}
	if err := incidents.ValidateEscalate(inc, target); err != nil {
		return nil, timeline.Event{}, transitionHTTPStatus(err), transitionCode(err), err
	}
	msg := fmt.Sprintf("Escalated to %s.", strings.TrimSpace(target))
	if trimmed := strings.TrimSpace(note); trimmed != "" {
		msg = fmt.Sprintf("Escalated to %s: %s", strings.TrimSpace(target), trimmed)
	}
	ev, err := store.Append(ctx, cluster, timeline.Event{
		IncidentUID: string(inc.UID),
		EventType:   timeline.EventEscalated,
		Actor:       actor,
		Message:     msg,
		CreatedAt:   now,
	})
	if err != nil {
		return inc, timeline.Event{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	return inc, ev, http.StatusOK, "", nil
}

func performResolve(ctx context.Context, workspace dynamic.Interface, store timeline.Store, cluster, name, actor, note, postmortemDraft string, now time.Time) (*oncallv1alpha1.Incident, timeline.Event, int, string, error) {
	inc, err := getIncident(ctx, workspace, name)
	if err != nil {
		return nil, timeline.Event{}, http.StatusNotFound, "NotFound", fmt.Errorf("incident %q not found: %w", name, err)
	}
	if err := incidents.Resolve(inc, actor, note, postmortemDraft, now); err != nil {
		return nil, timeline.Event{}, transitionHTTPStatus(err), transitionCode(err), err
	}
	updated, err := updateIncidentStatus(ctx, workspace, inc)
	if err != nil {
		return nil, timeline.Event{}, http.StatusConflict, "StatusUpdateFailed", fmt.Errorf("updating incident status: %w", err)
	}
	msg := "Incident resolved: " + strings.TrimSpace(note)
	if strings.TrimSpace(postmortemDraft) != "" {
		msg += " (postmortem draft attached)"
	}
	ev, err := store.Append(ctx, cluster, timeline.Event{
		IncidentUID: string(updated.UID),
		EventType:   timeline.EventResolved,
		Actor:       actor,
		Message:     msg,
		CreatedAt:   now,
	})
	if err != nil {
		return updated, timeline.Event{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	return updated, ev, http.StatusOK, "", nil
}

func performAddNote(ctx context.Context, workspace dynamic.Interface, store timeline.Store, cluster, name, actor, message string, now time.Time) (timeline.Event, int, string, error) {
	trimmed := strings.TrimSpace(message)
	if trimmed == "" {
		return timeline.Event{}, http.StatusBadRequest, "BadInput", errors.New("message is required")
	}
	inc, err := getIncident(ctx, workspace, name)
	if err != nil {
		return timeline.Event{}, http.StatusNotFound, "NotFound", fmt.Errorf("incident %q not found: %w", name, err)
	}
	ev, err := store.Append(ctx, cluster, timeline.Event{
		IncidentUID: string(inc.UID),
		EventType:   timeline.EventNote,
		Actor:       actor,
		Message:     trimmed,
		CreatedAt:   now,
	})
	if err != nil {
		return timeline.Event{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	return ev, http.StatusOK, "", nil
}

func transitionHTTPStatus(err error) int {
	if errors.Is(err, incidents.ErrInvalidInput) {
		return http.StatusBadRequest
	}
	if errors.Is(err, incidents.ErrInvalidTransition) {
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

func transitionCode(err error) string {
	if errors.Is(err, incidents.ErrInvalidInput) {
		return "BadInput"
	}
	if errors.Is(err, incidents.ErrInvalidTransition) {
		return "InvalidTransition"
	}
	return "InternalError"
}
