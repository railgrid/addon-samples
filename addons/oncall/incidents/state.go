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

// Package incidents holds the pure lifecycle state machine, summary aggregation,
// and postmortem draft formatting for Incident objects.
package incidents

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
)

// ErrInvalidTransition is returned when a requested incident lifecycle action
// is not permitted in the incident's current phase.
var ErrInvalidTransition = errors.New("invalid incident phase transition")

// ErrInvalidInput is returned when required verb input is missing or blank.
var ErrInvalidInput = errors.New("invalid incident action input")

// EffectivePhase returns the incident's phase, defaulting empty to Triggered.
func EffectivePhase(inc *oncallv1alpha1.Incident) string {
	if inc == nil || inc.Status.Phase == "" {
		return oncallv1alpha1.PhaseTriggered
	}
	return inc.Status.Phase
}

// Ack transitions a Triggered incident to Acknowledged and records actor/time.
func Ack(inc *oncallv1alpha1.Incident, actor string, now time.Time) error {
	if inc == nil {
		return fmt.Errorf("%w: incident is required", ErrInvalidInput)
	}
	phase := EffectivePhase(inc)
	switch phase {
	case oncallv1alpha1.PhaseTriggered:
		ts := metav1.NewTime(now.UTC())
		inc.Status.Phase = oncallv1alpha1.PhaseAcknowledged
		inc.Status.AcknowledgedBy = normalizeActor(actor)
		inc.Status.AcknowledgedAt = &ts
		meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
			Type:               oncallv1alpha1.ConditionReady,
			Status:             metav1.ConditionTrue,
			Reason:             "Acknowledged",
			Message:            fmt.Sprintf("Acknowledged by %s.", inc.Status.AcknowledgedBy),
			ObservedGeneration: inc.Generation,
		})
		return nil
	case oncallv1alpha1.PhaseAcknowledged:
		return fmt.Errorf("%w: incident is already Acknowledged", ErrInvalidTransition)
	case oncallv1alpha1.PhaseResolved:
		return fmt.Errorf("%w: cannot acknowledge a Resolved incident", ErrInvalidTransition)
	default:
		return fmt.Errorf("%w: unknown phase %q", ErrInvalidTransition, phase)
	}
}

// ValidateEscalate checks whether an incident can be escalated to target.
func ValidateEscalate(inc *oncallv1alpha1.Incident, target string) error {
	if inc == nil {
		return fmt.Errorf("%w: incident is required", ErrInvalidInput)
	}
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("%w: target is required", ErrInvalidInput)
	}
	if EffectivePhase(inc) == oncallv1alpha1.PhaseResolved {
		return fmt.Errorf("%w: cannot escalate a Resolved incident", ErrInvalidTransition)
	}
	return nil
}

// Resolve transitions a Triggered or Acknowledged incident to Resolved, recording
// actor, timestamp, and an optional postmortem draft.
func Resolve(inc *oncallv1alpha1.Incident, actor, note, postmortemDraft string, now time.Time) error {
	if inc == nil {
		return fmt.Errorf("%w: incident is required", ErrInvalidInput)
	}
	if strings.TrimSpace(note) == "" {
		return fmt.Errorf("%w: note is required to resolve an incident", ErrInvalidInput)
	}
	phase := EffectivePhase(inc)
	if phase == oncallv1alpha1.PhaseResolved {
		return fmt.Errorf("%w: incident is already Resolved", ErrInvalidTransition)
	}
	if phase != oncallv1alpha1.PhaseTriggered && phase != oncallv1alpha1.PhaseAcknowledged {
		return fmt.Errorf("%w: unknown phase %q", ErrInvalidTransition, phase)
	}
	ts := metav1.NewTime(now.UTC())
	inc.Status.Phase = oncallv1alpha1.PhaseResolved
	inc.Status.ResolvedBy = normalizeActor(actor)
	inc.Status.ResolvedAt = &ts
	if draft := strings.TrimSpace(postmortemDraft); draft != "" {
		inc.Status.PostmortemDraft = draft
	}
	meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
		Type:               oncallv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Resolved",
		Message:            fmt.Sprintf("Resolved by %s.", inc.Status.ResolvedBy),
		ObservedGeneration: inc.Generation,
	})
	return nil
}

