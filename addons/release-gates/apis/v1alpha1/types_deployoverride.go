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

// DeployOverride lifecycle phases.
const (
	OverridePhasePending  = "Pending"
	OverridePhaseApproved = "Approved"
	OverridePhaseExpired  = "Expired"
	OverridePhaseDenied   = "Denied"
	OverridePhaseRevoked  = "Revoked"
)

// DeployOverride duration bounds.
const (
	DefaultOverrideDurationMinutes = 60
	MaxOverrideDurationMinutes     = 240
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=deployoverrides,scope=Cluster
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Freeze",type="string",JSONPath=".spec.freezeRef"
// +kubebuilder:printcolumn:name="Environment",type="string",JSONPath=".spec.environment"
// +kubebuilder:printcolumn:name="Service",type="string",JSONPath=".spec.service"
// +kubebuilder:printcolumn:name="Expires",type="string",JSONPath=".status.expiresAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// DeployOverride requests a time-limited exception to a FreezeWindow for an
// environment and optionally a specific service.
type DeployOverride struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              DeployOverrideSpec   `json:"spec,omitempty"`
	Status            DeployOverrideStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// DeployOverrideList is a list of DeployOverrides.
type DeployOverrideList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DeployOverride `json:"items"`
}

// DeployOverrideSpec describes a requested temporary override.
type DeployOverrideSpec struct {
	// FreezeRef is the name of the FreezeWindow this override applies to.
	// +kubebuilder:validation:MinLength=1
	FreezeRef string `json:"freezeRef"`

	// Environment is the environment where the override allows deploys.
	// +kubebuilder:validation:MinLength=1
	Environment string `json:"environment"`

	// Service restricts the override to one service. When empty, the override
	// applies to all services covered by the freeze in Environment.
	// +optional
	Service string `json:"service,omitempty"`

	// Requester identifies who requested the override.
	// +optional
	// +kubebuilder:validation:MaxLength=128
	Requester string `json:"requester,omitempty"`

	// Justification explains why the deploy cannot wait until the freeze ends.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1024
	Justification string `json:"justification"`

	// DurationMinutes is how long an approved override remains valid.
	// Defaults to 60 minutes; maximum is 240 minutes.
	// +optional
	// +kubebuilder:default=60
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=240
	DurationMinutes int `json:"durationMinutes,omitempty"`
}

// DeployOverrideStatus reports the approval and expiration state.
type DeployOverrideStatus struct {
	// Phase is Pending, Approved, Expired, Denied, or Revoked.
	// +optional
	// +kubebuilder:validation:Enum=Pending;Approved;Expired;Denied;Revoked
	Phase string `json:"phase,omitempty"`

	// ApprovedBy records the identity that approved or denied the override.
	// +optional
	ApprovedBy string `json:"approvedBy,omitempty"`

	// ApprovedAt records when the override was approved.
	// +optional
	ApprovedAt *metav1.Time `json:"approvedAt,omitempty"`

	// ExpiresAt records when an approved override expires.
	// +optional
	ExpiresAt *metav1.Time `json:"expiresAt,omitempty"`

	// DecisionNote stores the reviewer's note on approve, deny, or revoke.
	// +optional
	DecisionNote string `json:"decisionNote,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions captures the reconciliation status of the DeployOverride.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
