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

// ConditionReady is True once the add-on has reconciled the resource's status
// for its current generation.
const ConditionReady = "Ready"

// Experiment lifecycle states.
const (
	StateDraft     = "draft"
	StateRunning   = "running"
	StatePaused    = "paused"
	StateConcluded = "concluded"
)

// Metric optimization directions.
const (
	DirectionHigherIsBetter = "higher_is_better"
	DirectionLowerIsBetter  = "lower_is_better"
)

// Metric display units.
const (
	UnitPercent = "percent"
	UnitCount   = "count"
	UnitMs      = "ms"
	UnitUSD     = "usd"
)

// Metric source types.
const (
	MetricSourceNative        = "native"
	MetricSourceSemanticAI    = "semantic-ai"
	MetricSourceDataWarehouse = "data-warehouse"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=metricdefinitions,scope=Cluster
// +kubebuilder:printcolumn:name="Event",type="string",JSONPath=".spec.eventName"
// +kubebuilder:printcolumn:name="Direction",type="string",JSONPath=".spec.direction"
// +kubebuilder:printcolumn:name="Unit",type="string",JSONPath=".spec.unit"
// +kubebuilder:printcolumn:name="Experiments",type="integer",JSONPath=".status.experimentCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// MetricDefinition defines a reusable conversion or guardrail metric referenced
// by experiments in a workspace.
type MetricDefinition struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              MetricDefinitionSpec   `json:"spec,omitempty"`
	Status            MetricDefinitionStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MetricDefinitionList is a list of MetricDefinitions.
type MetricDefinitionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MetricDefinition `json:"items"`
}

// MetricDefinitionSpec configures a metric definition.
type MetricDefinitionSpec struct {
	// DisplayName is the human-readable name shown in the console.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// EventName is the tracked event identifier recorded with conversions.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	EventName string `json:"eventName"`

	// Description explains what the metric measures and how it is calculated.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`

	// Direction indicates whether higher or lower values represent improvement.
	// +kubebuilder:validation:Enum=higher_is_better;lower_is_better
	// +kubebuilder:default=higher_is_better
	// +optional
	Direction string `json:"direction,omitempty"`

	// Unit controls formatting in charts and comparison tables.
	// +kubebuilder:validation:Enum=percent;count;ms;usd
	// +kubebuilder:default=percent
	// +optional
	Unit string `json:"unit,omitempty"`

	// MinimumDetectableEffectPct is the target relative lift (%) the metric is sized to detect.
	// +optional
	MinimumDetectableEffectPct float64 `json:"minimumDetectableEffectPct,omitempty"`

	// Tags categorize metrics for filtering in the console library.
	// +optional
	Tags []string `json:"tags,omitempty"`

	// SourceType identifies how this metric is sourced (native SDK events, semantic-ai, or data-warehouse).
	// +kubebuilder:validation:Enum=native;semantic-ai;data-warehouse
	// +kubebuilder:default=native
	// +optional
	SourceType string `json:"sourceType,omitempty"`

	// SemanticModelRef references a SemanticModel in semantic-ai.railgrid.ai when SourceType is semantic-ai.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SemanticModelRef string `json:"semanticModelRef,omitempty"`

	// SemanticDataset names the dataset inside SemanticModelRef.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SemanticDataset string `json:"semanticDataset,omitempty"`

	// SemanticMetric names the semantic metric inside SemanticDataset.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SemanticMetric string `json:"semanticMetric,omitempty"`

	// WarehouseTableRef references an imported Table in data-warehouse.railgrid.ai when SourceType is data-warehouse.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	WarehouseTableRef string `json:"warehouseTableRef,omitempty"`

	// SQLTemplate provides an optional warehouse read-only SQL template for metric ingestion.
	// +kubebuilder:validation:MaxLength=8192
	// +optional
	SQLTemplate string `json:"sqlTemplate,omitempty"`
}

// MetricDefinitionStatus reports usage across experiments in the workspace.
type MetricDefinitionStatus struct {
	// ExperimentCount is the number of experiments referencing this metric as primary or secondary.
	// +optional
	ExperimentCount int32 `json:"experimentCount,omitempty"`

	// ObservedGeneration is the last metadata.generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=experiments,scope=Cluster
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Allocation",type="integer",JSONPath=".spec.trafficAllocationPct"
// +kubebuilder:printcolumn:name="Exposures",type="integer",JSONPath=".status.totalExposures"
// +kubebuilder:printcolumn:name="Lift",type="string",JSONPath=".status.bestLiftPct"
// +kubebuilder:printcolumn:name="Significant",type="boolean",JSONPath=".status.significant"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Experiment represents a controlled A/B or multivariate test with deterministic
// SHA-256 traffic bucketing and frequentist two-proportion z-test statistics.
type Experiment struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ExperimentSpec   `json:"spec,omitempty"`
	Status            ExperimentStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ExperimentList is a list of Experiments.
type ExperimentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Experiment `json:"items"`
}

