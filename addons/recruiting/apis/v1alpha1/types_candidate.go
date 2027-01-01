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

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=candidates,scope=Cluster
// +kubebuilder:printcolumn:name="Candidate",type="string",JSONPath=".spec.fullName"
// +kubebuilder:printcolumn:name="Job",type="string",JSONPath=".spec.jobRef"
// +kubebuilder:printcolumn:name="Stage",type="string",JSONPath=".spec.stage"
// +kubebuilder:printcolumn:name="Source",type="string",JSONPath=".spec.source"
// +kubebuilder:printcolumn:name="Scorecards",type="integer",JSONPath=".status.scorecardCount"
// +kubebuilder:printcolumn:name="AvgScore",type="integer",JSONPath=".status.avgScoreHundredths"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Candidate represents an applicant tracked against a JobOpening.
type Candidate struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              CandidateSpec   `json:"spec,omitempty"`
	Status            CandidateStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CandidateList is a list of Candidates.
type CandidateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Candidate `json:"items"`
}

// CandidateSpec describes an applicant and their current pipeline position.
type CandidateSpec struct {
	// JobRef is the object name of the parent JobOpening.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	JobRef string `json:"jobRef"`
	// FullName is the candidate's display name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	FullName string `json:"fullName"`
	// Email is the candidate's contact email address.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Email string `json:"email"`
	// Source tracks how the candidate entered the pipeline.
	// +kubebuilder:validation:Enum=referral;inbound;outbound;agency;internal
	// +kubebuilder:default=inbound
	// +optional
	Source string `json:"source,omitempty"`
	// Stage is the candidate's current pipeline stage.
	// +kubebuilder:validation:Enum=applied;screen;interview;onsite;offer;hired;rejected;withdrawn
	// +kubebuilder:default=applied
	// +optional
	Stage string `json:"stage,omitempty"`
	// CurrentCompany is the candidate's current or most recent employer.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	CurrentCompany string `json:"currentCompany,omitempty"`
	// Location is the candidate's city, region, or time zone.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Location string `json:"location,omitempty"`
	// PortfolioURL links to a portfolio, GitHub, LinkedIn, or resume URL.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	PortfolioURL string `json:"portfolioUrl,omitempty"`
	// Referrer is the employee who referred the candidate (when source=referral).
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Referrer string `json:"referrer,omitempty"`
	// AppliedAt is the UTC date (YYYY-MM-DD) or RFC 3339 timestamp when they applied.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	AppliedAt string `json:"appliedAt,omitempty"`
	// StageEnteredAt is the UTC date (YYYY-MM-DD) or RFC 3339 timestamp when they entered the current stage.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	StageEnteredAt string `json:"stageEnteredAt,omitempty"`
	// RejectionReason records why a candidate was rejected or withdrew.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	RejectionReason string `json:"rejectionReason,omitempty"`
	// Notes holds recruiter context, compensation expectations, or scheduling notes.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	Notes string `json:"notes,omitempty"`
	// InterviewPacketDocRef links to a published Worksuite Interview Packet / Offer Brief document.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	InterviewPacketDocRef string `json:"interviewPacketDocRef,omitempty"`
	// OnboardingJourneyRef links to a started addon-onboarding employee journey.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	OnboardingJourneyRef string `json:"onboardingJourneyRef,omitempty"`
	// ScheduledBookingRef stores the latest addon-scheduler interview booking ID.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	ScheduledBookingRef string `json:"scheduledBookingRef,omitempty"`
	// RepositoryRef links to a Code take-home repository.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	RepositoryRef string `json:"repositoryRef,omitempty"`
	// PullRequestRef links to a Code take-home pull request.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	PullRequestRef string `json:"pullRequestRef,omitempty"`
}

// CandidateStatus summarizes derived interview scorecard metrics for a Candidate.
type CandidateStatus struct {
	// ScorecardCount is the number of submitted interview scorecards.
	// +optional
	ScorecardCount int32 `json:"scorecardCount,omitempty"`
	// AvgScoreHundredths is the mean overall score multiplied by 100 (e.g. 375 = 3.75 / 4.00).
	// +optional
	AvgScoreHundredths int64 `json:"avgScoreHundredths,omitempty"`
	// StrongYesCount is the number of strong_yes recommendations.
	// +optional
	StrongYesCount int32 `json:"strongYesCount,omitempty"`
	// NoHireCount is the number of no or strong_no recommendations.
	// +optional
	NoHireCount int32 `json:"noHireCount,omitempty"`
	// DaysInPipeline is the UTC calendar days since appliedAt (or creation).
	// +optional
	DaysInPipeline int32 `json:"daysInPipeline,omitempty"`
	// DaysInStage is the UTC calendar days since stageEnteredAt (or appliedAt/creation).
	// +optional
	DaysInStage int32 `json:"daysInStage,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
