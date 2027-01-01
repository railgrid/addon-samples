/*
Copyright 2026 The Railgrid Contributors.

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
	// ConditionReady is True once the add-on has reconciled the object against
	// its live state and tamper-evident Postgres audit chain.
	ConditionReady = "Ready"

	// FinalizerAudit holds an Agreement until its signatures and audit events
	// are purged from PostgreSQL.
	FinalizerAudit = "contracts.samples.railgrid.ai/audit"

	StateDraft           = "draft"
	StateSent            = "sent"
	StatePartiallySigned = "partially_signed"
	StateSigned          = "signed"
	StateExpired         = "expired"
	StateVoided          = "voided"

	RenewalRiskNone     = "none"
	RenewalRiskUpcoming = "upcoming"
	RenewalRiskUrgent   = "urgent"
	RenewalRiskExpired  = "expired"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=contracttemplates,scope=Cluster,shortName=ctpl
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="Agreements",type="integer",JSONPath=".status.agreementCount"
// +kubebuilder:printcolumn:name="Active",type="integer",JSONPath=".status.activeCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ContractTemplate is a reusable agreement blueprint (MSA, NDA, SOW, DPA,
// Employment, or Vendor) stored as a cluster-scoped KRM resource.
type ContractTemplate struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ContractTemplateSpec   `json:"spec,omitempty"`
	Status            ContractTemplateStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ContractTemplateList is a list of ContractTemplate objects.
type ContractTemplateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ContractTemplate `json:"items"`
}

// ContractTemplateSpec describes a reusable contract template.
type ContractTemplateSpec struct {
	// DisplayName is the human-readable template title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	DisplayName string `json:"displayName"`
	// Category classifies the contract type.
	// +kubebuilder:validation:Enum=MSA;NDA;SOW;DPA;Employment;Vendor
	// +kubebuilder:default=MSA
	Category string `json:"category"`
	// BodyMarkdown is the template Markdown body with optional placeholders.
	// +kubebuilder:validation:MaxLength=65536
	// +optional
	BodyMarkdown string `json:"bodyMarkdown,omitempty"`
	// RequiredRoles lists the signer roles typically required to execute agreements
	// created from this template.
	// +optional
	RequiredRoles []string `json:"requiredRoles,omitempty"`
	// DefaultTermMonths is the default contract duration in months.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=120
	// +kubebuilder:default=12
	// +optional
	DefaultTermMonths int32 `json:"defaultTermMonths,omitempty"`
	// AutoRenewDefault sets the default auto-renewal posture for new agreements.
	// +optional
	AutoRenewDefault bool `json:"autoRenewDefault,omitempty"`
	// Tags holds optional categorization labels.
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// ContractTemplateStatus aggregates usage of the template across the workspace.
type ContractTemplateStatus struct {
	// AgreementCount is the total number of agreements referencing this template.
	// +optional
	AgreementCount int32 `json:"agreementCount,omitempty"`
	// ActiveCount is the number of sent, partially_signed, or signed agreements.
	// +optional
	ActiveCount int32 `json:"activeCount,omitempty"`
	// ObservedGeneration is the last reconciled metadata generation.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=agreements,scope=Cluster,shortName=agr
// +kubebuilder:printcolumn:name="Counterparty",type="string",JSONPath=".spec.counterparty"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="Renewal",type="string",JSONPath=".status.renewalRisk"
// +kubebuilder:printcolumn:name="Chain",type="boolean",JSONPath=".status.chainValid"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Agreement represents a legal contract tracked from draft through signature
// execution, cryptographic SHA-256 chain verification, and renewal.
type Agreement struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AgreementSpec   `json:"spec,omitempty"`
	Status            AgreementStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgreementList is a list of Agreement objects.
type AgreementList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Agreement `json:"items"`
}

// SignerSpec identifies a required signatory on an Agreement.
type SignerSpec struct {
	// Name is the signer's full name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	Name string `json:"name"`
	// Email is the signer's email address (unique per agreement).
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=254
	Email string `json:"email"`
	// Role describes the signer's capacity (e.g. Customer, Legal, Vendor, CFO).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=80
	Role string `json:"role"`
}

// AgreementSpec describes a contract agreement and its signature/renewal terms.
type AgreementSpec struct {
	// Title is the agreement title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`
	// TemplateRef optionally names the ContractTemplate used to create this agreement.
	// +optional
	TemplateRef string `json:"templateRef,omitempty"`
	// Counterparty is the external company or individual name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Counterparty string `json:"counterparty"`
	// CounterpartyEmail is the primary counterparty contact email.
	// +optional
	CounterpartyEmail string `json:"counterpartyEmail,omitempty"`
	// Owner is the internal deal/contract owner.
	// +optional
	Owner string `json:"owner,omitempty"`
	// Category classifies the agreement.
	// +kubebuilder:validation:Enum=MSA;NDA;SOW;DPA;Employment;Vendor
	// +kubebuilder:default=MSA
	// +optional
	Category string `json:"category,omitempty"`
	// ValueCents is the total contract value in minor currency units (cents).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:default=0
	// +optional
	ValueCents int64 `json:"valueCents,omitempty"`
	// Currency is the ISO 4217 currency code (e.g. USD, EUR, GBP).
	// +kubebuilder:validation:MaxLength=8
	// +kubebuilder:default=USD
	// +optional
	Currency string `json:"currency,omitempty"`
	// State tracks the lifecycle stage.
	// +kubebuilder:validation:Enum=draft;sent;partially_signed;signed;expired;voided
	// +kubebuilder:default=draft
	// +optional
	State string `json:"state,omitempty"`
	// BodyMarkdown is the full contract body rendered in Markdown.
	// +kubebuilder:validation:MaxLength=65536
	// +optional
	BodyMarkdown string `json:"bodyMarkdown,omitempty"`
	// Signers lists the signatories required to execute this agreement.
	// +optional
	// +listType=map
	// +listMapKey=email
	Signers []SignerSpec `json:"signers,omitempty"`
	// EffectiveDate is when the agreement takes effect (YYYY-MM-DD or RFC 3339).
	// +optional
	EffectiveDate string `json:"effectiveDate,omitempty"`
	// ExpiresAt is when the current term expires (YYYY-MM-DD or RFC 3339).
	// +optional
	ExpiresAt string `json:"expiresAt,omitempty"`
	// AutoRenew indicates whether the contract renews automatically.
	// +optional
	AutoRenew bool `json:"autoRenew,omitempty"`
	// RenewalNoticeDays is the opt-out notice window before expiration.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=365
	// +kubebuilder:default=60
	// +optional
	RenewalNoticeDays int32 `json:"renewalNoticeDays,omitempty"`
	// DocumentSHA256 is the canonical SHA-256 hex digest of the contract content.
	// +optional
	DocumentSHA256 string `json:"documentSHA256,omitempty"`
}

// AgreementStatus reports live signature, hash-chain, and renewal state.
type AgreementStatus struct {
	// SignerCount is the number of required signers.
	// +optional
	SignerCount int32 `json:"signerCount,omitempty"`
	// SignedCount is the number of recorded signatures in PostgreSQL.
	// +optional
	SignedCount int32 `json:"signedCount,omitempty"`
	// ChainValid reports whether the agreement's SHA-256 signature chain verified cleanly.
	ChainValid bool `json:"chainValid"`
	// ChainHeadHash is the latest entry hash in the chain, or GENESIS when unsigned.
	// +optional
	ChainHeadHash string `json:"chainHeadHash,omitempty"`
	// DaysUntilExpiry is the integer number of days until expiresAt (negative if expired).
	// +optional
	DaysUntilExpiry int32 `json:"daysUntilExpiry,omitempty"`
	// RenewalRisk classifies near-term expiration risk (none|upcoming|urgent|expired).
	// +optional
	RenewalRisk string `json:"renewalRisk,omitempty"`
	// ObservedGeneration is the last reconciled metadata generation.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
