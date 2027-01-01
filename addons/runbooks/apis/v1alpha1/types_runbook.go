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

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ConditionReady is True once the add-on has reconciled the object for its
// current generation.
const ConditionReady = "Ready"

// Runbook severity values.
const (
	SeveritySev1    = "sev1"
	SeveritySev2    = "sev2"
	SeveritySev3    = "sev3"
	SeverityRoutine = "routine"
)

// Runbook category values.
const (
	CategoryIncident    = "incident"
	CategoryDeployment  = "deployment"
	CategoryDatabase    = "database"
	CategorySecurity    = "security"
	CategoryMaintenance = "maintenance"
)

// RunbookExecution environment values.
const (
	EnvProd    = "prod"
	EnvStaging = "staging"
	EnvDev     = "dev"
)

// RunbookExecution state values.
const (
	ExecutionStateRunning   = "running"
	ExecutionStateCompleted = "completed"
	ExecutionStateFailed    = "failed"
	ExecutionStateAborted   = "aborted"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=runbooks,scope=Cluster
// +kubebuilder:printcolumn:name="Title",type="string",JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Service",type="string",JSONPath=".spec.service"
// +kubebuilder:printcolumn:name="Severity",type="string",JSONPath=".spec.severity"
// +kubebuilder:printcolumn:name="Steps",type="integer",JSONPath=".status.stepCount"
// +kubebuilder:printcolumn:name="Runs",type="integer",JSONPath=".status.executionCount"
// +kubebuilder:printcolumn:name="SuccessBps",type="integer",JSONPath=".status.successRateBps"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Runbook is a reusable incident or operational procedure with ordered steps,
// optional command snippets, approval gates, and rollback notes.
type Runbook struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              RunbookSpec   `json:"spec,omitempty"`
	Status            RunbookStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// RunbookList is a list of Runbooks.
type RunbookList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Runbook `json:"items"`
}

// RunbookSpec describes a runbook template and its ordered steps.
type RunbookSpec struct {
	// Title is the human-readable runbook title.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	Title string `json:"title"`

	// Slug is an optional URL-friendly identifier.
	//
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Slug string `json:"slug,omitempty"`

	// Service is the service or component this runbook operates on.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Service string `json:"service"`

	// Owner is the team or person responsible for keeping the runbook current.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	Owner string `json:"owner"`

	// Severity classifies the operational urgency of the runbook.
	//
	// +kubebuilder:validation:Enum=sev1;sev2;sev3;routine
	// +kubebuilder:default=sev2
	Severity string `json:"severity"`

	// Category groups the runbook by operational domain.
	//
	// +kubebuilder:validation:Enum=incident;deployment;database;security;maintenance
	// +kubebuilder:default=incident
	Category string `json:"category"`

	// Description summarizes scope, prerequisites, and expected outcome.
	//
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Description string `json:"description,omitempty"`

	// EstimatedMinutes is the expected total execution duration in minutes.
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=1440
	// +kubebuilder:default=30
	// +optional
	EstimatedMinutes int32 `json:"estimatedMinutes,omitempty"`

	// Tags are free-form discovery labels.
	//
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`

	// Steps are the ordered executable procedures for this runbook.
	//
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=50
	// +listType=map
	// +listMapKey=id
	Steps []RunbookStep `json:"steps"`

	// Active indicates whether the runbook is ready for operational use.
	//
	// +kubebuilder:default=true
	// +optional
	Active bool `json:"active"`

	// Version is the revision number of the runbook template.
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=1
	// +optional
	Version int32 `json:"version,omitempty"`
}

// RunbookStep defines one ordered step inside a Runbook.
type RunbookStep struct {
	// ID uniquely identifies the step within the runbook.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	ID string `json:"id"`

	// Title is the short action heading for this step.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	Title string `json:"title"`

	// Description gives detailed operator instructions.
	//
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Description string `json:"description,omitempty"`

	// Command is an optional copy-ready CLI or SQL snippet.
	//
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Command string `json:"command,omitempty"`

	// OwnerRole names the role expected to execute this step (e.g. "IC", "SRE", "DBA").
	//
	// +kubebuilder:validation:MaxLength=64
	// +optional
	OwnerRole string `json:"ownerRole,omitempty"`

	// ExpectedMinutes is the estimated duration of this step in minutes.
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=480
	// +kubebuilder:default=5
	// +optional
	ExpectedMinutes int32 `json:"expectedMinutes,omitempty"`

	// RequiresApproval prevents skipping this step without an explicit override reason
	// and blocks downstream completion while still pending.
	//
	// +optional
	RequiresApproval bool `json:"requiresApproval,omitempty"`

	// RollbackNote describes how to undo this step if recovery fails.
	//
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	RollbackNote string `json:"rollbackNote,omitempty"`
}

// RunbookStatus summarizes execution reliability and reconciliation state.
type RunbookStatus struct {
	// StepCount is the number of ordered steps in the runbook.
	// +optional
	StepCount int32 `json:"stepCount,omitempty"`

	// ExecutionCount is the total number of executions referencing this runbook.
	// +optional
	ExecutionCount int32 `json:"executionCount,omitempty"`

	// SucceededCount is the number of completed executions.
	// +optional
	SucceededCount int32 `json:"succeededCount,omitempty"`

	// FailedCount is the number of failed or aborted executions.
	// +optional
	FailedCount int32 `json:"failedCount,omitempty"`

	// SuccessRateBps is the exact integer success rate in basis points (0..10000),
	// computed as succeededCount * 10000 / terminalCount.
	// +optional
	SuccessRateBps int64 `json:"successRateBps,omitempty"`

	// AvgDurationMinutes is the integer average duration across terminal executions.
	// +optional
	AvgDurationMinutes int32 `json:"avgDurationMinutes,omitempty"`

	// LastExecutedAt is the start timestamp of the most recent execution.
	// +optional
	LastExecutedAt *metav1.Time `json:"lastExecutedAt,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=runbookexecutions,scope=Cluster
// +kubebuilder:printcolumn:name="Runbook",type="string",JSONPath=".spec.runbookRef"
// +kubebuilder:printcolumn:name="Env",type="string",JSONPath=".spec.environment"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="ProgressBps",type="integer",JSONPath=".status.progressBps"
// +kubebuilder:printcolumn:name="DurationSec",type="integer",JSONPath=".status.durationSeconds"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// RunbookExecution records a single operational run of a Runbook. Its ordered
// step states live in Postgres (runbook_step_runs), keyed by execution UID.
type RunbookExecution struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              RunbookExecutionSpec   `json:"spec,omitempty"`
	Status            RunbookExecutionStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// RunbookExecutionList is a list of RunbookExecutions.
type RunbookExecutionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RunbookExecution `json:"items"`
}

