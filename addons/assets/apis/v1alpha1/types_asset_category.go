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

// ConditionReady is True once the add-on has reconciled the object against
// its Postgres history and workspace assets.
const ConditionReady = "Ready"

// Asset kind constants shared by AssetCategory and Asset.
const (
	AssetKindHardware    = "hardware"
	AssetKindSaaSLicense = "saas_license"
	AssetKindCloudDevice = "cloud_device"
	AssetKindPeripheral  = "peripheral"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=assetcategories,scope=Cluster
// +kubebuilder:printcolumn:name="Kind",type="string",JSONPath=".spec.kind"
// +kubebuilder:printcolumn:name="Assets",type="integer",JSONPath=".status.assetCount"
// +kubebuilder:printcolumn:name="Assigned",type="integer",JSONPath=".status.assignedCount"
// +kubebuilder:printcolumn:name="Depr (mo)",type="integer",JSONPath=".spec.depreciationMonths"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AssetCategory classifies hardware, SaaS licenses, cloud devices, or
// peripherals and defines straight-line depreciation and maintenance intervals.
type AssetCategory struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AssetCategorySpec   `json:"spec,omitempty"`
	Status            AssetCategoryStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AssetCategoryList is a list of AssetCategory objects.
type AssetCategoryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AssetCategory `json:"items"`
}

// AssetCategorySpec defines category policies.
type AssetCategorySpec struct {
	// DisplayName is the human-readable category name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`

	// Kind classifies what assets belong in this category.
	// +kubebuilder:validation:Enum=hardware;saas_license;cloud_device;peripheral
	Kind string `json:"kind"`

	// DepreciationMonths is the straight-line useful life in months (0 disables depreciation).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=120
	// +kubebuilder:default=36
	// +optional
	DepreciationMonths int32 `json:"depreciationMonths,omitempty"`

	// MaintenanceIntervalDays is the recommended days between audits or inspections (0 disables).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1825
	// +kubebuilder:default=0
	// +optional
	MaintenanceIntervalDays int32 `json:"maintenanceIntervalDays,omitempty"`

	// Notes holds policy guidance or procurement notes.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// AssetCategoryStatus holds aggregated inventory totals for the category.
type AssetCategoryStatus struct {
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// AssetCount is the number of non-deleted assets referencing this category.
	// +optional
	AssetCount int32 `json:"assetCount,omitempty"`

	// AssignedCount is the number of assets in this category currently in assigned state.
	// +optional
	AssignedCount int32 `json:"assignedCount,omitempty"`

	// TotalValueCents is the sum of straight-line book values (exact integer cents).
	// +optional
	TotalValueCents int64 `json:"totalValueCents,omitempty"`

	// MonthlyCostCents is the sum of recurring monthly costs (exact integer cents).
	// +optional
	MonthlyCostCents int64 `json:"monthlyCostCents,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