// VariantSpec defines one arm of an experiment.
type VariantSpec struct {
	// Key is the stable identifier returned by deterministic bucketing and stored in events.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Key string `json:"key"`

	// Name is the human-readable variant label.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	Name string `json:"name"`

	// Weight is the relative traffic allocation weight for this variant.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10000
	Weight int `json:"weight"`

	// IsControl marks this variant as the baseline for lift and significance calculations.
	// +optional
	IsControl bool `json:"isControl,omitempty"`
}

// ExperimentSpec configures an experiment's hypothesis, bucketing, and lifecycle.
type ExperimentSpec struct {
	// DisplayName is the human-readable experiment title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// Hypothesis states the expected behavioral or metric impact.
	// +kubebuilder:validation:MaxLength=2048
	// +optional
	Hypothesis string `json:"hypothesis,omitempty"`

	// Owner identifies the team or engineer accountable for the experiment.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Owner string `json:"owner,omitempty"`

	// PrimaryMetricRef is the name of the primary MetricDefinition.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	PrimaryMetricRef string `json:"primaryMetricRef"`

	// SecondaryMetricRefs lists guardrail or secondary MetricDefinition names.
	// +optional
	SecondaryMetricRefs []string `json:"secondaryMetricRefs,omitempty"`

	// GuardrailMetricRefs lists guardrail MetricDefinition names monitored for regressions.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	GuardrailMetricRefs []string `json:"guardrailMetricRefs,omitempty"`

	// RepositoryRef optionally links this experiment to a code.railgrid.ai Repository.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	RepositoryRef string `json:"repositoryRef,omitempty"`

	// FeatureFlagKey optionally records the feature flag key controlled by this experiment.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	FeatureFlagKey string `json:"featureFlagKey,omitempty"`

	// LinkedDocumentRef optionally records the worksuite.railgrid.ai Document containing the published readout.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	LinkedDocumentRef string `json:"linkedDocumentRef,omitempty"`

	// LinkedWorkItemRef optionally records the factory.providers.railgrid.ai WorkItem created for rollout or flag cleanup.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	LinkedWorkItemRef string `json:"linkedWorkItemRef,omitempty"`

	// Tags categorize experiments for filtering in the console.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`

	// State is the lifecycle stage of the experiment.
	// +kubebuilder:validation:Enum=draft;running;paused;concluded
	// +kubebuilder:default=draft
	// +optional
	State string `json:"state,omitempty"`

	// HashSalt isolates deterministic subject hashing from other experiments.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	HashSalt string `json:"hashSalt,omitempty"`

	// TrafficAllocationPct is the percentage of subjects eligible to enter the experiment (1..100).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	// +kubebuilder:default=100
	// +optional
	TrafficAllocationPct int `json:"trafficAllocationPct,omitempty"`

	// Variants defines the experiment arms and their relative weights.
	// +kubebuilder:validation:MinItems=2
	// +kubebuilder:validation:MaxItems=20
	// +listType=map
	// +listMapKey=key
	Variants []VariantSpec `json:"variants"`

	// TargetSampleSize is the desired total exposures before making a ship decision.
	// +kubebuilder:validation:Minimum=0
	// +optional
	TargetSampleSize int `json:"targetSampleSize,omitempty"`

	// ConfidenceLevel is the statistical confidence level (e.g. 0.95 for alpha=0.05).
	// +optional
	ConfidenceLevel float64 `json:"confidenceLevel,omitempty"`

	// StartedAt records when the experiment entered running state.
	// +optional
	StartedAt *metav1.Time `json:"startedAt,omitempty"`

	// ConcludedAt records when the experiment was concluded.
	// +optional
	ConcludedAt *metav1.Time `json:"concludedAt,omitempty"`

	// WinningVariant records the chosen variant key upon conclusion.
	// +optional
	WinningVariant string `json:"winningVariant,omitempty"`

	// ConclusionNotes summarizes the final decision and learnings.
	// +kubebuilder:validation:MaxLength=2048
	// +optional
	ConclusionNotes string `json:"conclusionNotes,omitempty"`
}

// ExperimentStatus summarizes live exposure, conversion, and statistical results.
type ExperimentStatus struct {
	// TotalExposures is the total recorded exposure events across all variants.
	// +optional
	TotalExposures int64 `json:"totalExposures,omitempty"`

	// TotalConversions is the total recorded conversion events across all variants.
	// +optional
	TotalConversions int64 `json:"totalConversions,omitempty"`

	// BestLiftPct is the formatted relative lift percentage of the best treatment variant (e.g. "+14.2%").
	// +optional
	BestLiftPct string `json:"bestLiftPct,omitempty"`

	// PValue is the formatted two-sided p-value for the best treatment variant (e.g. "0.0021").
	// +optional
	PValue string `json:"pValue,omitempty"`

	// Significant is True when at least one treatment variant achieves statistical significance.
	// +optional
	Significant bool `json:"significant,omitempty"`

	// ObservedGeneration is the last metadata.generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
