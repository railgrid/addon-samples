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
	// ConditionReady is True once the resource is reconciled and operational.
	ConditionReady = "Ready"
	// ConditionValidated is True once the AnalyticsSource configuration and
	// credentials have been verified against its provider.
	ConditionValidated = "Validated"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=analyticssources,scope=Cluster
// +kubebuilder:printcolumn:name="Provider",type="string",JSONPath=".spec.provider"
// +kubebuilder:printcolumn:name="Events",type="integer",JSONPath=".status.trackedEvents"
// +kubebuilder:printcolumn:name="Synced",type="string",JSONPath=".status.lastSyncedAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AnalyticsSource connects a workspace to a product analytics provider
// (mock, PostHog, or Mixpanel) for querying events and computing SavedInsights.
type AnalyticsSource struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AnalyticsSourceSpec   `json:"spec,omitempty"`
	Status            AnalyticsSourceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AnalyticsSourceList is a list of AnalyticsSources.
type AnalyticsSourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AnalyticsSource `json:"items"`
}

// AnalyticsSourceSpec configures an analytics provider connection.
type AnalyticsSourceSpec struct {
	// DisplayName is a human-friendly label for the console.
	// +optional
	DisplayName string `json:"displayName,omitempty"`
	// Provider identifies the backend analytics provider.
	// +kubebuilder:validation:Enum=mock;posthog;mixpanel
	// +kubebuilder:default=mock
	// +optional
	Provider string `json:"provider,omitempty"`
	// ProjectID identifies the project inside the upstream provider.
	// +optional
	ProjectID string `json:"projectId,omitempty"`
	// BaseURL overrides the provider REST API endpoint (for self-hosted PostHog or tests).
	// +optional
	BaseURL string `json:"baseUrl,omitempty"`
	// SecretRef names a Secret in the default namespace (labeled
	// railgrid.ai/owner=analytics) holding the provider API token.
	// +optional
	SecretRef string `json:"secretRef,omitempty"`
	// PollIntervalMinutes controls how often the reconciler refreshes status
	// and linked insights. Minimum 5 minutes, default 30 minutes.
	// +kubebuilder:validation:Minimum=5
	// +kubebuilder:default=30
	// +optional
	PollIntervalMinutes int32 `json:"pollIntervalMinutes,omitempty"`
}

// AnalyticsSourceStatus reports the latest validation and sync state.
type AnalyticsSourceStatus struct {
	// TrackedEvents is the number of distinct event definitions reported by the provider.
	// +optional
	TrackedEvents int `json:"trackedEvents,omitempty"`
	// LastSyncedAt is when the provider was last synced successfully.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`
	// LastError records the most recent sync or validation error, without secrets.
	// +optional
	LastError string `json:"lastError,omitempty"`
	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions holds Validated and Ready status conditions.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