// SetPostmortemDraft saves a non-empty postmortem draft on the incident status.
func SetPostmortemDraft(inc *oncallv1alpha1.Incident, draft string) error {
	if inc == nil {
		return fmt.Errorf("%w: incident is required", ErrInvalidInput)
	}
	trimmed := strings.TrimSpace(draft)
	if trimmed == "" {
		return fmt.Errorf("%w: draft is required", ErrInvalidInput)
	}
	inc.Status.PostmortemDraft = trimmed
	return nil
}

// Summary aggregates incident counts by phase and severity for a workspace.
type Summary struct {
	Total      int            `json:"total"`
	Open       int            `json:"open"`
	ByPhase    map[string]int `json:"byPhase"`
	BySeverity map[string]int `json:"bySeverity"`
}

// ComputeSummary computes workspace-wide counts across incidents.
func ComputeSummary(items []oncallv1alpha1.Incident) Summary {
	s := Summary{
		Total: len(items),
		ByPhase: map[string]int{
			oncallv1alpha1.PhaseTriggered:    0,
			oncallv1alpha1.PhaseAcknowledged: 0,
			oncallv1alpha1.PhaseResolved:     0,
		},
		BySeverity: map[string]int{
			oncallv1alpha1.SeveritySev1: 0,
			oncallv1alpha1.SeveritySev2: 0,
			oncallv1alpha1.SeveritySev3: 0,
			oncallv1alpha1.SeveritySev4: 0,
		},
	}
	for i := range items {
		phase := EffectivePhase(&items[i])
		s.ByPhase[phase]++
		if phase != oncallv1alpha1.PhaseResolved {
			s.Open++
		}
		if sev := items[i].Spec.Severity; sev != "" {
			s.BySeverity[sev]++
		}
	}
	return s
}

// TimelineSummaryLine is a lightweight view used when building a default postmortem draft.
type TimelineSummaryLine struct {
	CreatedAt time.Time
	EventType string
	Actor     string
	Message   string
}

// BuildPostmortemDraft produces a structured markdown draft from an incident and its timeline.
func BuildPostmortemDraft(inc *oncallv1alpha1.Incident, events []TimelineSummaryLine) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Postmortem: %s\n\n", inc.Spec.Title)
	fmt.Fprintf(&b, "- **Incident:** `%s`\n", inc.Name)
	fmt.Fprintf(&b, "- **Severity:** %s\n", inc.Spec.Severity)
	fmt.Fprintf(&b, "- **Service:** %s\n", orDash(inc.Spec.Service))
	fmt.Fprintf(&b, "- **Connection:** %s\n", orDash(inc.Spec.ConnectionRef))
	fmt.Fprintf(&b, "- **Affected Edge:** %s\n", orDash(inc.Spec.AffectedEdge))
	fmt.Fprintf(&b, "- **Status:** %s\n", EffectivePhase(inc))
	if inc.Status.AcknowledgedBy != "" {
		fmt.Fprintf(&b, "- **Acknowledged By:** %s\n", inc.Status.AcknowledgedBy)
	}
	if inc.Status.ResolvedBy != "" {
		fmt.Fprintf(&b, "- **Resolved By:** %s\n", inc.Status.ResolvedBy)
	}
	b.WriteString("\n## Summary\n\n")
	if inc.Spec.Summary != "" {
		b.WriteString(inc.Spec.Summary + "\n")
	} else {
		b.WriteString("_Summarize customer impact and root cause._\n")
	}
	b.WriteString("\n## Timeline\n\n")
	if len(events) == 0 {
		b.WriteString("- No timeline events recorded yet.\n")
	} else {
		for _, ev := range events {
			fmt.Fprintf(&b, "- `%s` **%s** (%s): %s\n", ev.CreatedAt.UTC().Format(time.RFC3339), ev.EventType, ev.Actor, ev.Message)
		}
	}
	b.WriteString("\n## Follow-up Actions\n\n")
	b.WriteString("- [ ] Confirm root cause fix and add regression test\n")
	b.WriteString("- [ ] Review alerting thresholds and runbook steps\n")
	return b.String()
}

func normalizeActor(actor string) string {
	trimmed := strings.TrimSpace(actor)
	if trimmed == "" {
		return "unknown"
	}
	return trimmed
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}
