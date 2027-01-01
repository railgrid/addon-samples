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

package forms_test

import (
	"encoding/csv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	formsv1alpha1 "github.com/railgrid/addon-samples/addons/forms/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/forms/forms"
)

func sampleForm() *formsv1alpha1.Form {
	return &formsv1alpha1.Form{
		ObjectMeta: metav1.ObjectMeta{
			Name: "product-nps",
			UID:  "uid-nps-1",
		},
		Spec: formsv1alpha1.FormSpec{
			Title:    "Product NPS Pulse",
			Status:   formsv1alpha1.FormStatePublished,
			Category: "Product",
			Fields: []formsv1alpha1.FormField{
				{Key: "email", Label: "Work email", Type: formsv1alpha1.FieldTypeEmail, Required: true},
				{Key: "score", Label: "Rating", Type: formsv1alpha1.FieldTypeRating, Required: true},
				{Key: "plan", Label: "Plan", Type: formsv1alpha1.FieldTypeSelect, Required: true, Options: []string{"Starter", "Pro", "Enterprise"}},
				{Key: "recommend", Label: "Would recommend", Type: formsv1alpha1.FieldTypeBoolean, Required: false},
				{Key: "seats", Label: "Seats", Type: formsv1alpha1.FieldTypeNumber, Required: false},
				{Key: "detractor_note", Label: "What can we improve?", Type: formsv1alpha1.FieldTypeTextarea, Required: true, ShowIfField: "score", ShowIfEquals: "2"},
			},
		},
	}
}

