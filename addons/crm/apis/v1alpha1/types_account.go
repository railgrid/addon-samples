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

// ConditionReady is True once the add-on has reconciled the object for its
// current spec.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=accounts,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Tier",type="string",JSONPath=".spec.tier"
// +kubebuilder:printcolumn:name="Health",type="integer",JSONPath=".spec.healthScore"
// +kubebuilder:printcolumn:name="Deals",type="integer",JSONPath=".status.dealCount"
// +kubebuilder:printcolumn:name="Open Pipeline",type="integer",JSONPath=".status.openPipelineCents"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Account represents a customer or prospect organization in the CRM.
type Account struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AccountSpec   `json:"spec,omitempty"`
	Status            AccountStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AccountList is a list of Accounts.
type AccountList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Account `json:"items"`
}

// AccountSpec defines the desired attributes of an Account.
type AccountSpec struct {
	// DisplayName is the human-readable company name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	DisplayName string `json:"displayName"`

	// Domain is the company's primary web domain (e.g. acme.com).
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Domain string `json:"domain,omitempty"`

	// Industry describes the company's vertical.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Industry string `json:"industry,omitempty"`

	// Tier classifies the account size segment.
	// +kubebuilder:validation:Enum=enterprise;mid-market;smb
	// +kubebuilder:default=mid-market
	// +optional
	Tier string `json:"tier,omitempty"`

	// ArrCents is the annual recurring revenue in minor currency units (cents).
	// +kubebuilder:validation:Minimum=0
	// +optional
	ArrCents int64 `json:"arrCents,omitempty"`

	// Owner is the account executive or owner name/email.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Owner string `json:"owner,omitempty"`

	// HealthScore measures customer health from 0 (critical) to 100 (thriving).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +kubebuilder:default=80
	// +optional
	HealthScore *int `json:"healthScore,omitempty"`

	// Tags are free-form segmentation labels.
	// +kubebuilder:validation:MaxItems=32
	// +optional
	Tags []string `json:"tags,omitempty"`

	// Notes holds internal account context.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// AccountStatus holds reconciler-computed rollup metrics for an Account.
type AccountStatus struct {
	// DealCount is the total number of Deals linked to this Account.
	// +optional
	DealCount int `json:"dealCount,omitempty"`

	// OpenPipelineCents is the sum of amountCents across open Deals.
	// +optional
	OpenPipelineCents int64 `json:"openPipelineCents,omitempty"`

	// WonRevenueCents is the sum of amountCents across closed-won Deals.
	// +optional
	WonRevenueCents int64 `json:"wonRevenueCents,omitempty"`

	// ContactCount is the total number of Contacts linked to this Account.
	// +optional
	ContactCount int `json:"contactCount,omitempty"`

	// ActivityCount is the total number of activities recorded for this Account and its Deals.
	// +optional
	ActivityCount int `json:"activityCount,omitempty"`

	// LastActivityAt is the timestamp of the most recent recorded activity.
	// +optional
	LastActivityAt *metav1.Time `json:"lastActivityAt,omitempty"`

	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report reconciliation health (Ready).
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
