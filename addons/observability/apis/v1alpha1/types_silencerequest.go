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

// SilenceRequest lifecycle phases.
const (
	SilencePhasePendingApproval = "PendingApproval"
	SilencePhaseActive          = "Active"
	SilencePhaseExpired         = "Expired"
	SilencePhaseRejected        = "Rejected"
	SilencePhaseRevoked         = "Revoked"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=silencerequests,scope=Cluster
// +kubebuilder:printcolumn:name="Source",type="string",JSONPath=".spec.sourceRef"
// +kubebuilder:printcolumn:name="Monitor",type="string",JSONPath=".spec.monitorID"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Expires",type="date",JSONPath=".status.expiresAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// SilenceRequest represents an approval-gated request to silence a monitor on a
// TelemetrySource for a bounded duration. Agents may draft PendingApproval
// requests; human operators approve, reject, or revoke them via verbs.
type SilenceRequest struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              SilenceRequestSpec   `json:"spec,omitempty"`
	Status            SilenceRequestStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SilenceRequestList is a list of SilenceRequests.
type SilenceRequestList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SilenceRequest `json:"items"`
}

// SilenceRequestSpec describes the monitor silence being requested.
type SilenceRequestSpec struct {
	// SourceRef names the TelemetrySource owning the monitor.
	// +kubebuilder:validation:MinLength=1
	SourceRef string `json:"sourceRef"`
	// MonitorID identifies the monitor within the source.
	// +kubebuilder:validation:MinLength=1
	MonitorID string `json:"monitorID"`
	// MonitorName is an optional display name for the monitor.
	// +optional
	MonitorName string `json:"monitorName,omitempty"`
	// DurationMinutes is how long the silence remains Active after approval.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=480
	// +kubebuilder:default=30
	// +optional
	DurationMinutes int32 `json:"durationMinutes,omitempty"`
	// Reason explains why the monitor should be silenced.
	// +kubebuilder:validation:MinLength=1
	Reason string `json:"reason"`
	// Requester records who initiated the silence request.
	// +optional
	Requester string `json:"requester,omitempty"`
}

// SilenceRequestStatus tracks the approval workflow and TTL expiry.
type SilenceRequestStatus struct {
	// Phase is PendingApproval, Active, Expired, Rejected, or Revoked.
	// +optional
	Phase string `json:"phase,omitempty"`
	// ExternalSilenceID stores the upstream silence identifier, if any.
	// +optional
	ExternalSilenceID string `json:"externalSilenceID,omitempty"`
	// ApprovedBy records the identity that approved the request.
	// +optional
	ApprovedBy string `json:"approvedBy,omitempty"`
	// ApprovedAt records when the request was approved.
	// +optional
	ApprovedAt *metav1.Time `json:"approvedAt,omitempty"`
	// ExpiresAt records when an Active silence automatically expires.
	// +optional
	ExpiresAt *metav1.Time `json:"expiresAt,omitempty"`
	// DecisionNote stores the operator's approve, reject, or revoke note.
	// +optional
	DecisionNote string `json:"decisionNote,omitempty"`
	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
