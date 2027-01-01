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

// ConditionReady is True once the add-on has reconciled the resource's current
// spec against the database and workspace state.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=linkcollections,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Links",type="integer",JSONPath=".status.linkCount"
// +kubebuilder:printcolumn:name="Active",type="integer",JSONPath=".status.activeCount"
// +kubebuilder:printcolumn:name="Clicks",type="integer",JSONPath=".status.totalClicks"
// +kubebuilder:printcolumn:name="Owner",type="string",JSONPath=".spec.owner"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// LinkCollection groups related ShortLinks within a workspace.
type LinkCollection struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              LinkCollectionSpec   `json:"spec,omitempty"`
	Status            LinkCollectionStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LinkCollectionList is a list of LinkCollections.
type LinkCollectionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LinkCollection `json:"items"`
}

// LinkCollectionSpec describes a link collection.
type LinkCollectionSpec struct {
	// DisplayName is the human-friendly name shown in the console.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`
	// Description summarizes what belongs in this collection.
	//
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`
	// Owner is the person or team responsible for this collection.
	//
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Owner string `json:"owner,omitempty"`
	// Icon is an optional icon key or short glyph for the collection.
	//
	// +kubebuilder:validation:MaxLength=32
	// +optional
	Icon string `json:"icon,omitempty"`
	// Tags categorize the collection.
	//
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// LinkCollectionStatus reports aggregated metrics for a collection.
type LinkCollectionStatus struct {
	// LinkCount is the total number of ShortLinks referencing this collection.
	// +optional
	LinkCount int32 `json:"linkCount,omitempty"`
	// ActiveCount is the number of non-archived, non-expired ShortLinks in this collection.
	// +optional
	ActiveCount int32 `json:"activeCount,omitempty"`
	// TotalClicks is the sum of click counts across ShortLinks in this collection.
	// +optional
	TotalClicks int64 `json:"totalClicks,omitempty"`
	// ObservedGeneration is the last metadata generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report reconciliation state.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=shortlinks,scope=Cluster
// +kubebuilder:printcolumn:name="Slug",type="string",JSONPath=".spec.slug"
// +kubebuilder:printcolumn:name="Target",type="string",JSONPath=".spec.targetURL"
// +kubebuilder:printcolumn:name="Collection",type="string",JSONPath=".spec.collectionRef"
// +kubebuilder:printcolumn:name="Clicks",type="integer",JSONPath=".status.clickCount"
// +kubebuilder:printcolumn:name="Archived",type="boolean",JSONPath=".spec.archived"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ShortLink maps a memorable go/<slug> token to a validated HTTP(S) target URL.
type ShortLink struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ShortLinkSpec   `json:"spec,omitempty"`
	Status            ShortLinkStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ShortLinkList is a list of ShortLinks.
type ShortLinkList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ShortLink `json:"items"`
}

// ShortLinkSpec describes a short go-link.
type ShortLinkSpec struct {
	// Slug is the normalized lowercase token resolved under go/<slug>.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9-]*$`
	Slug string `json:"slug"`
	// TargetURL is the destination URL (http:// or https:// only).
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https?://.+`
	TargetURL string `json:"targetURL"`
	// Title is a short human-readable title for the destination.
	//
	// +kubebuilder:validation:MaxLength=160
	// +optional
	Title string `json:"title,omitempty"`
	// Description explains when to use this link.
	//
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`
	// CollectionRef optionally names a LinkCollection in this workspace.
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	CollectionRef string `json:"collectionRef,omitempty"`
	// Owner is the person or team responsible for maintaining this link.
	//
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Owner string `json:"owner,omitempty"`
	// Tags categorize this link for search and filtering.
	//
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
	// Archived disables resolution and new click recording without deleting history.
	// +optional
	Archived bool `json:"archived,omitempty"`
	// ExpiresAt is an optional RFC 3339 timestamp after which the link stops resolving.
	//
	// +kubebuilder:validation:MaxLength=64
	// +optional
	ExpiresAt string `json:"expiresAt,omitempty"`
	// Pinned highlights this link in the workspace shortcuts strip.
	// +optional
	Pinned bool `json:"pinned,omitempty"`
}

// ShortLinkStatus reports click analytics and health for a short link.
type ShortLinkStatus struct {
	// ClickCount is the total number of recorded clicks for this link.
	// +optional
	ClickCount int64 `json:"clickCount,omitempty"`
	// UniqueActors is the distinct number of actors who clicked this link.
	// +optional
	UniqueActors int64 `json:"uniqueActors,omitempty"`
	// LastClickedAt is the timestamp of the most recent recorded click.
	// +optional
	LastClickedAt *metav1.Time `json:"lastClickedAt,omitempty"`
	// Expired is True when spec.expiresAt is in the past.
	// +optional
	Expired bool `json:"expired,omitempty"`
	// ObservedGeneration is the last metadata generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report reconciliation state.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
