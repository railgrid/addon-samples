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

// ConditionReady reports whether the reconciler has synced the object's status
// with its spec and relational ledger rows.
const ConditionReady = "Ready"

// InvoiceState is the lifecycle state of an Invoice.
// +kubebuilder:validation:Enum=draft;issued;partially_paid;paid;voided
type InvoiceState string

const (
	InvoiceStateDraft         InvoiceState = "draft"
	InvoiceStateIssued        InvoiceState = "issued"
	InvoiceStatePartiallyPaid InvoiceState = "partially_paid"
	InvoiceStatePaid          InvoiceState = "paid"
	InvoiceStateVoided        InvoiceState = "voided"
)

// CustomerAccountSpec describes a billable customer account.
type CustomerAccountSpec struct {
	// DisplayName is the customer's legal or commercial name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	DisplayName string `json:"displayName"`

	// BillingEmail is the primary accounts payable email address.
	// +kubebuilder:validation:MaxLength=254
	// +optional
	BillingEmail string `json:"billingEmail,omitempty"`

	// CompanyAddress is the multi-line billing address printed on invoices.
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	CompanyAddress string `json:"companyAddress,omitempty"`

	// TaxID is the customer's VAT, EIN, or tax registration identifier.
	// +kubebuilder:validation:MaxLength=100
	// +optional
	TaxID string `json:"taxId,omitempty"`

	// PaymentTermsDays is the default net payment window in calendar days.
	// +kubebuilder:default=30
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=365
	// +optional
	PaymentTermsDays int `json:"paymentTermsDays,omitempty"`

	// Currency is the ISO 4217 3-letter currency code.
	// +kubebuilder:default=USD
	// +kubebuilder:validation:Pattern=`^[A-Z]{3}$`
	// +optional
	Currency string `json:"currency,omitempty"`

	// Notes holds internal billing notes for this account.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// CustomerAccountStatus reports aggregated receivable totals across the
// customer's invoices. All monetary figures use exact integer cents.
type CustomerAccountStatus struct {
	// InvoiceCount is the number of non-voided invoices referencing this account.
	InvoiceCount int `json:"invoiceCount,omitempty"`

	// OpenBalanceCents is the total outstanding balance across issued and
	// partially paid invoices, in integer cents.
	OpenBalanceCents int64 `json:"openBalanceCents,omitempty"`

	// TotalPaidCents is the total amount collected across all invoices for this
	// account, in integer cents.
	TotalPaidCents int64 `json:"totalPaidCents,omitempty"`

	// OverdueCount is the number of currently overdue invoices for this account.
	OverdueCount int `json:"overdueCount,omitempty"`

	// ObservedGeneration is the last spec generation reconciled.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report reconciliation state.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// CustomerAccount represents a billable wholesale customer.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=customeraccounts,scope=Cluster,shortName=custacct
// +kubebuilder:printcolumn:name="Customer",type=string,JSONPath=.spec.displayName
// +kubebuilder:printcolumn:name="Currency",type=string,JSONPath=.spec.currency
// +kubebuilder:printcolumn:name="Terms",type=integer,JSONPath=.spec.paymentTermsDays
// +kubebuilder:printcolumn:name="Invoices",type=integer,JSONPath=.status.invoiceCount
// +kubebuilder:printcolumn:name="Open Cents",type=integer,JSONPath=.status.openBalanceCents
// +kubebuilder:printcolumn:name="Overdue",type=integer,JSONPath=.status.overdueCount
type CustomerAccount struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CustomerAccountSpec   `json:"spec,omitempty"`
	Status CustomerAccountStatus `json:"status,omitempty"`
}

// CustomerAccountList is a list of CustomerAccount objects.
// +kubebuilder:object:root=true
type CustomerAccountList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CustomerAccount `json:"items"`
}

