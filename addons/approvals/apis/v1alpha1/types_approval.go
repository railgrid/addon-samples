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

// ConditionReady is True once the add-on has reconciled the resource status.
const ConditionReady = "Ready"

// Resource state constants for ApprovalRequest.
const (
	StatePending   = "pending"
	StateApproved  = "approved"
	StateRejected  = "rejected"
	StateCancelled = "cancelled"
)

// Priority constants for ApprovalRequest.
const (
	PriorityLow    = "low"
	PriorityNormal = "normal"
	PriorityHigh   = "high"
	PriorityUrgent = "urgent"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=approvalpolicies,scope=Cluster
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="SLA(h)",type="integer",JSONPath=".spec.slaHours"
// +kubebuilder:printcolumn:name="Requests",type="integer",JSONPath=".status.requestCount"
// +kubebuilder:printcolumn:name="Pending",type="integer",JSONPath=".status.pendingCount"
// +kubebuilder:printcolumn:name="Breached",type="integer",JSONPath=".status.breachedCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ApprovalPolicy defines a reusable multi-stage approval workflow and SLA target.
type ApprovalPolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ApprovalPolicySpec   `json:"spec,omitempty"`
	Status            ApprovalPolicyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ApprovalPolicyList is a list of ApprovalPolicy resources.
type ApprovalPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ApprovalPolicy `json:"items"`
}

// PolicyStage defines one sequential review stage and its approval quorum.
type PolicyStage struct {
	// Key is the stable identifier for this stage within the policy.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Key string `json:"key"`

	// Label is the human-readable title shown in the stepper and audit trail.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	Label string `json:"label"`

	// Approvers lists the user emails or identifiers authorized to vote in this stage.
	//
	// +kubebuilder:validation:MinItems=1
	Approvers []string `json:"approvers"`

	// Quorum is the number of unique approved votes required to complete this stage.
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=1
	Quorum int `json:"quorum"`
}

