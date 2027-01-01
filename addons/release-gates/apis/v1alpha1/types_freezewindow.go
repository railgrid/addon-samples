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

// ConditionReady is the standard readiness condition for release-gates kinds.
const ConditionReady = "Ready"

// FreezeWindow lifecycle phases.
const (
	FreezePhaseScheduled = "Scheduled"
	FreezePhaseActive    = "Active"
	FreezePhaseEnded     = "Ended"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=freezewindows,scope=Cluster
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Active",type="boolean",JSONPath=".status.active"
// +kubebuilder:printcolumn:name="Starts",type="string",JSONPath=".spec.startsAt"
// +kubebuilder:printcolumn:name="Ends",type="string",JSONPath=".spec.endsAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// FreezeWindow defines a time-bounded deployment freeze for one or more
// environments and optionally specific services.
type FreezeWindow struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              FreezeWindowSpec   `json:"spec,omitempty"`
	Status            FreezeWindowStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// FreezeWindowList is a list of FreezeWindows.
type FreezeWindowList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []FreezeWindow `json:"items"`
}

// FreezeWindowSpec declares when and where deploys are frozen.
type FreezeWindowSpec struct {
	// DisplayName is a human-readable label for the freeze window.
	// +optional
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName,omitempty"`

	// Environments lists the target environments covered by this freeze.
	// +kubebuilder:validation:MinItems=1
	Environments []string `json:"environments"`

	// Services restricts the freeze to specific services. When empty, all
	// services in the listed environments are frozen.
	// +optional
	Services []string `json:"services,omitempty"`

	// StartsAt is the UTC timestamp when the freeze begins (inclusive).
	StartsAt metav1.Time `json:"startsAt"`

	// EndsAt is the UTC timestamp when the freeze ends (exclusive).
	EndsAt metav1.Time `json:"endsAt"`

	// Reason explains why deploys are frozen during this window.
	// +optional
	// +kubebuilder:validation:MaxLength=512
	Reason string `json:"reason,omitempty"`

	// Owner identifies the team or person responsible for the freeze window.
	// +optional
	// +kubebuilder:validation:MaxLength=128
	Owner string `json:"owner,omitempty"`
}

// FreezeWindowStatus reports the computed lifecycle state of a FreezeWindow.
type FreezeWindowStatus struct {
	// Active is true while startsAt <= now < endsAt.
	// +optional
	Active bool `json:"active,omitempty"`

	// Phase is Scheduled, Active, or Ended.
	// +optional
	// +kubebuilder:validation:Enum=Scheduled;Active;Ended
	Phase string `json:"phase,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions captures the reconciliation status of the FreezeWindow.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
