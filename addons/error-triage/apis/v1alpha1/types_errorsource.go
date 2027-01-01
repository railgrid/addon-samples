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
	// ConditionValidated reports whether an ErrorSource spec passes validation.
	ConditionValidated = "Validated"
	// ConditionReady reports whether an ErrorSource synced cleanly or an ErrorIssue is initialized.
	ConditionReady = "Ready"

	// Source providers.
	ProviderMock    = "mock"
	ProviderSentry  = "sentry"
	ProviderRollbar = "rollbar"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=errorsources,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Provider",type="string",JSONPath=".spec.provider"
// +kubebuilder:printcolumn:name="Open",type="integer",JSONPath=".status.openIssueCount"
// +kubebuilder:printcolumn:name="Last Sync",type="date",JSONPath=".status.lastSyncedAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ErrorSource configures an external or mock error tracking provider whose
// issues are synchronized into ErrorIssue objects in the workspace.
type ErrorSource struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ErrorSourceSpec   `json:"spec,omitempty"`
	Status            ErrorSourceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ErrorSourceList is a list of ErrorSources.
type ErrorSourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ErrorSource `json:"items"`
}

// ErrorSourceSpec describes an error tracking source.
type ErrorSourceSpec struct {
	// DisplayName is the human-readable name shown in the console.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`
	// Provider identifies the backend client: mock, sentry, or rollbar.
	//
	// +kubebuilder:validation:Enum=mock;sentry;rollbar
	// +kubebuilder:default=mock
	// +optional
	Provider string `json:"provider,omitempty"`
	// Organization is the provider organization slug (required for Sentry).
	//
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Organization string `json:"organization,omitempty"`
	// Project is the provider project slug (required for Sentry).
	//
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Project string `json:"project,omitempty"`
	// BaseURL overrides the provider REST API endpoint (for self-hosted instances or testing).
	//
	// +kubebuilder:validation:MaxLength=512
	// +optional
	BaseURL string `json:"baseURL,omitempty"`
	// SecretRef names a Secret in namespace "default" labeled
	// railgrid.ai/owner=error-triage containing the provider API token under key "token".
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SecretRef string `json:"secretRef,omitempty"`
	// PollIntervalMinutes controls how often the reconciler polls the provider.
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=1440
	// +kubebuilder:default=5
	// +optional
	PollIntervalMinutes int32 `json:"pollIntervalMinutes,omitempty"`
}

// ErrorSourceStatus reports synchronization state for an ErrorSource.
type ErrorSourceStatus struct {
	// OpenIssueCount is the number of Unresolved or Triaged ErrorIssues for this source.
	// +optional
	OpenIssueCount int `json:"openIssueCount,omitempty"`
	// LastSyncedAt is when the reconciler last successfully synced from the provider.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`
	// LastError summarizes the most recent validation or sync failure.
	// +optional
	LastError string `json:"lastError,omitempty"`
	// ObservedGeneration is the metadata.generation last processed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions carry Validated and Ready status for the source.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
