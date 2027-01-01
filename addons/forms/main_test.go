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
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	formsv1alpha1 "github.com/railgrid/addon-samples/addons/forms/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/forms/forms"
	"github.com/railgrid/addon-samples/addons/forms/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func TestTheAddonInstalls(t *testing.T) {
	if _, err := definition(database.New(database.Options{Migrations: migrations.Files()})).Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
}

func TestBuildOverview(t *testing.T) {
	now := time.Now().UTC()
	allForms := []formsv1alpha1.Form{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "b-form", UID: "uid-b"},
			Spec: formsv1alpha1.FormSpec{
				Title:  "Security Intake",
				Status: formsv1alpha1.FormStateDraft,
				Fields: []formsv1alpha1.FormField{{Key: "team", Label: "Team", Type: "text"}},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "a-form", UID: "uid-a"},
			Spec: formsv1alpha1.FormSpec{
				Title:  "Onboarding Survey",
				Status: formsv1alpha1.FormStatePublished,
				Fields: []formsv1alpha1.FormField{
					{Key: "email", Label: "Email", Type: "email"},
					{Key: "note", Label: "Note", Type: "text", ShowIfField: "email", ShowIfEquals: "a@b.io"},
				},
			},
			Status: formsv1alpha1.FormStatus{CompletionRate: "88%"},
		},
	}
	ov := buildOverview(allForms, map[string]forms.StatsResult{
		"uid-a": {SubmissionCount: 4, LastSubmissionAt: &now},
	}, 3)

	if ov.TotalForms != 2 || ov.PublishedForms != 1 || ov.DraftForms != 1 || ov.TotalSubmissions != 4 || ov.SubmissionsLast7d != 3 {
		t.Fatalf("unexpected overview KPIs: %+v", ov)
	}
	if ov.AvgCompletionRate != "88%" {
		t.Fatalf("avgCompletionRate=%s, want 88%%", ov.AvgCompletionRate)
	}
	if ov.Forms[0].Name != "a-form" || ov.Forms[0].ConditionalFieldCnt != 1 {
		t.Fatalf("expected sorted overview with conditional count, got %+v", ov.Forms[0])
	}
}

func TestMethodGuards(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/overview", nil)
	rec := httptest.NewRecorder()
	if onlyGET(rec, req, addon.Call{}) {
		t.Fatal("expected onlyGET to reject POST")
	}
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d, want 405", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/forms/x/submit", nil)
	rec = httptest.NewRecorder()
	if onlyPOST(rec, req, addon.Call{}) {
		t.Fatal("expected onlyPOST to reject GET")
	}
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d, want 405", rec.Code)
	}
}

func TestAddonInputEnvelope(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/forms/x/submit", bytes.NewBufferString(`{"input":{"answers":{"email":"a@b.io"},"durationSeconds":18}}`))
	var in submitInput
	if err := addon.Input(req, &in); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if in.DurationSeconds != 18 || in.Answers["email"] != "a@b.io" {
		t.Fatalf("unexpected decoded input: %+v", in)
	}
}
