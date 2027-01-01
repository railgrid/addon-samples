/*
Copyright 2026 The Railgrid Contributors.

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

// ConditionReady is True once the add-on has reconciled the object's status
// for its current spec.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=jobopenings,scope=Cluster
// +kubebuilder:printcolumn:name="Code",type="string",JSONPath=".spec.code"
// +kubebuilder:printcolumn:name="Department",type="string",JSONPath=".spec.department"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Headcount",type="integer",JSONPath=".spec.headcount"
// +kubebuilder:printcolumn:name="Hired",type="integer",JSONPath=".status.hiredCount"
// +kubebuilder:printcolumn:name="Candidates",type="integer",JSONPath=".status.candidateCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// JobOpening is an open, draft, paused, or closed hiring requisition.
type JobOpening struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              JobOpeningSpec   `json:"spec,omitempty"`
	Status            JobOpeningStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// JobOpeningList is a list of JobOpenings.
type JobOpeningList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []JobOpening `json:"items"`
}

// JobOpeningSpec describes a hiring requisition.
type JobOpeningSpec struct {
	// Title is the role title, e.g. "Staff Platform Engineer".
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	Title string `json:"title"`
	// Code is the requisition identifier, e.g. "REQ-2026-014".
	// +kubebuilder:validation:MaxLength=40
	// +optional
	Code string `json:"code,omitempty"`
	// Department is the owning organization unit.
	// +kubebuilder:validation:MaxLength=80
	// +optional
	Department string `json:"department,omitempty"`
	// Location is the primary office or remote policy.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Location string `json:"location,omitempty"`
	// EmploymentType classifies the role.
	// +kubebuilder:validation:Enum=full_time;part_time;contract;intern
	// +kubebuilder:default=full_time
	// +optional
	EmploymentType string `json:"employmentType,omitempty"`
	// HiringManager is the hiring manager's name or email.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	HiringManager string `json:"hiringManager,omitempty"`
	// Recruiter is the assigned recruiter's name or email.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Recruiter string `json:"recruiter,omitempty"`
	// State is the lifecycle state of the requisition.
	// +kubebuilder:validation:Enum=draft;open;paused;closed
	// +kubebuilder:default=open
	// +optional
	State string `json:"state,omitempty"`
	// Headcount is the target number of hires for this requisition.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=500
	// +kubebuilder:default=1
	// +optional
	Headcount int32 `json:"headcount,omitempty"`
	// SalaryMinCents is the lower bound of the annual base salary band in minor units.
	// +kubebuilder:validation:Minimum=0
	// +optional
	SalaryMinCents int64 `json:"salaryMinCents,omitempty"`
	// SalaryMaxCents is the upper bound of the annual base salary band in minor units.
	// +kubebuilder:validation:Minimum=0
	// +optional
	SalaryMaxCents int64 `json:"salaryMaxCents,omitempty"`
	// OpenedAt is the UTC date (YYYY-MM-DD) or RFC 3339 timestamp when the requisition opened.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	OpenedAt string `json:"openedAt,omitempty"`
	// TargetCloseDate is the planned UTC close date (YYYY-MM-DD).
	// +kubebuilder:validation:MaxLength=32
	// +optional
	TargetCloseDate string `json:"targetCloseDate,omitempty"`
	// RubricCriteria lists the structured interview evaluation criteria (1-4 scale).
	// Defaults to ["Technical Depth", "System Design", "Collaboration", "Execution"].
	// +kubebuilder:validation:MaxItems=12
	// +optional
	RubricCriteria []string `json:"rubricCriteria,omitempty"`
	// Notes holds hiring plan context, sourcing notes, or role description highlights.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// JobOpeningStatus summarizes derived hiring metrics for a JobOpening.
type JobOpeningStatus struct {
	// CandidateCount is the total number of candidates linked to this opening.
	// +optional
	CandidateCount int32 `json:"candidateCount,omitempty"`
	// ActiveCandidateCount is the number of candidates not in a terminal stage.
	// +optional
	ActiveCandidateCount int32 `json:"activeCandidateCount,omitempty"`
	// HiredCount is the number of candidates in the hired stage.
	// +optional
	HiredCount int32 `json:"hiredCount,omitempty"`
	// OfferCount is the number of candidates currently in the offer stage.
	// +optional
	OfferCount int32 `json:"offerCount,omitempty"`
	// ScorecardCount is the total number of submitted interview scorecards.
	// +optional
	ScorecardCount int32 `json:"scorecardCount,omitempty"`
	// DaysOpen is the number of UTC calendar days since openedAt (or creation).
	// +optional
	DaysOpen int32 `json:"daysOpen,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
