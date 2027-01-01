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

const (
	PhasePendingApproval = "PendingApproval"
	PhaseIssued          = "Issued"
	PhaseRejected        = "Rejected"
	PhaseFailed          = "Failed"

	ReasonDuplicate           = "duplicate"
	ReasonFraudulent          = "fraudulent"
	ReasonRequestedByCustomer = "requested_by_customer"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=refundrequests,scope=Cluster
// +kubebuilder:printcolumn:name="Connection",type="string",JSONPath=".spec.connectionRef"
// +kubebuilder:printcolumn:name="Customer",type="string",JSONPath=".spec.customerEmail"
// +kubebuilder:printcolumn:name="Amount (¢)",type="integer",JSONPath=".spec.amountCents"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Refund ID",type="string",JSONPath=".status.stripeRefundID"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// RefundRequest represents a proposed Stripe refund awaiting human review.
// Agents may draft RefundRequests via MCP, while only authorized humans may
// approve-and-issue or reject them through cluster-scoped verbs.
type RefundRequest struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              RefundRequestSpec   `json:"spec,omitempty"`
	Status            RefundRequestStatus `json:"status,omitempty"`
}

// EffectivePhase returns the request phase, defaulting to PendingApproval when unset.
func (r *RefundRequest) EffectivePhase() string {
	if r.Status.Phase == "" {
		return PhasePendingApproval
	}
	return r.Status.Phase
}

// +kubebuilder:object:root=true

// RefundRequestList is a list of RefundRequests.
type RefundRequestList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RefundRequest `json:"items"`
}

// RefundRequestSpec describes the refund to review and potentially issue.
type RefundRequestSpec struct {
	// ConnectionRef is the name of the StripeConnection in this workspace.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ConnectionRef string `json:"connectionRef"`

	// ChargeID is the Stripe charge identifier to refund (e.g. ch_...).
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=255
	ChargeID string `json:"chargeID"`

	// CustomerEmail is the customer's email address for reviewer context.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=320
	CustomerEmail string `json:"customerEmail"`

	// AmountCents is the refund amount in minor currency units (cents).
	//
	// +kubebuilder:validation:Minimum=1
	AmountCents int64 `json:"amountCents"`

	// Reason categorizes the refund for Stripe and audit reporting.
	//
	// +kubebuilder:validation:Enum=duplicate;fraudulent;requested_by_customer
	Reason string `json:"reason"`

	// Notes holds optional reviewer context supplied when drafting the request.
	//
	// +optional
	// +kubebuilder:validation:MaxLength=1000
	Notes string `json:"notes,omitempty"`
}

// RefundRequestStatus reports the review and execution outcome.
type RefundRequestStatus struct {
	// Phase is the lifecycle state of the refund request.
	//
	// +optional
	// +kubebuilder:validation:Enum=PendingApproval;Issued;Rejected;Failed
	Phase string `json:"phase,omitempty"`

	// StripeRefundID is the refund ID returned by Stripe (or the mock store).
	// +optional
	StripeRefundID string `json:"stripeRefundID,omitempty"`

	// ReviewedBy records the identity that approved or rejected the request.
	// +optional
	ReviewedBy string `json:"reviewedBy,omitempty"`

	// ReviewedAt records when the approval or rejection occurred.
	// +optional
	ReviewedAt *metav1.Time `json:"reviewedAt,omitempty"`

	// LastError records the rejection note or most recent failure detail.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// ObservedGeneration is the generation the status was reconciled for.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report Ready status for the refund request.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
