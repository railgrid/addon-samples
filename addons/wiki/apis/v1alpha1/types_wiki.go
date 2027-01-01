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

// ConditionReady is True once the add-on has reconciled the resource's database
// state and aggregated counters for its current generation.
const ConditionReady = "Ready"

// Space visibility modes.
const (
	VisibilityWorkspace  = "workspace"
	VisibilityPublic     = "public"
	VisibilityRestricted = "restricted"
)

// DocPage lifecycle states.
const (
	PageStateDraft     = "draft"
	PageStatePublished = "published"
	PageStateArchived  = "archived"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=spaces,scope=Cluster
// +kubebuilder:printcolumn:name="Display",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Visibility",type="string",JSONPath=".spec.visibility"
// +kubebuilder:printcolumn:name="Pages",type="integer",JSONPath=".status.pageCount"
// +kubebuilder:printcolumn:name="Published",type="integer",JSONPath=".status.publishedCount"
// +kubebuilder:printcolumn:name="Views",type="integer",JSONPath=".status.totalViews"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Space groups related documentation pages into a knowledge base section.
type Space struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              SpaceSpec   `json:"spec,omitempty"`
	Status            SpaceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SpaceList is a list of Spaces.
type SpaceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Space `json:"items"`
}

// SpaceSpec defines the configuration of a documentation space.
type SpaceSpec struct {
	// DisplayName is the human-readable title of the space.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`

	// Description summarizes the purpose and scope of the space.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	Description string `json:"description,omitempty"`

	// Owner is the team or person responsible for the space.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Owner string `json:"owner,omitempty"`

	// Visibility controls who in the workspace can view the space.
	// +kubebuilder:validation:Enum=workspace;public;restricted
	// +kubebuilder:default=workspace
	// +optional
	Visibility string `json:"visibility,omitempty"`

	// Tags categorize the space for filtering and discovery.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// SpaceStatus reports aggregated metrics for a documentation space.
type SpaceStatus struct {
	// PageCount is the total number of DocPages belonging to this space.
	// +optional
	PageCount int32 `json:"pageCount,omitempty"`

	// PublishedCount is the number of published DocPages in this space.
	// +optional
	PublishedCount int32 `json:"publishedCount,omitempty"`

	// TotalViews is the cumulative view count across all pages in this space.
	// +optional
	TotalViews int64 `json:"totalViews,omitempty"`

	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describe the current readiness state of the space.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=docpages,scope=Cluster
// +kubebuilder:printcolumn:name="Title",type="string",JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Space",type="string",JSONPath=".spec.spaceRef"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Ver",type="integer",JSONPath=".status.currentVersion"
// +kubebuilder:printcolumn:name="Views",type="integer",JSONPath=".status.viewCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// DocPage represents a single Markdown documentation page backed by immutable
// PostgreSQL revision history and full-text search.
type DocPage struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              DocPageSpec   `json:"spec,omitempty"`
	Status            DocPageStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// DocPageList is a list of DocPages.
type DocPageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DocPage `json:"items"`
}

// DocPageSpec defines the content and metadata of a documentation page.
type DocPageSpec struct {
	// Title is the page headline.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`

	// SpaceRef is the metadata.name of the Space containing this page.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	SpaceRef string `json:"spaceRef"`

	// ParentPageRef optionally names a parent DocPage in the same space.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	ParentPageRef string `json:"parentPageRef,omitempty"`

	// Summary is a concise description shown in search results and previews.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	Summary string `json:"summary,omitempty"`

	// BodyMarkdown is the latest Markdown content of the page.
	// +optional
	BodyMarkdown string `json:"bodyMarkdown,omitempty"`

	// Author is the original author of the page.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Author string `json:"author,omitempty"`

	// State is the publication lifecycle state of the page.
	// +kubebuilder:validation:Enum=draft;published;archived
	// +kubebuilder:default=draft
	// +optional
	State string `json:"state,omitempty"`

	// Tags categorize the page for discovery and filtering.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`

	// Pinned highlights the page at the top of the workspace overview.
	// +optional
	Pinned bool `json:"pinned,omitempty"`

	// LastPublishedAt records when the page was most recently published.
	// +optional
	LastPublishedAt *metav1.Time `json:"lastPublishedAt,omitempty"`
}

// DocPageStatus reports revision and engagement metrics from PostgreSQL.
type DocPageStatus struct {
	// RevisionCount is the total number of immutable revisions recorded.
	// +optional
	RevisionCount int32 `json:"revisionCount,omitempty"`

	// CurrentVersion is the latest revision version number.
	// +optional
	CurrentVersion int32 `json:"currentVersion,omitempty"`

	// ViewCount is the total number of views recorded for this page.
	// +optional
	ViewCount int64 `json:"viewCount,omitempty"`

	// LastEditedBy is the editor of the latest revision.
	// +optional
	LastEditedBy string `json:"lastEditedBy,omitempty"`

	// LastEditedAt is when the latest revision was created.
	// +optional
	LastEditedAt *metav1.Time `json:"lastEditedAt,omitempty"`

	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describe the current readiness state of the page.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
