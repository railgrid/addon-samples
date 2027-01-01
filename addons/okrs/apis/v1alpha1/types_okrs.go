/*
Copyright 2026 The Railgrid Contrib Authors.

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

// ConditionReady reports whether an OKR object's status has been reconciled.
const ConditionReady = "Ready"

// Cycle state values.
const (
	CycleStatePlanning = "planning"
	CycleStateActive   = "active"
	CycleStateClosed   = "closed"
)

// Objective level values.
const (
	ObjectiveLevelCompany    = "company"
	ObjectiveLevelDepartment = "department"
	ObjectiveLevelTeam       = "team"
)

// Objective state values.
const (
	ObjectiveStateOnTrack   = "on_track"
	ObjectiveStateAtRisk    = "at_risk"
	ObjectiveStateBehind    = "behind"
	ObjectiveStateCompleted = "completed"
	ObjectiveStateCancelled = "cancelled"
)

// KeyResult metric types.
const (
	MetricTypeNumber        = "number"
	MetricTypePercent       = "percent"
	MetricTypeCurrencyCents = "currency_cents"
	MetricTypeBoolean       = "boolean"
)

// Confidence levels.
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

// KeyResult status values.
const (
	KRStatusOnTrack   = "on_track"
	KRStatusAtRisk    = "at_risk"
	KRStatusBehind    = "behind"
	KRStatusCompleted = "completed"
)

// CycleSpec defines a planning period (e.g., Q1 2027) for Objectives and Key Results.
type CycleSpec struct {
	// DisplayName is the human-readable cycle label, such as "Q1 2027".
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`

	// StartsAt is the inclusive cycle start date in YYYY-MM-DD format.
	// +kubebuilder:validation:Pattern=`^\d{4}-\d{2}-\d{2}$`
	StartsAt string `json:"startsAt"`

	// EndsAt is the inclusive cycle end date in YYYY-MM-DD format.
	// +kubebuilder:validation:Pattern=`^\d{4}-\d{2}-\d{2}$`
	EndsAt string `json:"endsAt"`

	// State is the lifecycle state of the cycle.
	// +kubebuilder:validation:Enum=planning;active;closed
	// +kubebuilder:default=active
	// +optional
	State string `json:"state,omitempty"`

	// Description provides context on strategic focus for this cycle.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Description string `json:"description,omitempty"`
}

// CycleStatus summarizes rolled-up progress across all objectives and KRs in a cycle.
type CycleStatus struct {
	// ObjectiveCount is the total number of non-cancelled objectives in this cycle.
	// +optional
	ObjectiveCount int32 `json:"objectiveCount,omitempty"`

	// KeyResultCount is the total number of key results in this cycle.
	// +optional
	KeyResultCount int32 `json:"keyResultCount,omitempty"`

	// AvgProgressPct is the mean progress percentage (0..100) of objectives in this cycle.
	// +optional
	AvgProgressPct int32 `json:"avgProgressPct,omitempty"`

	// AtRiskCount is the number of objectives or key results currently at_risk or behind.
	// +optional
	AtRiskCount int32 `json:"atRiskCount,omitempty"`

	// ObservedGeneration is the last spec generation observed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness and rollup errors.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// Cycle is a time-boxed OKR period.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,path=cycles,shortName=cyc
// +kubebuilder:printcolumn:name="Display",type=string,JSONPath=.spec.displayName
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=.spec.state
// +kubebuilder:printcolumn:name="Start",type=string,JSONPath=.spec.startsAt
// +kubebuilder:printcolumn:name="End",type=string,JSONPath=.spec.endsAt
// +kubebuilder:printcolumn:name="Progress",type=integer,JSONPath=.status.avgProgressPct
// +kubebuilder:printcolumn:name="Objectives",type=integer,JSONPath=.status.objectiveCount
type Cycle struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CycleSpec   `json:"spec,omitempty"`
	Status CycleStatus `json:"status,omitempty"`
}

// CycleList is a list of Cycle objects.
//
// +kubebuilder:object:root=true
type CycleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Cycle `json:"items"`
}

// ObjectiveSpec defines a qualitative goal aligned to a cycle and optional parent objective.
type ObjectiveSpec struct {
	// Title is the concise objective statement.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=240
	Title string `json:"title"`

	// Description elaborates why this objective matters.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	Description string `json:"description,omitempty"`

	// CycleRef is the object name of the Cycle this objective belongs to.
	// +kubebuilder:validation:MinLength=1
	CycleRef string `json:"cycleRef"`

	// ParentObjectiveRef optionally links this objective beneath a higher-level objective.
	// +optional
	ParentObjectiveRef string `json:"parentObjectiveRef,omitempty"`

	// Owner is the accountable person (email or handle).
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Owner string `json:"owner,omitempty"`

	// Team is the owning team or department name.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Team string `json:"team,omitempty"`

	// Level places the objective in the alignment hierarchy.
	// +kubebuilder:validation:Enum=company;department;team
	// +kubebuilder:default=team
	// +optional
	Level string `json:"level,omitempty"`

	// State is the owner-declared status of the objective.
	// +kubebuilder:validation:Enum=on_track;at_risk;behind;completed;cancelled
	// +kubebuilder:default=on_track
	// +optional
	State string `json:"state,omitempty"`
}

// ObjectiveStatus reports the rolled-up progress of an objective's key results.
type ObjectiveStatus struct {
	// KeyResultCount is the number of key results linked to this objective.
	// +optional
	KeyResultCount int32 `json:"keyResultCount,omitempty"`

	// ProgressPct is the weighted average progress (0..100) rolled up from child KRs.
	// +optional
	ProgressPct int32 `json:"progressPct,omitempty"`

	// Confidence is rolled up from child key results (high, medium, low).
	// +optional
	Confidence string `json:"confidence,omitempty"`

	// LastCheckinAt is the timestamp of the most recent check-in across child KRs.
	// +optional
	LastCheckinAt *metav1.Time `json:"lastCheckinAt,omitempty"`

	// ObservedGeneration is the last spec generation observed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness and rollup errors.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// Objective is a strategic goal within a Cycle.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,path=objectives,shortName=obj
// +kubebuilder:printcolumn:name="Title",type=string,JSONPath=.spec.title
// +kubebuilder:printcolumn:name="Cycle",type=string,JSONPath=.spec.cycleRef
// +kubebuilder:printcolumn:name="Level",type=string,JSONPath=.spec.level
// +kubebuilder:printcolumn:name="Team",type=string,JSONPath=.spec.team
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=.spec.state
// +kubebuilder:printcolumn:name="Progress",type=integer,JSONPath=.status.progressPct
type Objective struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ObjectiveSpec   `json:"spec,omitempty"`
	Status ObjectiveStatus `json:"status,omitempty"`
}

// ObjectiveList is a list of Objective objects.
//
// +kubebuilder:object:root=true
type ObjectiveList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Objective `json:"items"`
}

// KeyResultSpec defines a measurable outcome attached to an Objective.
type KeyResultSpec struct {
	// Title is the measurable outcome statement.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=240
	Title string `json:"title"`

	// ObjectiveRef is the object name of the parent Objective.
	// +kubebuilder:validation:MinLength=1
	ObjectiveRef string `json:"objectiveRef"`

	// CycleRef is the object name of the Cycle this KR belongs to.
	// +kubebuilder:validation:MinLength=1
	CycleRef string `json:"cycleRef"`

	// Owner is the accountable person for checking in this KR.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Owner string `json:"owner,omitempty"`

	// MetricType defines how start/target/current integer values are formatted and scored.
	// +kubebuilder:validation:Enum=number;percent;currency_cents;boolean
	// +kubebuilder:default=number
	// +optional
	MetricType string `json:"metricType,omitempty"`

	// StartValue is the baseline integer value (cents for currency_cents, 0/1 for boolean).
	StartValue int64 `json:"startValue"`

	// TargetValue is the goal integer value. May be less than StartValue for decreasing targets.
	TargetValue int64 `json:"targetValue"`

	// CurrentValue is the latest reported integer value.
	CurrentValue int64 `json:"currentValue"`

	// Weight scales this KR's contribution to its parent objective's progress rollup.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	// +kubebuilder:default=1
	// +optional
	Weight int32 `json:"weight,omitempty"`

	// Confidence is the owner's latest confidence rating.
	// +kubebuilder:validation:Enum=high;medium;low
	// +kubebuilder:default=medium
	// +optional
	Confidence string `json:"confidence,omitempty"`

	// Notes holds optional guidance or measurement notes.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// KeyResultStatus reports computed progress and check-in history stats for a KR.
type KeyResultStatus struct {
	// ProgressPct is the computed progress percentage (0..100).
	// +optional
	ProgressPct int32 `json:"progressPct,omitempty"`

	// Status is derived from progress versus elapsed cycle pace (on_track, at_risk, behind, completed).
	// +optional
	Status string `json:"status,omitempty"`

	// CheckinCount is the total number of immutable check-in rows recorded in Postgres.
	// +optional
	CheckinCount int32 `json:"checkinCount,omitempty"`

	// LastCheckinAt is the timestamp of the latest check-in row.
	// +optional
	LastCheckinAt *metav1.Time `json:"lastCheckinAt,omitempty"`

	// ObservedGeneration is the last spec generation observed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness and persistence errors.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// KeyResult is a quantitative outcome attached to an Objective.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,path=keyresults,shortName=kr
// +kubebuilder:printcolumn:name="Title",type=string,JSONPath=.spec.title
// +kubebuilder:printcolumn:name="Objective",type=string,JSONPath=.spec.objectiveRef
// +kubebuilder:printcolumn:name="Metric",type=string,JSONPath=.spec.metricType
// +kubebuilder:printcolumn:name="Current",type=integer,JSONPath=.spec.currentValue
// +kubebuilder:printcolumn:name="Target",type=integer,JSONPath=.spec.targetValue
// +kubebuilder:printcolumn:name="Progress",type=integer,JSONPath=.status.progressPct
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=.status.status
type KeyResult struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   KeyResultSpec   `json:"spec,omitempty"`
	Status KeyResultStatus `json:"status,omitempty"`
}

// KeyResultList is a list of KeyResult objects.
//
// +kubebuilder:object:root=true
type KeyResultList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []KeyResult `json:"items"`
}
