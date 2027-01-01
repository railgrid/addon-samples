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
	// ConditionReady is True once the resource is healthy and reconciled for
	// its current generation.
	ConditionReady = "Ready"
	// ConditionValidated is True once a TelemetrySource spec passed validation.
	ConditionValidated = "Validated"
)

// Provider kinds supported by TelemetrySource.
const (
	ProviderMock       = "mock"
	ProviderDatadog    = "datadog"
	ProviderPrometheus = "prometheus"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=telemetrysources,scope=Cluster
// +kubebuilder:printcolumn:name="Provider",type="string",JSONPath=".spec.provider"
// +kubebuilder:printcolumn:name="Monitors",type="integer",JSONPath=".status.monitorCount"
// +kubebuilder:printcolumn:name="Firing",type="integer",JSONPath=".status.firingCount"
// +kubebuilder:printcolumn:name="Synced",type="date",JSONPath=".status.lastSyncedAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// TelemetrySource configures a telemetry backend (mock, Prometheus, or Datadog)
// whose monitors are polled into the add-on's Postgres database and queried on
// demand via the query verb and MCP tools.
type TelemetrySource struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              TelemetrySourceSpec   `json:"spec,omitempty"`
	Status            TelemetrySourceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TelemetrySourceList is a list of TelemetrySources.
type TelemetrySourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TelemetrySource `json:"items"`
}

// TelemetrySourceSpec describes how to connect to and poll a telemetry provider.
type TelemetrySourceSpec struct {
	// DisplayName is a human-readable label shown in the console.
	// +optional
	DisplayName string `json:"displayName,omitempty"`
	// Provider selects the backend implementation: mock, datadog, or prometheus.
	// +kubebuilder:validation:Enum=mock;datadog;prometheus
	// +kubebuilder:default=mock
	// +optional
	Provider string `json:"provider,omitempty"`
	// BaseURL is the HTTP(S) base URL for prometheus or datadog providers.
	// +optional
	BaseURL string `json:"baseURL,omitempty"`
	// SecretRef is the name of a Secret in namespace "default" labeled
	// railgrid.ai/owner=observability holding provider credentials.
	// +optional
	SecretRef string `json:"secretRef,omitempty"`
	// PollIntervalMinutes controls how often monitors are polled into Postgres.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=1440
	// +kubebuilder:default=5
	// +optional
	PollIntervalMinutes int32 `json:"pollIntervalMinutes,omitempty"`
}

// TelemetrySourceStatus reports the most recent poll results and conditions.
type TelemetrySourceStatus struct {
	// MonitorCount is the number of monitors synced from this source.
	// +optional
	MonitorCount int32 `json:"monitorCount,omitempty"`
	// FiringCount is the number of monitors currently in Alert/Firing state.
	// +optional
	FiringCount int32 `json:"firingCount,omitempty"`
	// LastSyncedAt is when monitors were last successfully synced to Postgres.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`
	// LastError holds the most recent redacted error message, if any.
	// +optional
	LastError string `json:"lastError,omitempty"`
	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
