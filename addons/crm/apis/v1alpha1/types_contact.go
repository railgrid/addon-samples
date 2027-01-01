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

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=contacts,scope=Cluster
// +kubebuilder:printcolumn:name="Full Name",type="string",JSONPath=".spec.fullName"
// +kubebuilder:printcolumn:name="Account",type="string",JSONPath=".spec.accountRef"
// +kubebuilder:printcolumn:name="Role",type="string",JSONPath=".spec.role"
// +kubebuilder:printcolumn:name="Email",type="string",JSONPath=".spec.email"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Contact represents a person associated with an Account.
type Contact struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ContactSpec   `json:"spec,omitempty"`
	Status            ContactStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ContactList is a list of Contacts.
type ContactList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Contact `json:"items"`
}

// ContactSpec defines a person's profile and buying role.
type ContactSpec struct {
	// AccountRef is the metadata.name of the parent Account object.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	AccountRef string `json:"accountRef"`

	// FullName is the contact's full name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	FullName string `json:"fullName"`

	// Email is the contact's email address.
	// +kubebuilder:validation:MaxLength=254
	// +optional
	Email string `json:"email,omitempty"`

	// Title is the contact's job title.
	// +kubebuilder:validation:MaxLength=160
	// +optional
	Title string `json:"title,omitempty"`

	// Phone is the contact's phone number.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Phone string `json:"phone,omitempty"`

	// Role classifies the contact's role in the buying committee.
	// +kubebuilder:validation:Enum=champion;decision-maker;influencer;blocker;user
	// +kubebuilder:default=influencer
	// +optional
	Role string `json:"role,omitempty"`

	// Notes holds free-form context about the contact.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// ContactStatus holds reconciler-synced fields for a Contact.
type ContactStatus struct {
	// AccountDisplayName is synced from the referenced Account's spec.displayName.
	// +optional
	AccountDisplayName string `json:"accountDisplayName,omitempty"`

	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report reconciliation health (Ready).
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
