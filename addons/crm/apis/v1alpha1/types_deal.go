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

// AnnotationLastStage tracks the stage recorded when stageEnteredAt was last set,
// so direct CRD stage patches reset stageEnteredAt accurately.
const AnnotationLastStage = "crm.samples.railgrid.ai/last-stage"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=deals,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Account",type="string",JSONPath=".spec.accountRef"
// +kubebuilder:printcolumn:name="Stage",type="string",JSONPath=".spec.stage"
// +kubebuilder:printcolumn:name="Amount Cents",type="integer",JSONPath=".spec.amountCents"
// +kubebuilder:printcolumn:name="Prob %",type="integer",JSONPath=".spec.probability"
// +kubebuilder:printcolumn:name="Close Date",type="string",JSONPath=".spec.expectedCloseDate"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Deal represents a sales opportunity tracked through the CRM pipeline.
type Deal struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              DealSpec   `json:"spec,omitempty"`
	Status            DealStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// DealList is a list of Deals.
type DealList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Deal `json:"items"`
}

// DealSpec defines the commercial terms and pipeline state of a Deal.
type DealSpec struct {
	// AccountRef is the metadata.name of the parent Account object.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	AccountRef string `json:"accountRef"`

	// PrimaryContactRef is the optional metadata.name of the primary Contact.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	PrimaryContactRef string `json:"primaryContactRef,omitempty"`

	// DisplayName is the opportunity title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	DisplayName string `json:"displayName"`

	// AmountCents is the deal value in minor currency units (cents).
	// +kubebuilder:validation:Minimum=0
	AmountCents int64 `json:"amountCents"`

	// Currency is the ISO-4217 currency code.
	// +kubebuilder:validation:MaxLength=8
	// +kubebuilder:default=USD
	// +optional
	Currency string `json:"currency,omitempty"`

	// Stage is the pipeline stage.
	// +kubebuilder:validation:Enum=lead;qualified;proposal;negotiation;closed-won;closed-lost
	// +kubebuilder:default=lead
	Stage string `json:"stage"`

	// Probability is the win likelihood percentage (0-100).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +optional
	Probability *int `json:"probability,omitempty"`

	// ExpectedCloseDate is the target close date formatted as YYYY-MM-DD.
	// +kubebuilder:validation:Pattern=`^$|^\d{4}-\d{2}-\d{2}$`
	// +optional
	ExpectedCloseDate string `json:"expectedCloseDate,omitempty"`

	// Owner is the deal owner name or email.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Owner string `json:"owner,omitempty"`

	// NextStep describes the concrete next action to move the deal forward.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	NextStep string `json:"nextStep,omitempty"`

	// LossReason records why a closed-lost deal was lost.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	LossReason string `json:"lossReason,omitempty"`
}

// DealStatus holds reconciler-maintained velocity and activity metrics.
type DealStatus struct {
	// DaysInStage is the number of whole days elapsed since stageEnteredAt.
	// +optional
	DaysInStage int `json:"daysInStage,omitempty"`

	// StageEnteredAt is when the Deal entered its current stage.
	// +optional
	StageEnteredAt *metav1.Time `json:"stageEnteredAt,omitempty"`

	// ActivityCount is the number of activities logged against this Deal.
	// +optional
	ActivityCount int `json:"activityCount,omitempty"`

	// LastActivityAt is the timestamp of the most recent activity on this Deal.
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
