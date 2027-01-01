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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/timeline"
)

type memoryStore struct {
	events map[string][]timeline.Event
}

func newMemoryStore() *memoryStore {
	return &memoryStore{events: map[string][]timeline.Event{}}
}

func (m *memoryStore) List(_ context.Context, workspace, incidentUID string, limit int) ([]timeline.Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []timeline.Event
	for _, ev := range m.events[workspace] {
		if incidentUID == "" || ev.IncidentUID == incidentUID {
			out = append(out, ev)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memoryStore) Append(_ context.Context, workspace string, ev timeline.Event) (timeline.Event, error) {
	if ev.ID == "" {
		ev.ID = "ev-" + time.Now().UTC().Format("150405.000000000")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	m.events[workspace] = append(m.events[workspace], ev)
	return ev, nil
}

func (m *memoryStore) DeleteForIncident(_ context.Context, workspace, incidentUID string) error {
	var kept []timeline.Event
	for _, ev := range m.events[workspace] {
		if ev.IncidentUID != incidentUID {
			kept = append(kept, ev)
		}
	}
	m.events[workspace] = kept
	return nil
}

func allowAll(context.Context, authorizationv1.ResourceAttributes) (bool, error) { return true, nil }
func denyAll(context.Context, authorizationv1.ResourceAttributes) (bool, error)  { return false, nil }

func fakeDynamicWithIncidents(t *testing.T, items ...*oncallv1alpha1.Incident) *dynamicfake.FakeDynamicClient {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := oncallv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	objs := make([]runtime.Object, 0, len(items))
	for _, item := range items {
		raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(item)
		if err != nil {
			t.Fatal(err)
		}
		objs = append(objs, &unstructured.Unstructured{Object: raw})
	}
	return dynamicfake.NewSimpleDynamicClient(scheme, objs...)
}

func TestTimelineEndpoint(t *testing.T) {
	store := newMemoryStore()
	_, _ = store.Append(t.Context(), "ws-a", timeline.Event{
		ID:          "1",
		IncidentUID: "uid-1",
		EventType:   timeline.EventCreated,
		Actor:       "controller",
		Message:     "Opened",
		CreatedAt:   time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
	})
	_, _ = store.Append(t.Context(), "ws-b", timeline.Event{
		ID:          "2",
		IncidentUID: "uid-1",
		EventType:   timeline.EventNote,
		Actor:       "other",
		Message:     "Isolated",
		CreatedAt:   time.Date(2026, 12, 28, 12, 1, 0, 0, time.UTC),
	})

	// Forbidden check.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/timeline?incident=uid-1", nil)
	serveTimeline(rec, req, "ws-a", "timeline", store, denyAll)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// Method not allowed.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/timeline", nil)
	serveTimeline(rec, req, "ws-a", "timeline", store, allowAll)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}

	// Bad limit.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/timeline?limit=abc", nil)
	serveTimeline(rec, req, "ws-a", "timeline", store, allowAll)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	// Success scoped to ws-a.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/timeline?incident=uid-1&limit=50", nil)
	serveTimeline(rec, req, "ws-a", "timeline", store, allowAll)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result struct {
			Incident string           `json:"incident"`
			Events   []timeline.Event `json:"events"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Result.Events) != 1 || env.Result.Events[0].Actor != "controller" {
		t.Fatalf("unexpected timeline response: %+v", env.Result)
	}
}

func TestSummaryEndpoint(t *testing.T) {
	inc1 := &oncallv1alpha1.Incident{
		TypeMeta:   metav1.TypeMeta{APIVersion: oncallv1alpha1.SchemeGroupVersion.String(), Kind: "Incident"},
		ObjectMeta: metav1.ObjectMeta{Name: "inc-1", UID: "uid-1"},
		Spec:       oncallv1alpha1.IncidentSpec{ConnectionRef: "mock", Title: "Outage", Severity: oncallv1alpha1.SeveritySev1},
		Status:     oncallv1alpha1.IncidentStatus{Phase: oncallv1alpha1.PhaseTriggered},
	}
	inc2 := &oncallv1alpha1.Incident{
		TypeMeta:   metav1.TypeMeta{APIVersion: oncallv1alpha1.SchemeGroupVersion.String(), Kind: "Incident"},
		ObjectMeta: metav1.ObjectMeta{Name: "inc-2", UID: "uid-2"},
		Spec:       oncallv1alpha1.IncidentSpec{ConnectionRef: "mock", Title: "Lag", Severity: oncallv1alpha1.SeveritySev2},
		Status:     oncallv1alpha1.IncidentStatus{Phase: oncallv1alpha1.PhaseAcknowledged},
	}
	inc3 := &oncallv1alpha1.Incident{
		TypeMeta:   metav1.TypeMeta{APIVersion: oncallv1alpha1.SchemeGroupVersion.String(), Kind: "Incident"},
		ObjectMeta: metav1.ObjectMeta{Name: "inc-3", UID: "uid-3"},
		Spec:       oncallv1alpha1.IncidentSpec{ConnectionRef: "mock", Title: "Cert", Severity: oncallv1alpha1.SeveritySev3},
		Status:     oncallv1alpha1.IncidentStatus{Phase: oncallv1alpha1.PhaseResolved},
	}
	dyn := fakeDynamicWithIncidents(t, inc1, inc2, inc3)

	// Forbidden check.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/summary", nil)
	serveSummary(rec, req, "summary", dyn, denyAll)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// Success check.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/summary", nil)
	serveSummary(rec, req, "summary", dyn, allowAll)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result struct {
			Total      int            `json:"total"`
			Open       int            `json:"open"`
			ByPhase    map[string]int `json:"byPhase"`
			BySeverity map[string]int `json:"bySeverity"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Total != 3 || env.Result.Open != 2 {
		t.Fatalf("unexpected counts: %+v", env.Result)
	}
	if env.Result.ByPhase["Triggered"] != 1 || env.Result.ByPhase["Acknowledged"] != 1 || env.Result.ByPhase["Resolved"] != 1 {
		t.Fatalf("unexpected byPhase: %+v", env.Result.ByPhase)
	}
	if env.Result.BySeverity["sev1"] != 1 || env.Result.BySeverity["sev2"] != 1 || env.Result.BySeverity["sev3"] != 1 {
		t.Fatalf("unexpected bySeverity: %+v", env.Result.BySeverity)
	}
}

func TestVerbHelpersLifecycle(t *testing.T) {
	inc := &oncallv1alpha1.Incident{
		TypeMeta:   metav1.TypeMeta{APIVersion: oncallv1alpha1.SchemeGroupVersion.String(), Kind: "Incident"},
		ObjectMeta: metav1.ObjectMeta{Name: "inc-flow", UID: "uid-flow"},
		Spec:       oncallv1alpha1.IncidentSpec{ConnectionRef: "mock", Title: "Spike", Severity: oncallv1alpha1.SeveritySev1},
		Status:     oncallv1alpha1.IncidentStatus{Phase: oncallv1alpha1.PhaseTriggered},
	}
	dyn := fakeDynamicWithIncidents(t, inc)
	store := newMemoryStore()
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)

	updated, ev, code, _, err := performAck(t.Context(), dyn, store, "ws-1", "inc-flow", "alice", "On it", now)
	if err != nil || code != http.StatusOK || updated.Status.Phase != oncallv1alpha1.PhaseAcknowledged || ev.EventType != timeline.EventAcknowledged {
		t.Fatalf("performAck failed: code=%d err=%v inc=%+v ev=%+v", code, err, updated, ev)
	}

	_, ev, code, _, err = performEscalate(t.Context(), dyn, store, "ws-1", "inc-flow", "alice", "db-team", "High replication lag", now.Add(time.Minute))
	if err != nil || code != http.StatusOK || ev.EventType != timeline.EventEscalated {
		t.Fatalf("performEscalate failed: code=%d err=%v ev=%+v", code, err, ev)
	}

	ev, code, _, err = performAddNote(t.Context(), dyn, store, "ws-1", "inc-flow", "bob", "Restarted worker", now.Add(2*time.Minute))
	if err != nil || code != http.StatusOK || ev.EventType != timeline.EventNote {
		t.Fatalf("performAddNote failed: code=%d err=%v ev=%+v", code, err, ev)
	}

	updated, ev, code, _, err = performResolve(t.Context(), dyn, store, "ws-1", "inc-flow", "bob", "Recovered", "Draft text", now.Add(3*time.Minute))
	if err != nil || code != http.StatusOK || updated.Status.Phase != oncallv1alpha1.PhaseResolved || updated.Status.PostmortemDraft != "Draft text" || ev.EventType != timeline.EventResolved {
		t.Fatalf("performResolve failed: code=%d err=%v inc=%+v ev=%+v", code, err, updated, ev)
	}

	events, err := store.List(t.Context(), "ws-1", "uid-flow", 50)
	if err != nil || len(events) != 4 {
		t.Fatalf("expected 4 timeline events, got %d (%v)", len(events), err)
	}
}
