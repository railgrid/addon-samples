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

// Phases of an AccessGrant.
const (
	GrantPhasePending = "Pending"
	GrantPhaseActive  = "Active"
	GrantPhaseExpired = "Expired"
	GrantPhaseDenied  = "Denied"
	GrantPhaseRevoked = "Revoked"
)

// Labels and finalizers managed by the k8s-access add-on.
const (
	GrantUIDLabel          = "access.samples.railgrid.ai/grant-uid"
	ManagedByLabel         = "app.kubernetes.io/managed-by"
	ManagedByValue         = "addon-k8s-access"
	GrantPolicyAnnotation  = "access.samples.railgrid.ai/policy"
	GrantNameAnnotation    = "access.samples.railgrid.ai/grant"
	GrantExpiresAnnotation = "access.samples.railgrid.ai/expires-at"
	GrantFinalizer         = "access.samples.railgrid.ai/binding-cleanup"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=accessgrants,scope=Cluster
// +kubebuilder:printcolumn:name="Policy",type="string",JSONPath=".spec.policyRef"
// +kubebuilder:printcolumn:name="Subject",type="string",JSONPath=".spec.subject"
// +kubebuilder:printcolumn:name="Duration",type="integer",JSONPath=".spec.durationMinutes"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Expires",type="date",JSONPath=".status.expiresAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AccessGrant represents a single time-bounded request for Kubernetes RBAC
// access governed by an AccessPolicy.
type AccessGrant struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AccessGrantSpec   `json:"spec,omitempty"`
	Status            AccessGrantStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AccessGrantList is a list of AccessGrant objects.
type AccessGrantList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AccessGrant `json:"items"`
}

// AccessGrantSpec defines the requested access grant parameters.
type AccessGrantSpec struct {
	// PolicyRef is the name of the AccessPolicy governing this grant.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	PolicyRef string `json:"policyRef"`

	// Subject is the RBAC User subject (username or email) to bind on the edge cluster.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Subject string `json:"subject"`

	// DurationMinutes is the requested access duration in minutes.
	// Must be positive and not exceed the referenced policy's maxDurationMinutes.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10080
	DurationMinutes int `json:"durationMinutes"`

	// Justification explains why access is needed.
	// +optional
	// +kubebuilder:validation:MaxLength=1024
	Justification string `json:"justification,omitempty"`
}

// AccessGrantStatus records the approval lifecycle, active binding, and errors.
type AccessGrantStatus struct {
	// Phase is the current lifecycle phase of the grant.
	// +optional
	// +kubebuilder:validation:Enum=Pending;Active;Expired;Denied;Revoked
	Phase string `json:"phase,omitempty"`

	// BindingName is the name of the RoleBinding or ClusterRoleBinding created on the edge cluster.
	// +optional
	BindingName string `json:"bindingName,omitempty"`

	// ApprovedBy is the identity that approved the grant.
	// +optional
	ApprovedBy string `json:"approvedBy,omitempty"`

	// ApprovedAt records when the grant was approved.
	// +optional
	ApprovedAt *metav1.Time `json:"approvedAt,omitempty"`

	// ExpiresAt records when an Active grant expires.
	// +optional
	ExpiresAt *metav1.Time `json:"expiresAt,omitempty"`

	// RevokedBy is the identity that denied or revoked the grant.
	// +optional
	RevokedBy string `json:"revokedBy,omitempty"`

	// RevokedAt records when the grant was denied or revoked.
	// +optional
	RevokedAt *metav1.Time `json:"revokedAt,omitempty"`

	// DecisionNote captures the approver/reviewer note for approve, deny, or revoke.
	// +optional
	DecisionNote string `json:"decisionNote,omitempty"`

	// LastError records the most recent validation or edge RBAC reconciliation error.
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
