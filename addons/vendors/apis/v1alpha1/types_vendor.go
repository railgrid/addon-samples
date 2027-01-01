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

// ConditionReady is True once the add-on has reconciled the object's status
// and derived database state for its current spec.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=vendors,scope=Cluster
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="Risk",type="string",JSONPath=".spec.riskTier"
// +kubebuilder:printcolumn:name="Score",type="integer",JSONPath=".status.riskScore"
// +kubebuilder:printcolumn:name="Status",type="string",JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="Renewal",type="string",JSONPath=".spec.renewalDate"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Vendor is a SaaS vendor tracked for spend, contract renewals, compliance
// posture (SOC2, DPA, SSO), and security risk scoring.
type Vendor struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              VendorSpec   `json:"spec,omitempty"`
	Status            VendorStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// VendorList is a list of Vendors.
type VendorList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Vendor `json:"items"`
}

// VendorSpec defines a vendor's business, spend, contract, and compliance metadata.
type VendorSpec struct {
	// DisplayName is the human-readable vendor name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`
	// Slug is an optional short identifier for the vendor.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Slug string `json:"slug,omitempty"`
	// Domain is the vendor's primary domain (e.g. "acme.com").
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Domain string `json:"domain,omitempty"`
	// Category classifies the vendor's function.
	// +kubebuilder:validation:Enum=infrastructure;security;data;productivity;finance;devtools;other
	// +kubebuilder:default=other
	// +optional
	Category string `json:"category,omitempty"`
	// OwnerEmail is the internal business owner email.
	// +kubebuilder:validation:MaxLength=160
	// +optional
	OwnerEmail string `json:"ownerEmail,omitempty"`
	// Department owning the vendor relationship and budget.
	// +kubebuilder:validation:MaxLength=80
	// +optional
	Department string `json:"department,omitempty"`
	// Status is the vendor's lifecycle state.
	// +kubebuilder:validation:Enum=active;under_review;deprecated;blocked
	// +kubebuilder:default=under_review
	// +optional
	Status string `json:"status,omitempty"`
	// RiskTier is the inherent risk tier of the vendor.
	// +kubebuilder:validation:Enum=critical;high;medium;low
	// +kubebuilder:default=medium
	// +optional
	RiskTier string `json:"riskTier,omitempty"`
	// DataClassification is the highest sensitivity of data processed by the vendor.
	// +kubebuilder:validation:Enum=restricted;confidential;internal;public
	// +kubebuilder:default=internal
	// +optional
	DataClassification string `json:"dataClassification,omitempty"`
	// AnnualSpendCents is the annual contract spend in integer USD cents.
	// +kubebuilder:validation:Minimum=0
	// +optional
	AnnualSpendCents int64 `json:"annualSpendCents,omitempty"`
	// ContractStartDate is the contract start date (YYYY-MM-DD).
	// +kubebuilder:validation:MaxLength=32
	// +optional
	ContractStartDate string `json:"contractStartDate,omitempty"`
	// RenewalDate is the upcoming contract renewal date (YYYY-MM-DD).
	// +kubebuilder:validation:MaxLength=32
	// +optional
	RenewalDate string `json:"renewalDate,omitempty"`
	// AutoRenew indicates whether the contract renews automatically.
	// +optional
	AutoRenew bool `json:"autoRenew,omitempty"`
	// SOC2ExpiresAt is the expiration date of the vendor's SOC 2 report (YYYY-MM-DD).
	// +kubebuilder:validation:MaxLength=32
	// +optional
	SOC2ExpiresAt string `json:"soc2ExpiresAt,omitempty"`
	// DPASigned indicates whether a Data Processing Agreement is executed.
	// +optional
	DPASigned bool `json:"dpaSigned,omitempty"`
	// DPAExpiresAt is the expiration date of the signed DPA (YYYY-MM-DD).
	// +kubebuilder:validation:MaxLength=32
	// +optional
	DPAExpiresAt string `json:"dpaExpiresAt,omitempty"`
	// SSOEnabled indicates whether SAML/OIDC SSO is enforced for this vendor.
	// +optional
	SSOEnabled bool `json:"ssoEnabled,omitempty"`
	// Subprocessor indicates whether the vendor acts as a customer data subprocessor.
	// +optional
	Subprocessor bool `json:"subprocessor,omitempty"`
	// Notes holds free-form notes about the vendor relationship or security posture.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// VendorStatus holds computed risk scoring, compliance flags, and review rollups.
type VendorStatus struct {
	// RiskScore is a deterministic integer score from 0 (lowest) to 100 (highest).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +optional
	RiskScore int32 `json:"riskScore,omitempty"`
	// ReviewCount is the number of SecurityReview objects referencing this vendor.
	// +optional
	ReviewCount int32 `json:"reviewCount,omitempty"`
	// OpenFindingsCount is the number of open failed control findings across reviews.
	// +optional
	OpenFindingsCount int32 `json:"openFindingsCount,omitempty"`
	// SOC2ExpiringSoon is true when SOC2ExpiresAt is within 45 days.
	// +optional
	SOC2ExpiringSoon bool `json:"soc2ExpiringSoon,omitempty"`
	// SOC2Expired is true when SOC2ExpiresAt is in the past.
	// +optional
	SOC2Expired bool `json:"soc2Expired,omitempty"`
	// RenewalSoon is true when RenewalDate is within 45 days.
	// +optional
	RenewalSoon bool `json:"renewalSoon,omitempty"`
	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
