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
	// ConditionReady is True once the resource has been reconciled for its current generation.
	ConditionReady = "Ready"
	// ConditionValidated is True once the connection configuration and credentials validate.
	ConditionValidated = "Validated"

	// Provider identifiers.
	ProviderMock          = "mock"
	ProviderPagerDuty     = "pagerduty"
	ProviderGrafanaOnCall = "grafana-oncall"

	// SecretOwnerLabel scopes the core secrets permission claim to this add-on.
	SecretOwnerLabel = "railgrid.ai/owner"
	SecretOwnerValue = "oncall"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=oncallconnections,scope=Cluster
// +kubebuilder:printcolumn:name="Provider",type="string",JSONPath=".spec.provider"
// +kubebuilder:printcolumn:name="Incidents",type="integer",JSONPath=".status.incidentCount"
// +kubebuilder:printcolumn:name="LastSynced",type="string",JSONPath=".status.lastSyncedAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// OnCallConnection configures an on-call provider (mock, PagerDuty, or Grafana OnCall)
// for a workspace. Credentials live in a labeled Kubernetes Secret in the workspace's
// default namespace carrying railgrid.ai/owner=oncall.
type OnCallConnection struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              OnCallConnectionSpec   `json:"spec,omitempty"`
	Status            OnCallConnectionStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// OnCallConnectionList is a list of OnCallConnections.
type OnCallConnectionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []OnCallConnection `json:"items"`
}

// OnCallConnectionSpec configures a provider connection.
type OnCallConnectionSpec struct {
	// DisplayName is a friendly label shown in the console.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	DisplayName string `json:"displayName,omitempty"`

	// Provider selects the upstream on-call system.
	// +kubebuilder:validation:Enum=mock;pagerduty;grafana-oncall
	// +kubebuilder:default=mock
	// +optional
	Provider string `json:"provider,omitempty"`

	// SecretRef names a Secret in the default namespace (labeled railgrid.ai/owner=oncall)
	// holding the provider API token under key "token" or "apiKey". Optional when provider is mock.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SecretRef string `json:"secretRef,omitempty"`

	// ServiceIDs optionally restricts syncing to the listed upstream service IDs.
	// +optional
	ServiceIDs []string `json:"serviceIDs,omitempty"`

	// PollIntervalMinutes paces periodic validation and sync via RequeueAfter.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=1440
	// +kubebuilder:default=5
	// +optional
	PollIntervalMinutes int32 `json:"pollIntervalMinutes,omitempty"`
}

// OnCallConnectionStatus reports the connection's validation and sync state.
type OnCallConnectionStatus struct {
	// IncidentCount is the number of incidents reported by the provider at last sync.
	// +optional
	IncidentCount int32 `json:"incidentCount,omitempty"`

	// LastSyncedAt is when the provider was last synced successfully.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// LastError records the most recent validation or sync failure (never containing secrets).
	// +optional
	LastError string `json:"lastError,omitempty"`

	// ObservedGeneration is the metadata generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report Validated and Ready states.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
