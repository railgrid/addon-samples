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
// +kubebuilder:resource:path=savedinsights,scope=Cluster
// +kubebuilder:printcolumn:name="Source",type="string",JSONPath=".spec.sourceRef"
// +kubebuilder:printcolumn:name="Type",type="string",JSONPath=".spec.insightType"
// +kubebuilder:printcolumn:name="Headline",type="string",JSONPath=".status.headlineValue"
// +kubebuilder:printcolumn:name="Delta",type="string",JSONPath=".status.deltaPercent"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// SavedInsight defines a recurring trend, funnel, or retention query computed
// against an AnalyticsSource and snapshotted into Postgres.
type SavedInsight struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              SavedInsightSpec   `json:"spec,omitempty"`
	Status            SavedInsightStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SavedInsightList is a list of SavedInsights.
type SavedInsightList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SavedInsight `json:"items"`
}

// SavedInsightSpec defines the query to execute and snapshot.
type SavedInsightSpec struct {
	// SourceRef names the AnalyticsSource in the same workspace.
	// +kubebuilder:validation:MinLength=1
	SourceRef string `json:"sourceRef"`
	// DisplayName is a human-friendly title for the console.
	// +optional
	DisplayName string `json:"displayName,omitempty"`
	// InsightType selects the query visualization type.
	// +kubebuilder:validation:Enum=trend;funnel;retention
	// +kubebuilder:default=trend
	InsightType string `json:"insightType"`
	// Events lists one or more analytics event names included in the query.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=20
	Events []string `json:"events"`
	// RangeDays is the lookback window in days. Defaults to 14.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=365
	// +kubebuilder:default=14
	// +optional
	RangeDays int `json:"rangeDays,omitempty"`
	// BreakdownBy optionally groups results by an event property.
	// +optional
	BreakdownBy string `json:"breakdownBy,omitempty"`
	// FeatureFlagKey optionally compares conversion across feature-flag variants.
	// +optional
	FeatureFlagKey string `json:"featureFlagKey,omitempty"`
}

// SavedInsightStatus reports the latest computed snapshot headline and health.
type SavedInsightStatus struct {
	// LastComputedAt is when the latest snapshot was written to Postgres.
	// +optional
	LastComputedAt *metav1.Time `json:"lastComputedAt,omitempty"`
	// HeadlineValue is the primary formatted KPI value of the latest snapshot.
	// +optional
	HeadlineValue string `json:"headlineValue,omitempty"`
	// DeltaPercent is the formatted period-over-period delta (e.g. "+12.4%").
	// +optional
	DeltaPercent string `json:"deltaPercent,omitempty"`
	// LastError records the most recent computation error, without secrets.
	// +optional
	LastError string `json:"lastError,omitempty"`
	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions holds the Ready condition.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