func TestValidateSpec(t *testing.T) {
	if err := forms.ValidateSpec(&sampleForm().Spec); err != nil {
		t.Fatalf("expected valid spec, got error: %v", err)
	}

	cases := []struct {
		name string
		edit func(*formsv1alpha1.FormSpec)
		want string
	}{
		{
			name: "missing title",
			edit: func(s *formsv1alpha1.FormSpec) { s.Title = " " },
			want: "title is required",
		},
		{
			name: "invalid status",
			edit: func(s *formsv1alpha1.FormSpec) { s.Status = "archived" },
			want: "invalid form status",
		},
		{
			name: "duplicate key",
			edit: func(s *formsv1alpha1.FormSpec) {
				s.Fields = append(s.Fields, formsv1alpha1.FormField{Key: "email", Label: "Dup", Type: "text"})
			},
			want: "duplicate field key",
		},
		{
			name: "select without options",
			edit: func(s *formsv1alpha1.FormSpec) {
				s.Fields = append(s.Fields, formsv1alpha1.FormField{Key: "role", Label: "Role", Type: "select"})
			},
			want: "at least one option",
		},
		{
			name: "unknown showIfField",
			edit: func(s *formsv1alpha1.FormSpec) {
				s.Fields[5].ShowIfField = "nonexistent"
			},
			want: "unknown showIfField",
		},
		{
			name: "self-reference showIfField",
			edit: func(s *formsv1alpha1.FormSpec) {
				s.Fields[5].ShowIfField = "detractor_note"
			},
			want: "depend on itself",
		},
		{
			name: "cycle in showIfField",
			edit: func(s *formsv1alpha1.FormSpec) {
				s.Fields = []formsv1alpha1.FormField{
					{Key: "a", Label: "A", Type: "text", ShowIfField: "b", ShowIfEquals: "1"},
					{Key: "b", Label: "B", Type: "text", ShowIfField: "a", ShowIfEquals: "1"},
				}
			},
			want: "cycle",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := sampleForm()
			tc.edit(&f.Spec)
			err := forms.ValidateSpec(&f.Spec)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidateAnswersAndConditionalLogic(t *testing.T) {
	fields := sampleForm().Spec.Fields

	// When score is 5, detractor_note is hidden so its required flag is NOT enforced
	// and any stray hidden answer is stripped.
	norm, err := forms.ValidateAnswers(fields, map[string]any{
		"email":          "maya@acme.io",
		"score":          5,
		"plan":           "Pro",
		"recommend":      true,
		"seats":          float64(25),
		"detractor_note": "ignored when hidden",
		"unknown_extra":  "drop me",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, exists := norm["detractor_note"]; exists {
		t.Fatalf("expected hidden field to be omitted, got %+v", norm)
	}
	if _, exists := norm["unknown_extra"]; exists {
		t.Fatalf("expected unknown field to be omitted, got %+v", norm)
	}
	if norm["score"] != 5 || norm["seats"] != float64(25) || norm["recommend"] != true {
		t.Fatalf("unexpected normalized values: %+v", norm)
	}

	// When score is 2, detractor_note becomes visible and required.
	_, err = forms.ValidateAnswers(fields, map[string]any{
		"email": "devon@acme.io",
		"score": "2",
		"plan":  "Starter",
	})
	if err == nil || !strings.Contains(err.Error(), "detractor_note") {
		t.Fatalf("expected conditional required error for detractor_note, got %v", err)
	}

	// Bad email, bad enum, out-of-range rating.
	_, err = forms.ValidateAnswers(fields, map[string]any{
		"email": "not-an-email",
		"score": 9,
		"plan":  "Free",
	})
	if err == nil {
		t.Fatal("expected validation failure")
	}
	for _, want := range []string{"email", "rating from 1 to 5", "must be one of"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err.Error(), want)
		}
	}
}

func TestComputeAnalytics(t *testing.T) {
	f := sampleForm()
	t1 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

	subs := []forms.Submission{
		{
			ID: "s1", FormUID: string(f.UID), FormName: f.Name, SubmittedBy: "a@acme.io",
			Answers:         map[string]any{"email": "a@acme.io", "score": 5, "plan": "Pro", "recommend": true, "seats": 10},
			DurationSeconds: 40, SubmittedAt: t1,
		},
		{
			ID: "s2", FormUID: string(f.UID), FormName: f.Name, SubmittedBy: "b@acme.io",
			Answers:         map[string]any{"email": "b@acme.io", "score": 2, "plan": "Pro", "recommend": false, "seats": 30, "detractor_note": "Slow import"},
			DurationSeconds: 80, SubmittedAt: t2,
		},
	}

	a := forms.ComputeAnalytics(f, subs)
	if a.TotalSubmissions != 2 {
		t.Fatalf("total=%d, want 2", a.TotalSubmissions)
	}
	if a.CompletionRate != "100%" {
		t.Fatalf("completionRate=%s, want 100%%", a.CompletionRate)
	}
	if a.AvgDurationSeconds != 60 {
		t.Fatalf("avgDuration=%v, want 60", a.AvgDurationSeconds)
	}
	if a.LastSubmissionAt == nil || !a.LastSubmissionAt.Equal(t2) {
		t.Fatalf("lastSubmissionAt=%v, want %v", a.LastSubmissionAt, t2)
	}

	byKey := map[string]forms.FieldAnalytics{}
	for _, fa := range a.Fields {
		byKey[fa.Key] = fa
	}
	if byKey["score"].Average == nil || *byKey["score"].Average != 3.5 {
		t.Fatalf("score average=%v, want 3.5", byKey["score"].Average)
	}
	if byKey["seats"].Min == nil || *byKey["seats"].Min != 10 || *byKey["seats"].Max != 30 || *byKey["seats"].Average != 20 {
		t.Fatalf("seats stats unexpected: %+v", byKey["seats"])
	}
	if byKey["detractor_note"].VisibleCount != 1 || byKey["detractor_note"].AnsweredCount != 1 {
		t.Fatalf("detractor_note counts unexpected: %+v", byKey["detractor_note"])
	}
}

func TestBuildCSV_RFC4180(t *testing.T) {
	f := sampleForm()
	t1 := time.Date(2026, 12, 22, 15, 30, 0, 0, time.UTC)
	subs := []forms.Submission{
		{
			ID: "s1", FormUID: string(f.UID), FormName: f.Name, SubmittedBy: "alice@acme.io",
			Source: "console", DurationSeconds: 42, SubmittedAt: t1,
			Answers: map[string]any{
				"email":          "alice@acme.io",
				"score":          2,
				"plan":           "Enterprise",
				"detractor_note": "Needs \"SSO\",\nand audit logs",
			},
		},
	}

	exp := forms.BuildCSV(f, subs)
	if exp.Filename != "product-nps-submissions.csv" || exp.Count != 1 {
		t.Fatalf("unexpected metadata: filename=%s count=%d", exp.Filename, exp.Count)
	}
	if !strings.Contains(exp.CSV, "\r\n") {
		t.Fatalf("expected RFC-4180 CRLF line endings")
	}
	records, err := csv.NewReader(strings.NewReader(exp.CSV)).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d rows, want 2", len(records))
	}
	if got := records[1][len(records[1])-1]; got != "Needs \"SSO\",\nand audit logs" {
		t.Fatalf("round-trip escaped note=%q", got)
	}
}
