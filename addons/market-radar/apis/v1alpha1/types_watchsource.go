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

// ConditionReady is True once the add-on has successfully polled the
// WatchSource for its current spec.
const ConditionReady = "Ready"

// WatchSource categories.
const (
	CategoryCompetitor = "competitor"
	CategoryEcosystem  = "ecosystem"
	CategoryRelease    = "release"
	CategoryIndustry   = "industry"
)

// WatchSource types.
const (
	SourceTypeRSS     = "rss"
	SourceTypeWebpage = "webpage"
	SourceTypeMock    = "mock"
)

// DefaultPollIntervalMinutes is used when spec.pollIntervalMinutes is unset.
const DefaultPollIntervalMinutes int32 = 60

// MinPollIntervalMinutes is the shortest allowed polling interval.
const MinPollIntervalMinutes int32 = 15

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=watchsources,scope=Cluster
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="Type",type="string",JSONPath=".spec.sourceType"
// +kubebuilder:printcolumn:name="Items",type="integer",JSONPath=".status.lastItemCount"
// +kubebuilder:printcolumn:name="Last Polled",type="date",JSONPath=".status.lastPolledAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// WatchSource defines an external or mock market intelligence feed monitored
// by the market-radar add-on. Discovered items are stored in the add-on's
// workspace-scoped Postgres database and queried via the items and digest
// endpoints and MCP tools.
type WatchSource struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              WatchSourceSpec   `json:"spec,omitempty"`
	Status            WatchSourceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// WatchSourceList is a list of WatchSources.
type WatchSourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []WatchSource `json:"items"`
}

// WatchSourceSpec configures what to poll and how often.
type WatchSourceSpec struct {
	// DisplayName is a human-readable label for the source.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`

	// Category groups discovered items in digests and filters.
	//
	// +kubebuilder:validation:Enum=competitor;ecosystem;release;industry
	Category string `json:"category"`

	// SourceType selects how updates are fetched: rss (RSS 2.0 or Atom),
	// webpage (title/description/text diff via SHA-256 hash), or mock
	// (deterministic demo updates with no external network requests).
	//
	// +kubebuilder:validation:Enum=rss;webpage;mock
	SourceType string `json:"sourceType"`

	// URL is the HTTP(S) feed or page URL to poll. Optional for mock sources.
	//
	// +kubebuilder:validation:MaxLength=2048
	// +optional
	URL string `json:"url,omitempty"`

	// PollIntervalMinutes is how often the reconciler polls this source.
	//
	// +kubebuilder:validation:Minimum=15
	// +kubebuilder:validation:Maximum=10080
	// +kubebuilder:default=60
	// +optional
	PollIntervalMinutes int32 `json:"pollIntervalMinutes,omitempty"`

	// Tags annotate this source for organization and context.
	//
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// WatchSourceStatus reports the outcome of the most recent poll.
type WatchSourceStatus struct {
	// LastPolledAt is when the source was last polled.
	// +optional
	LastPolledAt *metav1.Time `json:"lastPolledAt,omitempty"`

	// LastItemCount is the total number of stored radar items for this source.
	// +optional
	LastItemCount int `json:"lastItemCount,omitempty"`

	// ContentHash is the SHA-256 hex digest of the most recently fetched content.
	// +optional
	ContentHash string `json:"contentHash,omitempty"`

	// LastError records the most recent poll failure message, if any.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// ObservedGeneration is the metadata.generation most recently reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness and poll health.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
