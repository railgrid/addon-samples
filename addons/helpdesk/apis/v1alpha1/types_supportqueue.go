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
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type=string,JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Open",type=integer,JSONPath=".status.openCount"
// +kubebuilder:printcolumn:name="Breached",type=integer,JSONPath=".status.breachedCount"
// +kubebuilder:printcolumn:name="Avg CSAT",type=string,JSONPath=".status.avgCSAT"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// SupportQueue configures routing defaults and SLA targets for a helpdesk queue.
type SupportQueue struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SupportQueueSpec   `json:"spec,omitempty"`
	Status SupportQueueStatus `json:"status,omitempty"`
}

// SupportQueueSpec defines the desired state of SupportQueue.
type SupportQueueSpec struct {
	// DisplayName is the human-friendly name shown in the inbox and queue switcher.
	// +kubebuilder:validation:MinLength=1
	DisplayName string `json:"displayName"`

	// Description explains what requests belong in this queue.
	Description string `json:"description,omitempty"`

	// DefaultAssignee is the agent assigned to new tickets if no assignee is specified.
	DefaultAssignee string `json:"defaultAssignee,omitempty"`

	// RoutingTags lists tags that help route or categorize tickets in this queue.
	RoutingTags []string `json:"routingTags,omitempty"`

	// FirstResponseSLASeconds is the target seconds from ticket creation to first public agent response.
	// +kubebuilder:validation:Minimum=60
	// +kubebuilder:default=3600
	FirstResponseSLASeconds int `json:"firstResponseSLASeconds,omitempty"`

	// ResolutionSLASeconds is the target seconds from ticket creation to resolution.
	// +kubebuilder:validation:Minimum=60
	// +kubebuilder:default=86400
	ResolutionSLASeconds int `json:"resolutionSLASeconds,omitempty"`
}

// SupportQueueStatus defines the observed state of SupportQueue.
type SupportQueueStatus struct {
	OpenCount          int                `json:"openCount,omitempty"`
	BreachedCount      int                `json:"breachedCount,omitempty"`
	AvgCSAT            string             `json:"avgCSAT,omitempty"`
	ObservedGeneration int64              `json:"observedGeneration,omitempty"`
	Conditions         []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true

// SupportQueueList contains a list of SupportQueue.
type SupportQueueList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SupportQueue `json:"items"`
}
