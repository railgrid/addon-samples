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

package incidents_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/incidents"
)

var baseTime = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func makeIncident(name, severity, phase string) *oncallv1alpha1.Incident {
	return &oncallv1alpha1.Incident{
		ObjectMeta: metav1.ObjectMeta{Name: name, Generation: 2},
		Spec: oncallv1alpha1.IncidentSpec{
			ConnectionRef: "demo-mock",
			Title:         "API error spike on " + name,
			Service:       "checkout-api",
			Severity:      severity,
			Summary:       "Elevated 5xx errors observed.",
		},
		Status: oncallv1alpha1.IncidentStatus{
			Phase: phase,
		},
	}
}

func TestAckEscalateResolveStateMachine(t *testing.T) {
	inc := makeIncident("inc-1", oncallv1alpha1.SeveritySev1, "")

	// Escalate while Triggered succeeds.
	if err := incidents.ValidateEscalate(inc, "sre-lead"); err != nil {
		t.Fatalf("ValidateEscalate while Triggered failed: %v", err)
	}
	if err := incidents.ValidateEscalate(inc, "  "); !errors.Is(err, incidents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank target, got %v", err)
	}

	// Ack transitions Triggered (or empty) -> Acknowledged.
	if err := incidents.Ack(inc, "alice@example.com", baseTime); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}
	if inc.Status.Phase != oncallv1alpha1.PhaseAcknowledged {
		t.Fatalf("phase = %q, want Acknowledged", inc.Status.Phase)
	}
	if inc.Status.AcknowledgedBy != "alice@example.com" || inc.Status.AcknowledgedAt == nil || !inc.Status.AcknowledgedAt.Time.Equal(baseTime) {
		t.Fatalf("unexpected ack metadata: %+v", inc.Status)
	}

	// Second Ack is rejected.
	if err := incidents.Ack(inc, "bob@example.com", baseTime.Add(time.Minute)); !errors.Is(err, incidents.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition on double Ack, got %v", err)
	}

	// Escalate while Acknowledged succeeds.
	if err := incidents.ValidateEscalate(inc, "db-oncall"); err != nil {
		t.Fatalf("ValidateEscalate while Acknowledged failed: %v", err)
	}

	// Resolve requires a note.
	if err := incidents.Resolve(inc, "alice@example.com", "", "", baseTime.Add(5*time.Minute)); !errors.Is(err, incidents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank resolve note, got %v", err)
	}

	// Resolve transitions Acknowledged -> Resolved and saves postmortemDraft.
	resolveTime := baseTime.Add(10 * time.Minute)
	if err := incidents.Resolve(inc, "alice@example.com", "Rolled back canary.", "Root cause: bad config.", resolveTime); err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if inc.Status.Phase != oncallv1alpha1.PhaseResolved {
		t.Fatalf("phase = %q, want Resolved", inc.Status.Phase)
	}
	if inc.Status.ResolvedBy != "alice@example.com" || inc.Status.ResolvedAt == nil || !inc.Status.ResolvedAt.Time.Equal(resolveTime) {
		t.Fatalf("unexpected resolve metadata: %+v", inc.Status)
	}
	if inc.Status.PostmortemDraft != "Root cause: bad config." {
		t.Fatalf("unexpected postmortem draft: %q", inc.Status.PostmortemDraft)
	}

	// Ack, Escalate, Resolve all fail after Resolved.
	if err := incidents.Ack(inc, "carol", resolveTime); !errors.Is(err, incidents.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for Ack after Resolved, got %v", err)
	}
	if err := incidents.ValidateEscalate(inc, "exec"); !errors.Is(err, incidents.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for Escalate after Resolved, got %v", err)
	}
	if err := incidents.Resolve(inc, "carol", "done", "", resolveTime); !errors.Is(err, incidents.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for Resolve after Resolved, got %v", err)
	}
}

func TestResolveDirectlyFromTriggered(t *testing.T) {
	inc := makeIncident("inc-2", oncallv1alpha1.SeveritySev3, oncallv1alpha1.PhaseTriggered)
	if err := incidents.Resolve(inc, "", "Transient spike cleared.", "", baseTime); err != nil {
		t.Fatalf("Resolve from Triggered failed: %v", err)
	}
	if inc.Status.Phase != oncallv1alpha1.PhaseResolved || inc.Status.ResolvedBy != "unknown" {
		t.Fatalf("unexpected status: %+v", inc.Status)
	}
}

func TestComputeSummary(t *testing.T) {
	items := []oncallv1alpha1.Incident{
		*makeIncident("a", oncallv1alpha1.SeveritySev1, ""),
		*makeIncident("b", oncallv1alpha1.SeveritySev1, oncallv1alpha1.PhaseAcknowledged),
		*makeIncident("c", oncallv1alpha1.SeveritySev2, oncallv1alpha1.PhaseResolved),
		*makeIncident("d", oncallv1alpha1.SeveritySev4, oncallv1alpha1.PhaseTriggered),
	}
	s := incidents.ComputeSummary(items)
	if s.Total != 4 || s.Open != 3 {
		t.Fatalf("total=%d open=%d, want 4 and 3", s.Total, s.Open)
	}
	if s.ByPhase[oncallv1alpha1.PhaseTriggered] != 2 || s.ByPhase[oncallv1alpha1.PhaseAcknowledged] != 1 || s.ByPhase[oncallv1alpha1.PhaseResolved] != 1 {
		t.Fatalf("unexpected byPhase: %+v", s.ByPhase)
	}
	if s.BySeverity[oncallv1alpha1.SeveritySev1] != 2 || s.BySeverity[oncallv1alpha1.SeveritySev2] != 1 || s.BySeverity[oncallv1alpha1.SeveritySev3] != 0 || s.BySeverity[oncallv1alpha1.SeveritySev4] != 1 {
		t.Fatalf("unexpected bySeverity: %+v", s.BySeverity)
	}
}

func TestBuildPostmortemDraft(t *testing.T) {
	inc := makeIncident("inc-pm", oncallv1alpha1.SeveritySev1, oncallv1alpha1.PhaseResolved)
	draft := incidents.BuildPostmortemDraft(inc, []incidents.TimelineSummaryLine{
		{CreatedAt: baseTime, EventType: "created", Actor: "oncall-controller", Message: "Incident opened."},
	})
	for _, want := range []string{"# Postmortem:", "`inc-pm`", "sev1", "checkout-api", "Incident opened."} {
		if !strings.Contains(draft, want) {
			t.Fatalf("draft missing %q:\n%s", want, draft)
		}
	}
}
