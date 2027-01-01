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
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	schedulerv1alpha1 "github.com/railgrid/addon-samples/addons/scheduler/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/scheduler/migrations"
	"github.com/railgrid/addon-samples/addons/scheduler/scheduler"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func TestOptionalRequirementsAndSkillsWired(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}
	if len(def.Spec.Requires) != 2 {
		t.Fatalf("expected 2 optional requirements, got %+v", def.Spec.Requires)
	}
	for _, req := range def.Spec.Requires {
		if !req.Optional {
			t.Fatalf("requirement %q must have Optional: true", req.Name)
		}
	}
	if len(def.Uses) != 2 {
		t.Fatalf("expected 2 Uses entries, got %+v", def.Uses)
	}
	if def.Skills == nil {
		t.Fatal("expected bundled Skills FS to be wired")
	}
	// Verify SKILL.md exists and is readable.
	data, err := def.Skills.Open("scheduling-concierge/SKILL.md")
	if err != nil {
		t.Fatalf("open SKILL.md: %v", err)
	}
	_ = data.Close()

	// Verify create-meeting-doc and reschedule-booking verbs exist.
	seen := map[string]bool{}
	for _, v := range def.Verbs {
		seen[v.Resource+"/"+v.Name] = true
	}
	for _, want := range []string{"eventtypes/book", "eventtypes/reschedule", "eventtypes/reschedule-booking", "eventtypes/cancel", "eventtypes/toggle-active", "eventtypes/create-meeting-doc"} {
		if !seen[want] {
			t.Fatalf("missing verb %s", want)
		}
	}

	// Verify integrations endpoint exists.
	hasIntegrations := false
	for _, ep := range def.Endpoints {
		if ep.Name == "integrations" {
			hasIntegrations = true
		}
	}
	if !hasIntegrations {
		t.Fatal("missing integrations endpoint")
	}
}

func TestIsUnavailableErr(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"not found", apierrors.NewNotFound(schema.GroupResource{Group: worksuiteGroup, Resource: "documents"}, "x"), true},
		{"forbidden", apierrors.NewForbidden(schema.GroupResource{Group: worksuiteGroup, Resource: "documents"}, "x", errors.New("denied")), true},
		{"no match", &meta.NoResourceMatchError{PartialResource: schema.GroupVersionResource{Group: worksuiteGroup, Resource: "documents"}}, true},
		{"verbcall 404", &verbcall.Error{Verb: "create-document", Status: http.StatusNotFound, Code: "NotFound"}, true},
		{"verbcall 403", &verbcall.Error{Verb: "create-document", Status: http.StatusForbidden, Code: "Forbidden"}, true},
		{"verbcall 500", &verbcall.Error{Verb: "create-document", Status: http.StatusInternalServerError, Code: "Internal"}, false},
		{"non-envelope 404", errors.New("create-document: HTTP 404 with an answer that is not an envelope"), true},
		{"non-envelope 403", errors.New("create-document: HTTP 403 with an answer that is not an envelope"), true},
		{"no client config", errors.New("create-document: no client config"), true},
		{"generic", errors.New("connection reset"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUnavailableErr(tc.err); got != tc.want {
				t.Fatalf("isUnavailableErr(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestBuildMeetingNotesMarkdown(t *testing.T) {
	et := &schedulerv1alpha1.EventType{
		ObjectMeta: metav1.ObjectMeta{Name: "product-discovery-30"},
		Spec: schedulerv1alpha1.EventTypeSpec{
			Title:           "Product Discovery Call",
			HostEmail:       "maya.chen@acme.io",
			DurationMinutes: 30,
			LocationType:    "video",
			LocationValue:   "meet.acme.io/discovery",
		},
	}
	b := &scheduler.Booking{
		ID:            "bk_abc123",
		EventTypeName: "product-discovery-30",
		HostEmail:     "maya.chen@acme.io",
		GuestName:     "Elena Alvarez",
		GuestEmail:    "elena@northstar.dev",
		GuestTimezone: "America/New_York",
		StartsAt:      time.Date(2027, 1, 4, 17, 0, 0, 0, time.UTC),
		EndsAt:        time.Date(2027, 1, 4, 17, 30, 0, 0, time.UTC),
		Status:        scheduler.StatusConfirmed,
		Notes:         "Evaluating scheduling for 120 engineers.",
	}
	title, md := buildMeetingNotesMarkdown(et, b, "- Discuss SSO\n- Review SLA", "Account: Northstar ($120k ARR, Enterprise)")
	if !strings.Contains(title, "Elena Alvarez") || !strings.Contains(title, "2027-01-04") {
		t.Fatalf("unexpected title: %q", title)
	}
	for _, want := range []string{"bk_abc123", "elena@northstar.dev", "Northstar ($120k ARR, Enterprise)", "Discuss SSO", "meet.acme.io/discovery"} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q, got:\n%s", want, md)
		}
	}
}

func TestProbeIntegrationsGracefulWhenNilWorkspace(t *testing.T) {
	ws := probeWorksuite(t.Context(), addon.Call{})
	if ws.Available {
		t.Fatalf("expected worksuite unavailable with nil workspace")
	}
	ag := probeAgents(t.Context(), addon.Call{})
	if ag.Available {
		t.Fatalf("expected agents unavailable with nil workspace")
	}
}

func TestWriteSchedulerErrorMapsVerbcall(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantSubstr string
	}{
		{"verbcall 500", &verbcall.Error{Verb: "create-document", Status: http.StatusInternalServerError, Code: "WorksuiteInternal", Message: "boom"}, http.StatusInternalServerError, "WorksuiteInternal"},
		{"verbcall 503 becomes 502", &verbcall.Error{Verb: "create-document", Status: http.StatusServiceUnavailable, Code: "Down"}, http.StatusBadGateway, "Down"},
		{"verbcall 422", &verbcall.Error{Verb: "create-document", Status: http.StatusUnprocessableEntity, Code: "InvalidDoc"}, http.StatusUnprocessableEntity, "InvalidDoc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/eventtypes/demo/create-meeting-doc", nil)
			writeSchedulerError(rec, req, tc.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			body := rec.Body.String()
			if strings.Contains(body, "DatabaseUnavailable") || !strings.Contains(body, tc.wantSubstr) {
				t.Fatalf("unexpected error body: %s", body)
			}
		})
	}
}