// ApprovalPolicySpec defines the stages, threshold, and SLA for a policy.
type ApprovalPolicySpec struct {
	// DisplayName is the friendly policy name shown in the console.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// Description explains when this policy applies.
	//
	// +optional
	Description string `json:"description,omitempty"`

	// Category classifies the type of approval request governed by this policy.
	//
	// +kubebuilder:validation:Enum=purchase;access;security;legal;headcount
	Category string `json:"category"`

	// MinAmountCents is the minimum monetary value (in minor currency units) for which this policy applies.
	//
	// +kubebuilder:validation:Minimum=0
	// +optional
	MinAmountCents int64 `json:"minAmountCents,omitempty"`

	// SLAHours is the target turnaround time in hours before a pending request breaches SLA.
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=720
	// +kubebuilder:default=24
	SLAHours int `json:"slaHours"`

	// Stages are executed sequentially; each must reach quorum before the next begins.
	//
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=10
	// +listType=map
	// +listMapKey=key
	Stages []PolicyStage `json:"stages"`

	// Tags organize policies for filtering and reporting.
	//
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// ApprovalPolicyStatus reports live counts aggregated across requests referencing this policy.
type ApprovalPolicyStatus struct {
	// RequestCount is the total number of requests referencing this policy.
	// +optional
	RequestCount int `json:"requestCount,omitempty"`

	// PendingCount is the number of pending requests referencing this policy.
	// +optional
	PendingCount int `json:"pendingCount,omitempty"`

	// BreachedCount is the number of pending requests referencing this policy that breached SLA.
	// +optional
	BreachedCount int `json:"breachedCount,omitempty"`

	// ObservedGeneration is the last metadata generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describe the current readiness state of the policy.
	//
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=approvalrequests,scope=Cluster
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="Policy",type="string",JSONPath=".spec.policyRef"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Priority",type="string",JSONPath=".spec.priority"
// +kubebuilder:printcolumn:name="Stage",type="integer",JSONPath=".spec.currentStageIndex"
// +kubebuilder:printcolumn:name="Breached",type="boolean",JSONPath=".status.slaBreached"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ApprovalRequest represents a single IT, access, security, legal, headcount, or purchase approval request.
type ApprovalRequest struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ApprovalRequestSpec   `json:"spec,omitempty"`
	Status            ApprovalRequestStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ApprovalRequestList is a list of ApprovalRequest resources.
type ApprovalRequestList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ApprovalRequest `json:"items"`
}

// ApprovalRequestSpec captures the request payload and workflow position.
type ApprovalRequestSpec struct {
	// Title summarizes what is being requested.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`

	// Description provides additional context for reviewers.
	//
	// +optional
	Description string `json:"description,omitempty"`

	// Category classifies the request.
	//
	// +kubebuilder:validation:Enum=purchase;access;security;legal;headcount
	Category string `json:"category"`

	// PolicyRef names the ApprovalPolicy governing this request's stages and SLA.
	//
	// +kubebuilder:validation:MinLength=1
	PolicyRef string `json:"policyRef"`

	// Requester identifies who submitted the request (e.g. email address).
	//
	// +kubebuilder:validation:MinLength=1
	Requester string `json:"requester"`

	// Team is the requesting team or department.
	//
	// +optional
	Team string `json:"team,omitempty"`

	// AmountCents is the monetary value in minor currency units (exact integer math).
	//
	// +kubebuilder:validation:Minimum=0
	// +optional
	AmountCents int64 `json:"amountCents,omitempty"`

	// Currency is the ISO 4217 currency code (defaults to USD).
	//
	// +kubebuilder:validation:MaxLength=8
	// +kubebuilder:default="USD"
	// +optional
	Currency string `json:"currency,omitempty"`

	// Priority indicates urgency.
	//
	// +kubebuilder:validation:Enum=low;normal;high;urgent
	// +kubebuilder:default="normal"
	// +optional
	Priority string `json:"priority,omitempty"`

	// State tracks the request lifecycle.
	//
	// +kubebuilder:validation:Enum=pending;approved;rejected;cancelled
	// +kubebuilder:default="pending"
	// +optional
	State string `json:"state,omitempty"`

	// CurrentStageIndex is the zero-based index into the referenced policy's stages.
	//
	// +kubebuilder:validation:Minimum=0
	// +optional
	CurrentStageIndex int `json:"currentStageIndex,omitempty"`

	// SubmittedAt is the RFC 3339 timestamp when the request was submitted.
	//
	// +optional
	SubmittedAt string `json:"submittedAt,omitempty"`

	// DueAt is the RFC 3339 SLA deadline computed from submittedAt and the policy SLA.
	//
	// +optional
	DueAt string `json:"dueAt,omitempty"`

	// ResolvedAt is the RFC 3339 timestamp when the request reached a terminal state.
	//
	// +optional
	ResolvedAt string `json:"resolvedAt,omitempty"`

	// Justification explains the business case for the request.
	//
	// +optional
	Justification string `json:"justification,omitempty"`
}

// ApprovalRequestStatus holds derived stage progress, SLA status, and decision metrics.
type ApprovalRequestStatus struct {
	// StageCount is the total number of stages in the referenced policy.
	// +optional
	StageCount int `json:"stageCount,omitempty"`

	// ApprovalsInStage is the number of unique approved votes recorded in the current stage.
	// +optional
	ApprovalsInStage int `json:"approvalsInStage,omitempty"`

	// RequiredInStage is the quorum required to complete the current stage.
	// +optional
	RequiredInStage int `json:"requiredInStage,omitempty"`

	// DecisionCount is the total number of immutable decision rows recorded for this request.
	// +optional
	DecisionCount int `json:"decisionCount,omitempty"`

	// SLABreached is true when the request is still pending past its dueAt deadline.
	// +optional
	SLABreached bool `json:"slaBreached,omitempty"`

	// Escalated is true when at least one escalation decision has been recorded.
	// +optional
	Escalated bool `json:"escalated,omitempty"`

	// ObservedGeneration is the last metadata generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describe the current readiness state of the request.
	//
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
