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

// ConditionReady is True once the add-on has reconciled the Flag's status.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=flags,scope=Cluster
// +kubebuilder:printcolumn:name="Key",type="string",JSONPath=".spec.key"
// +kubebuilder:printcolumn:name="Default",type="boolean",JSONPath=".spec.defaultValue"
// +kubebuilder:printcolumn:name="KillSwitch",type="boolean",JSONPath=".spec.killSwitch"
// +kubebuilder:printcolumn:name="ActiveEnvs",type="integer",JSONPath=".status.activeEnvironments"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Flag declares a feature flag with per-environment rollout rules, targeting
// lists, and an emergency kill switch. It is cluster-scoped so verbs can be
// served directly on Flag objects.
type Flag struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              FlagSpec   `json:"spec,omitempty"`
	Status            FlagStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// FlagList is a list of Flags.
type FlagList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Flag `json:"items"`
}

// FlagSpec defines the desired state and evaluation rules of a Flag.
type FlagSpec struct {
	// DisplayName is a human-readable label for the flag.
	// +optional
	DisplayName string `json:"displayName,omitempty"`

	// Key is the identifier applications pass when evaluating the flag.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	Key string `json:"key"`

	// Description explains what the flag controls.
	// +optional
	Description string `json:"description,omitempty"`

	// DefaultValue is returned when no environment rule matches.
	DefaultValue bool `json:"defaultValue"`

	// KillSwitch forces every evaluation of the flag to return false.
	// +optional
	KillSwitch bool `json:"killSwitch,omitempty"`

	// Environments holds per-environment enablement, percentage rollout, and
	// allow/deny targeting rules.
	// +optional
	Environments []EnvironmentRule `json:"environments,omitempty"`

	// Tags categorize the flag for filtering and organization.
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// EnvironmentRule configures evaluation behavior for a single environment.
type EnvironmentRule struct {
	// Name identifies the environment (for example, development, staging, production).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Name string `json:"name"`

	// Enabled controls whether the rule is active for rollout evaluation.
	Enabled bool `json:"enabled"`

	// RolloutPercent is the percentage of subjects (0..100) enabled via
	// deterministic FNV-1a bucketing.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	RolloutPercent int `json:"rolloutPercent"`

	// AllowList lists subjects explicitly forced on before rollout evaluation.
	// +optional
	AllowList []string `json:"allowList,omitempty"`

	// DenyList lists subjects explicitly forced off before allowList and rollout evaluation.
	// +optional
	DenyList []string `json:"denyList,omitempty"`
}

// FlagStatus reports reconciled state and audit metadata for a Flag.
type FlagStatus struct {
	// ActiveEnvironments counts enabled environments when the kill switch is inactive.
	// +optional
	ActiveEnvironments int `json:"activeEnvironments,omitempty"`

	// LastEvaluatedAt records the most recent evaluation timestamp when tracked.
	// +optional
	LastEvaluatedAt *metav1.Time `json:"lastEvaluatedAt,omitempty"`

	// LastToggledBy is the identity that last invoked toggle or kill-switch.
	// +optional
	LastToggledBy string `json:"lastToggledBy,omitempty"`

	// LastToggledAt is when toggle or kill-switch was last invoked.
	// +optional
	LastToggledAt *metav1.Time `json:"lastToggledAt,omitempty"`

	// ObservedGeneration is the most recent generation observed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describes the current state of the Flag.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
