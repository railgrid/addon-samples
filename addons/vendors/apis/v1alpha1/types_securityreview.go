/*
Copyright 2026 The Railgrid Contrib Authors.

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
// +kubebuilder:resource:path=securityreviews,scope=Cluster
// +kubebuilder:printcolumn:name="Vendor",type="string",JSONPath=".spec.vendorRef"
// +kubebuilder:printcolumn:name="Type",type="string",JSONPath=".spec.reviewType"
// +kubebuilder:printcolumn:name="Status",type="string",JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="ComplianceBps",type="integer",JSONPath=".status.complianceBps"
// +kubebuilder:printcolumn:name="Findings",type="integer",JSONPath=".status.openFindingsCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// SecurityReview represents a formal security & compliance review cycle for a Vendor.
// Control questionnaire items and findings live in Postgres (vendor_assessments).
type SecurityReview struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              SecurityReviewSpec   `json:"spec,omitempty"`
	Status            SecurityReviewStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SecurityReviewList is a list of SecurityReviews.
type SecurityReviewList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SecurityReview `json:"items"`
}

// SecurityReviewSpec defines the review scope, assignee, and lifecycle state.
type SecurityReviewSpec struct {
	// VendorRef is the object name of the parent Vendor.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	VendorRef string `json:"vendorRef"`
	// Title is a concise title for the review.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	Title string `json:"title"`
	// ReviewType identifies what triggered the review.
	// +kubebuilder:validation:Enum=onboarding;annual;incident;renewal
	// +kubebuilder:default=onboarding
	// +optional
	ReviewType string `json:"reviewType,omitempty"`
	// ReviewerEmail is the security reviewer assigned to this review.
	// +kubebuilder:validation:MaxLength=160
	// +optional
	ReviewerEmail string `json:"reviewerEmail,omitempty"`
	// Status is the review decision state.
	// +kubebuilder:validation:Enum=pending;in_progress;approved;conditional;rejected
	// +kubebuilder:default=pending
	// +optional
	Status string `json:"status,omitempty"`
	// TargetDate is the target completion date (YYYY-MM-DD).
	// +kubebuilder:validation:MaxLength=32
	// +optional
	TargetDate string `json:"targetDate,omitempty"`
	// CompletedAt is the RFC 3339 timestamp when the review was finalized.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	CompletedAt string `json:"completedAt,omitempty"`
	// Summary records the final reviewer assessment summary.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Summary string `json:"summary,omitempty"`
	// ConditionsNote records required remediation conditions or override reasons.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	ConditionsNote string `json:"conditionsNote,omitempty"`
}

// SecurityReviewStatus summarizes assessment results stored in Postgres.
type SecurityReviewStatus struct {
	// AssessmentCount is the total number of control items in the checklist.
	// +optional
	AssessmentCount int32 `json:"assessmentCount,omitempty"`
	// PassedCount is the number of passed control items.
	// +optional
	PassedCount int32 `json:"passedCount,omitempty"`
	// FailedCount is the number of failed control items.
	// +optional
	FailedCount int32 `json:"failedCount,omitempty"`
	// NACount is the number of not-applicable control items.
	// +optional
	NACount int32 `json:"naCount,omitempty"`
	// OpenFindingsCount is the number of failed items whose remediation is open.
	// +optional
	OpenFindingsCount int32 `json:"openFindingsCount,omitempty"`
	// ComplianceBps is passed * 10000 / (passed + failed), exact integer basis points.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=10000
	// +optional
	ComplianceBps int64 `json:"complianceBps,omitempty"`
	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
