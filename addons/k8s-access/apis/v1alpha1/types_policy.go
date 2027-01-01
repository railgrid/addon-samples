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

// ConditionReady reports whether an AccessPolicy or AccessGrant has reconciled.
const ConditionReady = "Ready"

// Risk levels for AccessPolicy.
const (
	RiskLevelLow    = "low"
	RiskLevelMedium = "medium"
	RiskLevelHigh   = "high"
)

// DefaultMaxDurationMinutes is used when AccessPolicy.Spec.MaxDurationMinutes is unset.
const DefaultMaxDurationMinutes = 60

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=accesspolicies,scope=Cluster
// +kubebuilder:printcolumn:name="Cluster",type="string",JSONPath=".spec.clusterRef"
// +kubebuilder:printcolumn:name="Namespace",type="string",JSONPath=".spec.namespace"
// +kubebuilder:printcolumn:name="Role",type="string",JSONPath=".spec.roleName"
// +kubebuilder:printcolumn:name="Risk",type="string",JSONPath=".spec.riskLevel"
// +kubebuilder:printcolumn:name="Active",type="integer",JSONPath=".status.activeGrants"
// +kubebuilder:printcolumn:name="Reachable",type="boolean",JSONPath=".status.clusterReachable"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AccessPolicy defines a reusable, time-bounded Kubernetes RBAC access policy
// targeting a workspace KubernetesCluster edge.
type AccessPolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AccessPolicySpec   `json:"spec,omitempty"`
	Status            AccessPolicyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AccessPolicyList is a list of AccessPolicy objects.
type AccessPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AccessPolicy `json:"items"`
}

// AccessPolicySpec describes the target edge cluster, RBAC scope, role,
// maximum grant duration, and risk level.
type AccessPolicySpec struct {
	// DisplayName is a human-friendly label for the policy.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// ClusterRef is the name of the workspace KubernetesCluster edge object.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ClusterRef string `json:"clusterRef"`

	// Namespace scopes grants to a namespaced RoleBinding when non-empty.
	// Leave empty to issue a cluster-wide ClusterRoleBinding.
	// +optional
	// +kubebuilder:validation:MaxLength=63
	Namespace string `json:"namespace,omitempty"`

	// RoleName is the ClusterRole name bound by this policy (for example view, edit, admin).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	RoleName string `json:"roleName"`

	// MaxDurationMinutes is the maximum allowed duration in minutes for any grant using this policy.
	// +optional
	// +kubebuilder:default=60
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10080
	MaxDurationMinutes int `json:"maxDurationMinutes,omitempty"`

	// RiskLevel classifies the sensitivity of the access granted by this policy.
	// +optional
	// +kubebuilder:default=low
	// +kubebuilder:validation:Enum=low;medium;high
	RiskLevel string `json:"riskLevel,omitempty"`
}

// EffectiveMaxDurationMinutes returns MaxDurationMinutes or DefaultMaxDurationMinutes when unset.
func (p *AccessPolicy) EffectiveMaxDurationMinutes() int {
	if p != nil && p.Spec.MaxDurationMinutes > 0 {
		return p.Spec.MaxDurationMinutes
	}
	return DefaultMaxDurationMinutes
}

// AccessPolicyStatus reports active grant counts and edge cluster reachability.
type AccessPolicyStatus struct {
	// ActiveGrants is the number of AccessGrant objects currently in Active phase for this policy.
	// +optional
	ActiveGrants int `json:"activeGrants,omitempty"`

	// ClusterReachable reports whether the referenced KubernetesCluster edge is connected and reachable.
	// +optional
	ClusterReachable bool `json:"clusterReachable"`

	// LastError records the most recent edge reachability or reconciliation error.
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
