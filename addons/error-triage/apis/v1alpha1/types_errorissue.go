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

const (
	// Error issue severity levels.
	LevelFatal   = "fatal"
	LevelError   = "error"
	LevelWarning = "warning"

	// Error issue lifecycle phases.
	PhaseUnresolved = "Unresolved"
	PhaseTriaged    = "Triaged"
	PhaseIgnored    = "Ignored"
	PhaseResolved   = "Resolved"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=errorissues,scope=Cluster
// +kubebuilder:printcolumn:name="Source",type="string",JSONPath=".spec.sourceRef"
// +kubebuilder:printcolumn:name="Level",type="string",JSONPath=".spec.level"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Events",type="integer",JSONPath=".spec.eventCount"
// +kubebuilder:printcolumn:name="Users",type="integer",JSONPath=".spec.userCount"
// +kubebuilder:printcolumn:name="Assignee",type="string",JSONPath=".status.assignee"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ErrorIssue represents one production exception synchronized from an ErrorSource.
// Triage mutations (assign, resolve, ignore, reopen) update status and append
// durable audit rows to the add-on's workspace-scoped Postgres table.
type ErrorIssue struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ErrorIssueSpec   `json:"spec,omitempty"`
	Status            ErrorIssueStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ErrorIssueList is a list of ErrorIssues.
type ErrorIssueList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ErrorIssue `json:"items"`
}

// ErrorIssueSpec captures the immutable/source-synced attributes of an error.
type ErrorIssueSpec struct {
	// SourceRef names the ErrorSource that originated this issue.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	SourceRef string `json:"sourceRef"`
	// ExternalID is the issue identifier in the upstream provider.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ExternalID string `json:"externalID"`
	// Title is the short headline of the exception.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Title string `json:"title"`
	// Culprit is the function, route, or transaction blamed for the exception.
	//
	// +kubebuilder:validation:MaxLength=512
	// +optional
	Culprit string `json:"culprit,omitempty"`
	// Service is the emitting service or component name.
	//
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Service string `json:"service,omitempty"`
	// Level is the severity: fatal, error, or warning.
	//
	// +kubebuilder:validation:Enum=fatal;error;warning
	// +kubebuilder:default=error
	// +optional
	Level string `json:"level,omitempty"`
	// EventCount is the total number of observed occurrences.
	//
	// +kubebuilder:validation:Minimum=0
	// +optional
	EventCount int64 `json:"eventCount,omitempty"`
	// UserCount is the estimated number of impacted users.
	//
	// +kubebuilder:validation:Minimum=0
	// +optional
	UserCount int64 `json:"userCount,omitempty"`
	// FirstSeen is the RFC3339 timestamp when the issue first occurred.
	// +optional
	FirstSeen string `json:"firstSeen,omitempty"`
	// LastSeen is the RFC3339 timestamp of the most recent occurrence.
	// +optional
	LastSeen string `json:"lastSeen,omitempty"`
	// StackSummary holds a concise formatted stack trace excerpt.
	// +optional
	StackSummary string `json:"stackSummary,omitempty"`
	// RepositoryRef optionally links this issue to a repository in the code add-on.
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	RepositoryRef string `json:"repositoryRef,omitempty"`
}

// ErrorIssueStatus holds the triage workflow state of an ErrorIssue.
type ErrorIssueStatus struct {
	// Phase is the triage lifecycle state: Unresolved, Triaged, Ignored, or Resolved.
	//
	// +kubebuilder:validation:Enum=Unresolved;Triaged;Ignored;Resolved
	// +kubebuilder:default=Unresolved
	// +optional
	Phase string `json:"phase,omitempty"`
	// Assignee is the owner currently triaging the issue.
	// +optional
	Assignee string `json:"assignee,omitempty"`
	// TriageNote holds the latest triage, ignore, resolution, or reopen note.
	// +optional
	TriageNote string `json:"triageNote,omitempty"`
	// LinkedPR links a fix pull request URL or reference.
	// +optional
	LinkedPR string `json:"linkedPR,omitempty"`
	// ResolvedBy is the identity that resolved the issue.
	// +optional
	ResolvedBy string `json:"resolvedBy,omitempty"`
	// ResolvedAt is when the issue was resolved.
	// +optional
	ResolvedAt *metav1.Time `json:"resolvedAt,omitempty"`
	// ObservedGeneration is the metadata.generation last processed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions carry Ready status for the issue.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
