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

// ConditionReady is True once the add-on has reconciled the resource's derived state.
const ConditionReady = "Ready"

// RequestStatus values represent the lifecycle of a FeatureRequest.
const (
	StatusUnderReview = "under-review"
	StatusPlanned     = "planned"
	StatusInProgress  = "in-progress"
	StatusShipped     = "shipped"
	StatusClosed      = "closed"
)

// ChangelogCategory values classify a ChangelogEntry.
const (
	ChangelogCategoryFeature     = "feature"
	ChangelogCategoryImprovement = "improvement"
	ChangelogCategoryFix         = "fix"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=feedbackboards,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Requests",type="integer",JSONPath=".status.requestCount"
// +kubebuilder:printcolumn:name="Votes",type="integer",JSONPath=".status.totalVotes"
// +kubebuilder:printcolumn:name="Impact (c)",type="integer",JSONPath=".status.totalImpactCents"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// FeedbackBoard organizes related FeatureRequests into a product area or portal board.
type FeedbackBoard struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              FeedbackBoardSpec   `json:"spec,omitempty"`
	Status            FeedbackBoardStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// FeedbackBoardList is a list of FeedbackBoards.
type FeedbackBoardList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []FeedbackBoard `json:"items"`
}

// FeedbackBoardSpec defines a FeedbackBoard.
type FeedbackBoardSpec struct {
	// DisplayName is the human-readable title of the board.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`
	// Slug is the URL-friendly identifier for the board.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	Slug string `json:"slug"`
	// Description explains what feedback belongs on this board.
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	Description string `json:"description,omitempty"`
	// Category groups boards (e.g., core, integrations, platform).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Category string `json:"category,omitempty"`
	// DefaultStatus is assigned to new requests on this board.
	// +kubebuilder:validation:Enum=under-review;planned;in-progress;shipped;closed
	// +kubebuilder:default=under-review
	// +optional
	DefaultStatus string `json:"defaultStatus,omitempty"`
}

// FeedbackBoardStatus reports aggregated metrics for requests on this board.
type FeedbackBoardStatus struct {
	// RequestCount is the number of FeatureRequests referencing this board.
	// +optional
	RequestCount int `json:"requestCount,omitempty"`
	// TotalVotes is the sum of deduplicated votes across the board's requests.
	// +optional
	TotalVotes int `json:"totalVotes,omitempty"`
	// TotalImpactCents is the sum of ARR impact in cents across the board's requests.
	// +optional
	TotalImpactCents int64 `json:"totalImpactCents,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=featurerequests,scope=Cluster
// +kubebuilder:printcolumn:name="Board",type="string",JSONPath=".spec.boardRef"
// +kubebuilder:printcolumn:name="Status",type="string",JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="Votes",type="integer",JSONPath=".status.voteCount"
// +kubebuilder:printcolumn:name="Priority",type="string",JSONPath=".status.priorityScore"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// FeatureRequest represents a customer or team idea tracked through discovery to delivery.
type FeatureRequest struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              FeatureRequestSpec   `json:"spec,omitempty"`
	Status            FeatureRequestStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// FeatureRequestList is a list of FeatureRequests.
type FeatureRequestList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []FeatureRequest `json:"items"`
}

// FeatureRequestSpec describes a feature request.
type FeatureRequestSpec struct {
	// BoardRef is the object name of the FeedbackBoard this request belongs to.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	BoardRef string `json:"boardRef"`
	// Title is a concise summary of the requested capability.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`
	// Description provides problem context, user impact, and proposed solution.
	// +kubebuilder:validation:MaxLength=5000
	// +optional
	Description string `json:"description,omitempty"`
	// Status tracks the roadmap stage of the request.
	// +kubebuilder:validation:Enum=under-review;planned;in-progress;shipped;closed
	// +kubebuilder:default=under-review
	// +optional
	Status string `json:"status,omitempty"`
	// Category classifies the request (e.g., security, analytics, api, ux).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Category string `json:"category,omitempty"`
	// TargetQuarter indicates the planned delivery window (e.g., Q1 2027).
	// +kubebuilder:validation:MaxLength=32
	// +optional
	TargetQuarter string `json:"targetQuarter,omitempty"`
	// AuthorEmail is the requester's email address.
	// +kubebuilder:validation:MaxLength=254
	// +optional
	AuthorEmail string `json:"authorEmail,omitempty"`
	// AuthorName is the requester's display name.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	AuthorName string `json:"authorName,omitempty"`
	// Tags are optional labels for filtering and discovery.
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// FeatureRequestStatus reports derived demand and prioritization metrics.
type FeatureRequestStatus struct {
	// VoteCount is the number of unique voters supporting this request.
	// +optional
	VoteCount int `json:"voteCount,omitempty"`
	// CommentCount is the number of comments attached to this request.
	// +optional
	CommentCount int `json:"commentCount,omitempty"`
	// ImpactARRCents is the total annual recurring revenue represented by voters (in cents).
	// +optional
	ImpactARRCents int64 `json:"impactARRCents,omitempty"`
	// PriorityScore combines vote count and ARR impact: votes*10 + sqrt(impactARRCents/100000)*5.
	// +optional
	PriorityScore string `json:"priorityScore,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=changelogentries,scope=Cluster
// +kubebuilder:printcolumn:name="Title",type="string",JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="Published",type="string",JSONPath=".spec.publishedAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ChangelogEntry announces a shipped feature, improvement, or bug fix.
type ChangelogEntry struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ChangelogEntrySpec   `json:"spec,omitempty"`
	Status            ChangelogEntryStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ChangelogEntryList is a list of ChangelogEntries.
type ChangelogEntryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ChangelogEntry `json:"items"`
}

// ChangelogEntrySpec defines a changelog announcement.
type ChangelogEntrySpec struct {
	// Title is the release announcement headline.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`
	// Summary explains what shipped and why it matters.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	Summary string `json:"summary,omitempty"`
	// Category classifies the update.
	// +kubebuilder:validation:Enum=feature;improvement;fix
	// +kubebuilder:default=feature
	// +optional
	Category string `json:"category,omitempty"`
	// PublishedAt is the timestamp when this entry was published.
	// +kubebuilder:validation:Format=date-time
	// +optional
	PublishedAt *metav1.Time `json:"publishedAt,omitempty"`
	// LinkedRequests lists FeatureRequest object names shipped in this release.
	// +optional
	LinkedRequests []string `json:"linkedRequests,omitempty"`
}

// ChangelogEntryStatus tracks reconciliation of a ChangelogEntry.
type ChangelogEntryStatus struct {
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
