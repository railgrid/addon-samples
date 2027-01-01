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
// current spec.
const ConditionReady = "Ready"

// ProductAreaColorToken selects a semantic Violet Circuit color for a product area.
// +kubebuilder:validation:Enum=accent;success;warning;danger;info
type ProductAreaColorToken string

const (
	ColorAccent  ProductAreaColorToken = "accent"
	ColorSuccess ProductAreaColorToken = "success"
	ColorWarning ProductAreaColorToken = "warning"
	ColorDanger  ProductAreaColorToken = "danger"
	ColorInfo    ProductAreaColorToken = "info"
)

// ReleaseCategory classifies a release note.
// +kubebuilder:validation:Enum=new;improvement;fix;security;breaking
type ReleaseCategory string

const (
	CategoryNew         ReleaseCategory = "new"
	CategoryImprovement ReleaseCategory = "improvement"
	CategoryFix         ReleaseCategory = "fix"
	CategorySecurity    ReleaseCategory = "security"
	CategoryBreaking    ReleaseCategory = "breaking"
)

// ReleaseState tracks the publication lifecycle of a release note.
// +kubebuilder:validation:Enum=draft;published;archived
type ReleaseState string

const (
	StateDraft     ReleaseState = "draft"
	StatePublished ReleaseState = "published"
	StateArchived  ReleaseState = "archived"
)

// ReleaseAudience defines who a release note is aimed at.
// +kubebuilder:validation:Enum=public;internal;beta
type ReleaseAudience string

const (
	AudiencePublic   ReleaseAudience = "public"
	AudienceInternal ReleaseAudience = "internal"
	AudienceBeta     ReleaseAudience = "beta"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=productareas,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Owner",type="string",JSONPath=".spec.owner"
// +kubebuilder:printcolumn:name="Releases",type="integer",JSONPath=".status.releaseCount"
// +kubebuilder:printcolumn:name="Published",type="integer",JSONPath=".status.publishedCount"
// +kubebuilder:printcolumn:name="Subscribers",type="integer",JSONPath=".status.subscriberCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ProductArea groups release notes and subscribers by product domain.
type ProductArea struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ProductAreaSpec   `json:"spec,omitempty"`
	Status            ProductAreaStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ProductAreaList is a list of ProductAreas.
type ProductAreaList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ProductArea `json:"items"`
}

// ProductAreaSpec describes a product area.
type ProductAreaSpec struct {
	// DisplayName is the human-readable name shown in the changelog UI.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`

	// Description explains what ships under this product area.
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	Description string `json:"description,omitempty"`

	// Owner is the team or person responsible for this area.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Owner string `json:"owner,omitempty"`

	// ColorToken is the semantic badge color token for this product area.
	// +kubebuilder:default=accent
	// +optional
	ColorToken ProductAreaColorToken `json:"colorToken,omitempty"`

	// Tags are optional labels for filtering and organization.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// ProductAreaStatus reports aggregated counts for the product area.
type ProductAreaStatus struct {
	// ReleaseCount is the total number of ReleaseNotes referencing this area.
	// +optional
	ReleaseCount int64 `json:"releaseCount,omitempty"`

	// PublishedCount is the number of published ReleaseNotes referencing this area.
	// +optional
	PublishedCount int64 `json:"publishedCount,omitempty"`

	// SubscriberCount is the number of active subscribers following this area
	// (including workspace-wide wildcard "*" subscribers).
	// +optional
	SubscriberCount int64 `json:"subscriberCount,omitempty"`

	// ObservedGeneration is the metadata generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness of this product area.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=releasenotes,scope=Cluster
// +kubebuilder:printcolumn:name="Version",type="string",JSONPath=".spec.version"
// +kubebuilder:printcolumn:name="Title",type="string",JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Area",type="string",JSONPath=".spec.productAreaRef"
// +kubebuilder:printcolumn:name="Views",type="integer",JSONPath=".status.viewCount"
// +kubebuilder:printcolumn:name="Reactions",type="integer",JSONPath=".status.reactionCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ReleaseNote is a single product changelog announcement. Engagement metrics
// (views, reactions) live in the add-on's Postgres database and are summarized
// into status by the reconciler.
type ReleaseNote struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ReleaseNoteSpec   `json:"spec,omitempty"`
	Status            ReleaseNoteStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ReleaseNoteList is a list of ReleaseNotes.
type ReleaseNoteList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ReleaseNote `json:"items"`
}

// ReleaseNoteSpec defines the content and metadata of a release note.
type ReleaseNoteSpec struct {
	// Title is the headline of the release note.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`

	// Summary is a concise one-line overview shown in feeds and digests.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	Summary string `json:"summary,omitempty"`

	// BodyMarkdown is the full announcement copy written in Markdown.
	// +kubebuilder:validation:MaxLength=65536
	// +optional
	BodyMarkdown string `json:"bodyMarkdown,omitempty"`

	// Category classifies the nature of the change.
	// +kubebuilder:default=new
	// +optional
	Category ReleaseCategory `json:"category,omitempty"`

	// Version is the semantic or calendar version string (e.g. v2.4.0).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Version string `json:"version,omitempty"`

	// ProductAreaRef is the name of the ProductArea this release belongs to.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	ProductAreaRef string `json:"productAreaRef,omitempty"`

	// Author identifies who wrote or shipped this release note.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Author string `json:"author,omitempty"`

	// State tracks whether the release note is a draft, published, or archived.
	// +kubebuilder:default=draft
	// +optional
	State ReleaseState `json:"state,omitempty"`

	// PublishedAt is the RFC 3339 timestamp when the release note was published.
	// +kubebuilder:validation:Format=date-time
	// +optional
	PublishedAt *metav1.Time `json:"publishedAt,omitempty"`

	// Pinned keeps the release note highlighted at the top of the feed.
	// +optional
	Pinned bool `json:"pinned,omitempty"`

	// Audience specifies who this announcement targets.
	// +kubebuilder:default=public
	// +optional
	Audience ReleaseAudience `json:"audience,omitempty"`

	// Tags are optional keywords for searching and filtering.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// ReleaseNoteStatus summarizes engagement recorded in Postgres.
type ReleaseNoteStatus struct {
	// ViewCount is the total number of recorded views for this release note.
	// +optional
	ViewCount int64 `json:"viewCount,omitempty"`

	// ReactionCount is the total number of emoji reactions on this release note.
	// +optional
	ReactionCount int64 `json:"reactionCount,omitempty"`

	// ObservedGeneration is the metadata generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness of this release note.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
