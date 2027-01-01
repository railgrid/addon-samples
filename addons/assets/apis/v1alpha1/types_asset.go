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

// Asset lifecycle states.
const (
	AssetStateInStock     = "in_stock"
	AssetStateAssigned    = "assigned"
	AssetStateMaintenance = "maintenance"
	AssetStateRetired     = "retired"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=assets,scope=Cluster
// +kubebuilder:printcolumn:name="Tag",type="string",JSONPath=".spec.assetTag"
// +kubebuilder:printcolumn:name="Type",type="string",JSONPath=".spec.assetType"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Seats",type="integer",JSONPath=".status.seatsUsed"
// +kubebuilder:printcolumn:name="Book Cents",type="integer",JSONPath=".status.bookValueCents"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Asset represents a tracked hardware item, SaaS license pool, cloud device,
// or peripheral in the workspace inventory.
type Asset struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AssetSpec   `json:"spec,omitempty"`
	Status            AssetStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AssetList is a list of Asset objects.
type AssetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Asset `json:"items"`
}

// AssetSpec describes the tracked asset.
type AssetSpec struct {
	// AssetTag is the unique inventory label (e.g. AST-2026-0042).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	AssetTag string `json:"assetTag"`

	// DisplayName is the human-readable item name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	DisplayName string `json:"displayName"`

	// CategoryRef names an AssetCategory in the same workspace.
	// +kubebuilder:validation:MaxLength=63
	// +optional
	CategoryRef string `json:"categoryRef,omitempty"`

	// AssetType classifies this item.
	// +kubebuilder:validation:Enum=hardware;saas_license;cloud_device;peripheral
	AssetType string `json:"assetType"`

	// State is the lifecycle state of the asset.
	// +kubebuilder:validation:Enum=in_stock;assigned;maintenance;retired
	// +kubebuilder:default=in_stock
	// +optional
	State string `json:"state,omitempty"`

	// SerialNumber is the manufacturer serial number or contract reference.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	SerialNumber string `json:"serialNumber,omitempty"`

	// Vendor is the manufacturer or SaaS provider.
	// +kubebuilder:validation:MaxLength=120
	// +optional
	Vendor string `json:"vendor,omitempty"`

	// Location is the physical office, stockroom, or cloud region.
	// +kubebuilder:validation:MaxLength=160
	// +optional
	Location string `json:"location,omitempty"`

	// PurchaseDate is an ISO date (YYYY-MM-DD) or RFC 3339 timestamp.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	PurchaseDate string `json:"purchaseDate,omitempty"`

	// WarrantyExpiresAt is an ISO date (YYYY-MM-DD) or RFC 3339 timestamp for
	// warranty end or SaaS renewal date.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	WarrantyExpiresAt string `json:"warrantyExpiresAt,omitempty"`

	// PurchasePriceCents is the acquisition cost in exact integer cents.
	// +kubebuilder:validation:Minimum=0
	// +optional
	PurchasePriceCents int64 `json:"purchasePriceCents,omitempty"`

	// MonthlyCostCents is the recurring monthly cost (for SaaS licenses or leases)
	// in exact integer cents.
	// +kubebuilder:validation:Minimum=0
	// +optional
	MonthlyCostCents int64 `json:"monthlyCostCents,omitempty"`

	// TotalSeats is the maximum concurrent assignments/seats (default 1).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100000
	// +kubebuilder:default=1
	// +optional
	TotalSeats int32 `json:"totalSeats,omitempty"`

	// AssignedTo summarizes the current assignee email or name.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	AssignedTo string `json:"assignedTo,omitempty"`

	// Notes holds free-form inventory or contract notes.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// AssetStatus holds reconciled counts, warranty flags, and book value.
type AssetStatus struct {
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// SeatsUsed is the total seat_count of active assignments in Postgres.
	// +optional
	SeatsUsed int32 `json:"seatsUsed,omitempty"`

	// AssignmentCount is the total historical + active assignment records.
	// +optional
	AssignmentCount int32 `json:"assignmentCount,omitempty"`

	// MaintenanceCount is the total maintenance/renewal log entries.
	// +optional
	MaintenanceCount int32 `json:"maintenanceCount,omitempty"`

	// WarrantyExpiringSoon is true when warranty/renewal is 0..30 days away.
	// +optional
	WarrantyExpiringSoon bool `json:"warrantyExpiringSoon,omitempty"`

	// WarrantyExpired is true when warranty/renewal date has passed.
	// +optional
	WarrantyExpired bool `json:"warrantyExpired,omitempty"`

	// BookValueCents is the straight-line depreciated book value in exact integer cents.
	// +optional
	BookValueCents int64 `json:"bookValueCents,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