// InvoiceSpec describes an invoice header. Line items and payments are stored
// in PostgreSQL and owned by this Invoice's UID via finalizer cleanup.
type InvoiceSpec struct {
	// InvoiceNumber is the human-readable invoice identifier (e.g. INV-2026-0042).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	InvoiceNumber string `json:"invoiceNumber"`

	// CustomerRef is the metadata.name of the CustomerAccount this invoice bills.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	CustomerRef string `json:"customerRef"`

	// Currency is the ISO 4217 3-letter currency code.
	// +kubebuilder:default=USD
	// +kubebuilder:validation:Pattern=`^[A-Z]{3}$`
	// +optional
	Currency string `json:"currency,omitempty"`

	// State is the lifecycle state of the invoice.
	// +kubebuilder:default=draft
	// +optional
	State InvoiceState `json:"state,omitempty"`

	// TaxRateBps is the tax rate in basis points (e.g. 825 equals 8.25%).
	// +kubebuilder:default=0
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=10000
	// +optional
	TaxRateBps int `json:"taxRateBps,omitempty"`

	// IssuedAt is the issue date in YYYY-MM-DD format.
	// +kubebuilder:validation:Pattern=`^$|^[0-9]{4}-[0-9]{2}-[0-9]{2}$`
	// +optional
	IssuedAt string `json:"issuedAt,omitempty"`

	// DueAt is the payment due date in YYYY-MM-DD format.
	// +kubebuilder:validation:Pattern=`^$|^[0-9]{4}-[0-9]{2}-[0-9]{2}$`
	// +optional
	DueAt string `json:"dueAt,omitempty"`

	// Notes appears on the invoice document footer.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`

	// PaymentInstructions provides wire/ACH/check remittance details.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	PaymentInstructions string `json:"paymentInstructions,omitempty"`

	// VoidReason records why an invoice was voided.
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	VoidReason string `json:"voidReason,omitempty"`
}

// InvoiceStatus reports exact integer-cents totals derived from the invoice's
// line items and payment ledger rows.
type InvoiceStatus struct {
	// LineItemCount is the number of line items attached to this invoice.
	LineItemCount int `json:"lineItemCount,omitempty"`

	// SubtotalCents is the sum of all line item amounts in integer cents.
	SubtotalCents int64 `json:"subtotalCents,omitempty"`

	// TaxCents is the rounded tax amount in integer cents.
	TaxCents int64 `json:"taxCents,omitempty"`

	// TotalCents is SubtotalCents + TaxCents in integer cents.
	TotalCents int64 `json:"totalCents,omitempty"`

	// PaidCents is the sum of recorded payments in integer cents.
	PaidCents int64 `json:"paidCents,omitempty"`

	// BalanceDueCents is max(0, TotalCents - PaidCents) in integer cents.
	BalanceDueCents int64 `json:"balanceDueCents,omitempty"`

	// Overdue is true when the invoice is issued or partially paid, has a
	// positive balance due, and today (UTC) is past DueAt.
	Overdue bool `json:"overdue,omitempty"`

	// DaysPastDue is the number of calendar days past DueAt (0 when not overdue).
	DaysPastDue int `json:"daysPastDue,omitempty"`

	// ObservedGeneration is the last spec generation reconciled.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report reconciliation state.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// Invoice represents a wholesale billing invoice.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=invoices,scope=Cluster,shortName=inv
// +kubebuilder:printcolumn:name="Number",type=string,JSONPath=.spec.invoiceNumber
// +kubebuilder:printcolumn:name="Customer",type=string,JSONPath=.spec.customerRef
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=.spec.state
// +kubebuilder:printcolumn:name="Due",type=string,JSONPath=.spec.dueAt
// +kubebuilder:printcolumn:name="Total Cents",type=integer,JSONPath=.status.totalCents
// +kubebuilder:printcolumn:name="Balance Cents",type=integer,JSONPath=.status.balanceDueCents
// +kubebuilder:printcolumn:name="Overdue",type=boolean,JSONPath=.status.overdue
type Invoice struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   InvoiceSpec   `json:"spec,omitempty"`
	Status InvoiceStatus `json:"status,omitempty"`
}

// InvoiceList is a list of Invoice objects.
// +kubebuilder:object:root=true
type InvoiceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Invoice `json:"items"`
}
