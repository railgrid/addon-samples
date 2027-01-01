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
// +kubebuilder:resource:scope=Cluster,path=replymacros,singular=replymacro
// +kubebuilder:printcolumn:name="Title",type=string,JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Queue",type=string,JSONPath=".spec.queueRef"
// +kubebuilder:printcolumn:name="Set Status",type=string,JSONPath=".spec.setStatus"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// ReplyMacro defines a reusable canned response and optional ticket update template.
type ReplyMacro struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ReplyMacroSpec   `json:"spec,omitempty"`
	Status ReplyMacroStatus `json:"status,omitempty"`
}

// ReplyMacroSpec defines the desired state of ReplyMacro.
type ReplyMacroSpec struct {
	// Title is the short display name of the macro.
	// +kubebuilder:validation:MinLength=1
	Title string `json:"title"`

	// Body is the reply text inserted when applying the macro.
	// +kubebuilder:validation:MinLength=1
	Body string `json:"body"`

	// QueueRef optionally scopes the macro to a specific SupportQueue.
	QueueRef string `json:"queueRef,omitempty"`

	// SetStatus optionally transitions the ticket status when applied.
	// +kubebuilder:validation:Enum=open;pending;resolved;closed
	SetStatus string `json:"setStatus,omitempty"`

	// Tags optionally adds categorization tags to the ticket when applied.
	Tags []string `json:"tags,omitempty"`
}

// ReplyMacroStatus defines the observed state of ReplyMacro.
type ReplyMacroStatus struct {
	ObservedGeneration int64              `json:"observedGeneration,omitempty"`
	Conditions         []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true

// ReplyMacroList contains a list of ReplyMacro.
type ReplyMacroList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ReplyMacro `json:"items"`
}
