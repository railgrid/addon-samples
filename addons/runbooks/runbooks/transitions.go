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

package runbooks

import (
	"errors"
	"fmt"
	"strings"
)

// Valid step status values matching the runbook_step_runs CHECK constraint.
const (
	StepStatusPending    = "pending"
	StepStatusInProgress = "in_progress"
	StepStatusCompleted  = "completed"
	StepStatusSkipped    = "skipped"
	StepStatusFailed     = "failed"
)

// ErrInvalidTransition is returned when a requested step status change violates
// the step state machine.
var ErrInvalidTransition = errors.New("invalid step status transition")

// ErrApprovalRequired is returned when skipping an approval-gated step or
// advancing past an unfinished approval-gated step without an override reason.
var ErrApprovalRequired = errors.New("approval override reason required")

// ErrExecutionTerminal is returned when trying to mutate steps of an execution
// that has already completed, failed, or aborted.
var ErrExecutionTerminal = errors.New("execution is already terminal")

// IsValidStepStatus reports whether s is a supported step status.
func IsValidStepStatus(s string) bool {
	switch s {
	case StepStatusPending, StepStatusInProgress, StepStatusCompleted, StepStatusSkipped, StepStatusFailed:
		return true
	default:
		return false
	}
}

// IsTerminalExecutionState reports whether state is final.
func IsTerminalExecutionState(state string) bool {
	switch state {
	case "completed", "failed", "aborted":
		return true
	default:
		return false
	}
}

// IsTerminalStepStatus reports whether status is completed or skipped.
func IsTerminalStepStatus(status string) bool {
	return status == StepStatusCompleted || status == StepStatusSkipped
}

// ValidateStepTransition enforces valid state changes, approval skip guards,
// and approval-gate ordering across ordered steps.
func ValidateStepTransition(target StepRun, toStatus, overrideReason string, allSteps []StepRun) error {
	if !IsValidStepStatus(toStatus) {
		return fmt.Errorf("%w: unknown status %q", ErrInvalidTransition, toStatus)
	}
	if toStatus == StepStatusPending {
		return fmt.Errorf("%w: cannot reset step %q back to pending", ErrInvalidTransition, target.StepID)
	}
	fromStatus := target.Status
	if fromStatus == toStatus {
		return fmt.Errorf("%w: step %q is already %s", ErrInvalidTransition, target.StepID, toStatus)
	}
	if IsTerminalStepStatus(fromStatus) {
		return fmt.Errorf("%w: step %q is already %s and cannot move to %s", ErrInvalidTransition, target.StepID, fromStatus, toStatus)
	}

	reason := strings.TrimSpace(overrideReason)

	// Guard 1: cannot skip a step marked requiresApproval without an explicit overrideReason.
	if toStatus == StepStatusSkipped && target.RequiresApproval && reason == "" {
		return fmt.Errorf("%w: step %d (%s) requires approval; provide overrideReason to skip", ErrApprovalRequired, target.StepOrder, target.Title)
	}

	// Guard 2: cannot start or complete a step while an earlier requiresApproval
	// step is not completed/skipped, unless an explicit overrideReason is supplied.
	if (toStatus == StepStatusInProgress || toStatus == StepStatusCompleted) && reason == "" {
		for _, s := range allSteps {
			if s.StepOrder >= target.StepOrder {
				continue
			}
			if s.RequiresApproval && !IsTerminalStepStatus(s.Status) {
				return fmt.Errorf("%w: earlier approval-gated step %d (%s) is %s; finish it first or provide overrideReason", ErrApprovalRequired, s.StepOrder, s.Title, s.Status)
			}
		}
	}

	return nil
}
