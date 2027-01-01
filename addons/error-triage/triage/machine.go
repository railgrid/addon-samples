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

// Package triage implements the ErrorIssue state machine and workspace-scoped
// Postgres audit log operations.
package triage

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
)

const (
	// MaxNoteLen bounds triage, ignore, resolution, and reopen notes.
	MaxNoteLen = 1000
	// MaxAssigneeLen bounds assignee identifiers.
	MaxAssigneeLen = 128
	// MaxLinkedPRLen bounds PR links.
	MaxLinkedPRLen = 512

	ActionAssign  = "assign"
	ActionResolve = "resolve"
	ActionIgnore  = "ignore"
	ActionReopen  = "reopen"
)

// AssignInput is the payload for the assign verb.
type AssignInput struct {
	Assignee string `json:"assignee"`
	Note     string `json:"note,omitempty"`
}

// ResolveInput is the payload for the resolve verb.
type ResolveInput struct {
	Note     string `json:"note,omitempty"`
	LinkedPR string `json:"linkedPR,omitempty"`
}

// IgnoreInput is the payload for the ignore verb.
type IgnoreInput struct {
	Note string `json:"note"`
}

// ReopenInput is the payload for the reopen verb.
type ReopenInput struct {
	Note string `json:"note,omitempty"`
}

func checkLen(field, value string, required bool, maxLen int) error {
	trimmed := strings.TrimSpace(value)
	n := utf8.RuneCountInString(trimmed)
	if required && n == 0 {
		return fmt.Errorf("%s is required", field)
	}
	if n > maxLen {
		return fmt.Errorf("%s must be at most %d characters", field, maxLen)
	}
	return nil
}

// EffectivePhase returns the normalized phase for an ErrorIssueStatus.
func EffectivePhase(status errorsv1alpha1.ErrorIssueStatus) string {
	switch status.Phase {
	case errorsv1alpha1.PhaseUnresolved, errorsv1alpha1.PhaseTriaged, errorsv1alpha1.PhaseIgnored, errorsv1alpha1.PhaseResolved:
		return status.Phase
	default:
		return errorsv1alpha1.PhaseUnresolved
	}
}

// ApplyAssign assigns an issue and moves Unresolved issues to Triaged.
// Returns the updated status and the formatted triage log detail.
func ApplyAssign(current errorsv1alpha1.ErrorIssueStatus, in AssignInput) (errorsv1alpha1.ErrorIssueStatus, string, error) {
	if err := checkLen("assignee", in.Assignee, true, MaxAssigneeLen); err != nil {
		return current, "", err
	}
	if err := checkLen("note", in.Note, false, MaxNoteLen); err != nil {
		return current, "", err
	}
	next := current
	assignee := strings.TrimSpace(in.Assignee)
	note := strings.TrimSpace(in.Note)
	next.Assignee = assignee
	if EffectivePhase(next) == errorsv1alpha1.PhaseUnresolved {
		next.Phase = errorsv1alpha1.PhaseTriaged
	}
	if note != "" {
		next.TriageNote = note
	}
	detail := fmt.Sprintf("Assigned to %s", assignee)
	if note != "" {
		detail += ": " + note
	}
	return next, detail, nil
}

// ApplyResolve transitions an issue to Resolved.
func ApplyResolve(current errorsv1alpha1.ErrorIssueStatus, actor string, now time.Time, in ResolveInput) (errorsv1alpha1.ErrorIssueStatus, string, error) {
	if err := checkLen("note", in.Note, false, MaxNoteLen); err != nil {
		return current, "", err
	}
	if err := checkLen("linkedPR", in.LinkedPR, false, MaxLinkedPRLen); err != nil {
		return current, "", err
	}
	next := current
	note := strings.TrimSpace(in.Note)
	linkedPR := strings.TrimSpace(in.LinkedPR)
	t := metav1.NewTime(now.UTC())
	next.Phase = errorsv1alpha1.PhaseResolved
	next.ResolvedBy = strings.TrimSpace(actor)
	next.ResolvedAt = &t
	if note != "" {
		next.TriageNote = note
	}
	if linkedPR != "" {
		next.LinkedPR = linkedPR
	}
	detail := "Resolved issue"
	if linkedPR != "" {
		detail += " (PR: " + linkedPR + ")"
	}
	if note != "" {
		detail += ": " + note
	}
	return next, detail, nil
}

// ApplyIgnore transitions an issue to Ignored with a mandatory reason note.
func ApplyIgnore(current errorsv1alpha1.ErrorIssueStatus, in IgnoreInput) (errorsv1alpha1.ErrorIssueStatus, string, error) {
	if err := checkLen("note", in.Note, true, MaxNoteLen); err != nil {
		return current, "", err
	}
	next := current
	note := strings.TrimSpace(in.Note)
	next.Phase = errorsv1alpha1.PhaseIgnored
	next.TriageNote = note
	next.ResolvedBy = ""
	next.ResolvedAt = nil
	return next, "Ignored issue: " + note, nil
}

// ApplyReopen transitions an issue back to Unresolved and clears resolution fields.
func ApplyReopen(current errorsv1alpha1.ErrorIssueStatus, in ReopenInput) (errorsv1alpha1.ErrorIssueStatus, string, error) {
	if err := checkLen("note", in.Note, false, MaxNoteLen); err != nil {
		return current, "", err
	}
	next := current
	note := strings.TrimSpace(in.Note)
	next.Phase = errorsv1alpha1.PhaseUnresolved
	next.ResolvedBy = ""
	next.ResolvedAt = nil
	if note != "" {
		next.TriageNote = note
	}
	detail := "Reopened issue"
	if note != "" {
		detail += ": " + note
	}
	return next, detail, nil
}
