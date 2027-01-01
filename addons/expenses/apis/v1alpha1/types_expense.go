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

// ConditionReady is True once the add-on has reconciled the resource status
// against the PostgreSQL ledger.
const ConditionReady = "Ready"

// Report lifecycle states.
const (
	StateDraft      = "draft"
	StateSubmitted  = "submitted"
	StateApproved   = "approved"
	StateRejected   = "rejected"
	StateReimbursed = "reimbursed"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=expensepolicies,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Currency",type="string",JSONPath=".spec.currency"
// +kubebuilder:printcolumn:name="Reports",type="integer",JSONPath=".status.reportCount"
// +kubebuilder:printcolumn:name="Pending",type="integer",JSONPath=".status.pendingCount"
// +kubebuilder:printcolumn:name="Budget %",type="integer",JSONPath=".status.budgetUtilizationPct"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ExpensePolicy defines spending rules, receipt thresholds, auto-approval
// limits, approvers, and monthly budget ceilings for expense reports.
type ExpensePolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ExpensePolicySpec   `json:"spec,omitempty"`
	Status            ExpensePolicyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ExpensePolicyList is a list of ExpensePolicy objects.
type ExpensePolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ExpensePolicy `json:"items"`
}

// ExpensePolicySpec holds the rules enforced on ExpenseReports referencing it.
type ExpensePolicySpec struct {
	// DisplayName is the human-readable policy name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// Description explains who and what this policy covers.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`

	// Categories lists allowed expense categories (e.g. Travel, Meals, Software).
	// Empty means any category is allowed.
	// +kubebuilder:validation:MaxItems=50
	// +optional
	Categories []string `json:"categories,omitempty"`

	// MaxItemAmountCents flags any single line item exceeding this amount (in minor units).
	// Zero disables the cap.
	// +kubebuilder:validation:Minimum=0
	// +optional
	MaxItemAmountCents int64 `json:"maxItemAmountCents,omitempty"`

	// AutoApproveUnderCents automatically approves submitted reports whose total is
	// at or below this amount and have zero policy violations. Zero disables auto-approval.
	// +kubebuilder:validation:Minimum=0
	// +optional
	AutoApproveUnderCents int64 `json:"autoApproveUnderCents,omitempty"`

	// ReceiptRequiredOverCents flags any line item exceeding this amount without a receiptRef.
	// Zero means receipts are not strictly enforced by threshold.
	// +kubebuilder:validation:Minimum=0
	// +optional
	ReceiptRequiredOverCents int64 `json:"receiptRequiredOverCents,omitempty"`

	// MonthlyBudgetCents is the monthly approved/reimbursed budget ceiling for utilization tracking.
	// +kubebuilder:validation:Minimum=0
	// +optional
	MonthlyBudgetCents int64 `json:"monthlyBudgetCents,omitempty"`

	// Currency is the ISO-4217 3-letter currency code (defaults to USD).
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=3
	// +kubebuilder:default="USD"
	// +optional
	Currency string `json:"currency,omitempty"`

	// Approvers lists emails or usernames authorized to review reports under this policy.
	// +kubebuilder:validation:MaxItems=50
	// +optional
	Approvers []string `json:"approvers,omitempty"`
}

// ExpensePolicyStatus reports aggregated spend and report counts for the policy.
type ExpensePolicyStatus struct {
	// ReportCount is the total number of ExpenseReports referencing this policy.
	// +optional
	ReportCount int32 `json:"reportCount,omitempty"`

	// PendingCount is the number of reports in submitted state awaiting review.
	// +optional
	PendingCount int32 `json:"pendingCount,omitempty"`

	// ApprovedSpendCents is the sum of totalCents for approved and reimbursed reports.
	// +optional
	ApprovedSpendCents int64 `json:"approvedSpendCents,omitempty"`

	// BudgetUtilizationPct is ApprovedSpendCents / MonthlyBudgetCents clamped to 0..100.
	// +optional
	BudgetUtilizationPct int32 `json:"budgetUtilizationPct,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describe the current readiness state of the policy.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=expensereports,scope=Cluster
// +kubebuilder:printcolumn:name="Title",type="string",JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Employee",type="string",JSONPath=".spec.employeeEmail"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Items",type="integer",JSONPath=".status.itemCount"
// +kubebuilder:printcolumn:name="Total Cents",type="integer",JSONPath=".status.totalCents"
// +kubebuilder:printcolumn:name="Violations",type="integer",JSONPath=".status.policyViolationCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ExpenseReport represents an employee expense report in kcp whose line items
// and immutable audit trail are stored in PostgreSQL.
type ExpenseReport struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ExpenseReportSpec   `json:"spec,omitempty"`
	Status            ExpenseReportStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ExpenseReportList is a list of ExpenseReport objects.
type ExpenseReportList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ExpenseReport `json:"items"`
}

// ExpenseReportSpec describes the report metadata and approval workflow state.
type ExpenseReportSpec struct {
	// Title is a short summary of the expense report.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`

	// EmployeeEmail is the owner submitting the expenses.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=254
	EmployeeEmail string `json:"employeeEmail"`

	// Department is the cost center or department charged.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Department string `json:"department,omitempty"`

	// PolicyRef is the name of the ExpensePolicy governing this report.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	PolicyRef string `json:"policyRef,omitempty"`

	// State tracks the workflow lifecycle.
	// +kubebuilder:validation:Enum=draft;submitted;approved;rejected;reimbursed
	// +kubebuilder:default="draft"
	// +optional
	State string `json:"state,omitempty"`

	// Currency is the ISO-4217 3-letter currency code (defaults to USD).
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=3
	// +kubebuilder:default="USD"
	// +optional
	Currency string `json:"currency,omitempty"`

	// Notes contains optional context or business justification.
	// +kubebuilder:validation:MaxLength=2048
	// +optional
	Notes string `json:"notes,omitempty"`

	// SubmittedAt records when the report was submitted (RFC 3339).
	// +optional
	SubmittedAt string `json:"submittedAt,omitempty"`

	// ApprovedBy records the approver email/identity or "policy:auto-approve".
	// +optional
	ApprovedBy string `json:"approvedBy,omitempty"`

	// ApprovedAt records when the report was approved (RFC 3339).
	// +optional
	ApprovedAt string `json:"approvedAt,omitempty"`

	// ReimbursedAt records when reimbursement was completed (RFC 3339).
	// +optional
	ReimbursedAt string `json:"reimbursedAt,omitempty"`

	// RejectionReason records the reason when State is rejected.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	RejectionReason string `json:"rejectionReason,omitempty"`
}

// ExpenseReportStatus summarizes the report's line items and policy compliance.
type ExpenseReportStatus struct {
	// ItemCount is the number of line items stored in PostgreSQL.
	// +optional
	ItemCount int32 `json:"itemCount,omitempty"`

	// TotalCents is the integer-cents sum of all line items.
	// +optional
	TotalCents int64 `json:"totalCents,omitempty"`

	// PolicyViolationCount is the count of line items violating the linked policy.
	// +optional
	PolicyViolationCount int32 `json:"policyViolationCount,omitempty"`

	// ReimbursableCents is the integer-cents sum of reimbursable line items.
	// +optional
	ReimbursableCents int64 `json:"reimbursableCents,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describe the current readiness state of the report.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