// RunbookExecutionSpec describes the execution metadata and lifecycle state.
type RunbookExecutionSpec struct {
	// RunbookRef is the object name of the parent Runbook.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	RunbookRef string `json:"runbookRef"`

	// Title is a human-readable label for this execution instance.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	Title string `json:"title"`

	// IncidentRef optionally references an incident identifier (e.g. INC-2026-041).
	//
	// +kubebuilder:validation:MaxLength=64
	// +optional
	IncidentRef string `json:"incidentRef,omitempty"`

	// TriggeredBy names the operator or system that started this execution.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	TriggeredBy string `json:"triggeredBy"`

	// Environment is the target runtime environment.
	//
	// +kubebuilder:validation:Enum=prod;staging;dev
	// +kubebuilder:default=prod
	Environment string `json:"environment"`

	// State is the lifecycle state of this execution.
	//
	// +kubebuilder:validation:Enum=running;completed;failed;aborted
	// +kubebuilder:default=running
	State string `json:"state"`

	// Summary captures the final outcome or handoff notes.
	//
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Summary string `json:"summary,omitempty"`

	// StartedAt is when execution began.
	//
	// +optional
	StartedAt *metav1.Time `json:"startedAt,omitempty"`

	// FinishedAt is when execution reached a terminal state.
	//
	// +optional
	FinishedAt *metav1.Time `json:"finishedAt,omitempty"`

	// AbortReason records why an execution was aborted.
	//
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	AbortReason string `json:"abortReason,omitempty"`
}

// RunbookExecutionStatus summarizes live step progress from Postgres.
type RunbookExecutionStatus struct {
	// TotalSteps is the total materialized step count.
	// +optional
	TotalSteps int32 `json:"totalSteps,omitempty"`

	// CompletedSteps is the number of completed steps.
	// +optional
	CompletedSteps int32 `json:"completedSteps,omitempty"`

	// SkippedSteps is the number of skipped steps.
	// +optional
	SkippedSteps int32 `json:"skippedSteps,omitempty"`

	// FailedSteps is the number of failed steps.
	// +optional
	FailedSteps int32 `json:"failedSteps,omitempty"`

	// PendingSteps is the number of pending or in-progress steps.
	// +optional
	PendingSteps int32 `json:"pendingSteps,omitempty"`

	// ProgressBps is the exact integer completion ratio in basis points (0..10000).
	// +optional
	ProgressBps int64 `json:"progressBps,omitempty"`

	// DurationSeconds is the elapsed or final duration in whole seconds.
	// +optional
	DurationSeconds int64 `json:"durationSeconds,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
