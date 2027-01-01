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

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=checkinprompts,scope=Cluster
// +kubebuilder:printcolumn:name="Team",type="string",JSONPath=".spec.teamRef"
// +kubebuilder:printcolumn:name="Cadence",type="string",JSONPath=".spec.cadence"
// +kubebuilder:printcolumn:name="Entries",type="integer",JSONPath=".status.entryCount"
// +kubebuilder:printcolumn:name="LastEntry",type="string",JSONPath=".status.lastEntryDate"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// CheckinPrompt defines a structured set of check-in questions for a StandupTeam.
type CheckinPrompt struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              CheckinPromptSpec   `json:"spec,omitempty"`
	Status            CheckinPromptStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CheckinPromptList is a list of CheckinPrompts.
type CheckinPromptList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CheckinPrompt `json:"items"`
}

// PromptQuestion defines a single question inside a CheckinPrompt.
type PromptQuestion struct {
	// ID uniquely identifies the question within the prompt.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9_]*[a-z0-9])?$`
	ID string `json:"id"`
	// Text is the prompt wording shown to team members.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=500
	Text string `json:"text"`
	// Required marks whether an answer is required on submission.
	// +optional
	Required bool `json:"required,omitempty"`
	// Kind selects the input type: text, blocker, or mood.
	// +kubebuilder:validation:Enum=text;blocker;mood
	// +kubebuilder:default="text"
	// +optional
	Kind string `json:"kind,omitempty"`
}

// CheckinPromptSpec configures a prompt template bound to one StandupTeam.
type CheckinPromptSpec struct {
	// TeamRef is the metadata.name of the owning StandupTeam.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	TeamRef string `json:"teamRef"`
	// Title is the prompt's human-friendly title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	Title string `json:"title"`
	// Cadence describes how often this prompt runs: daily, weekly, or retro.
	// +kubebuilder:validation:Enum=daily;weekly;retro
	// +kubebuilder:default="daily"
	// +optional
	Cadence string `json:"cadence,omitempty"`
	// Questions is the ordered list of custom prompt questions.
	// +kubebuilder:validation:MaxItems=20
	// +listType=map
	// +listMapKey=id
	// +optional
	Questions []PromptQuestion `json:"questions,omitempty"`
	// Active controls whether new entries are accepted for this prompt.
	// +kubebuilder:default=true
	// +optional
	Active *bool `json:"active,omitempty"`
}

// IsActive returns true when spec.active is nil or true.
func (p *CheckinPrompt) IsActive() bool {
	return p.Spec.Active == nil || *p.Spec.Active
}

// CheckinPromptStatus holds reconciled prompt statistics.
type CheckinPromptStatus struct {
	// EntryCount is the total number of stored entries for this prompt.
	// +optional
	EntryCount int32 `json:"entryCount,omitempty"`
	// LastEntryDate is the most recent entry date (YYYY-MM-DD).
	// +optional
	LastEntryDate string `json:"lastEntryDate,omitempty"`
	// ParticipationBps30d is the 30-day participation rate in basis points (0..10000).
	// +optional
	ParticipationBps30d int64 `json:"participationBps30d,omitempty"`
	// ObservedGeneration is the last spec generation observed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions records the prompt's readiness condition.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
