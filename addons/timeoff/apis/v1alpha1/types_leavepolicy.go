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

// ConditionReady is True once the add-on has reconciled the resource's status
// for its current spec.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=leavepolicies,scope=Cluster
// +kubebuilder:printcolumn:name="Type",type="string",JSONPath=".spec.leaveType"
// +kubebuilder:printcolumn:name="Annual (h)",type="integer",JSONPath=".spec.annualAccrualHours"
// +kubebuilder:printcolumn:name="Employees",type="integer",JSONPath=".status.employeeCount"
// +kubebuilder:printcolumn:name="Pending",type="integer",JSONPath=".status.pendingCount"
// +kubebuilder:printcolumn:name="Active",type="boolean",JSONPath=".spec.active"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// LeavePolicy defines a workspace's leave policy: accrual limits, carryover
// cap, negative balance allowance, approval workflow, notice requirements, and
// company holidays excluded from working-day deductions. All durations use
// exact integer hours.
type LeavePolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              LeavePolicySpec   `json:"spec,omitempty"`
	Status            LeavePolicyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LeavePolicyList is a list of LeavePolicies.
type LeavePolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LeavePolicy `json:"items"`
}

// LeavePolicySpec describes a leave policy.
type LeavePolicySpec struct {
	// DisplayName is the human-readable policy name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// Slug is the short URL-friendly identifier for this policy.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Slug string `json:"slug"`

	// LeaveType classifies the category of leave.
	// +kubebuilder:validation:Enum=pto;sick;parental;bereavement;unpaid;sabbatical
	LeaveType string `json:"leaveType"`

	// AnnualAccrualHours is the annual accrual allowance in exact integer hours.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=2080
	AnnualAccrualHours int32 `json:"annualAccrualHours"`

	// CarryoverCapHours is the maximum unused hours carried over per year.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=2080
	// +optional
	CarryoverCapHours int32 `json:"carryoverCapHours,omitempty"`

	// MaxNegativeHours is how many hours below zero an employee may borrow.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=400
	// +kubebuilder:default=0
	// +optional
	MaxNegativeHours int32 `json:"maxNegativeHours,omitempty"`

	// RequiresApproval controls whether new requests stay pending until approved
	// or auto-approve immediately.
	// +kubebuilder:default=true
	// +optional
	RequiresApproval bool `json:"requiresApproval"`

	// MinNoticeDays is the minimum number of calendar days notice before start date.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=365
	// +optional
	MinNoticeDays int32 `json:"minNoticeDays,omitempty"`

	// Holidays is a list of company holiday dates (YYYY-MM-DD) excluded from
	// working-day deductions.
	// +kubebuilder:validation:MaxItems=100
	// +optional
	Holidays []string `json:"holidays,omitempty"`

	// Active indicates whether new leave requests may be submitted under this policy.
	// +kubebuilder:default=true
	// +optional
	Active bool `json:"active"`

	// Notes holds policy documentation or eligibility notes.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// LeavePolicyStatus summarizes live metrics for the policy.
type LeavePolicyStatus struct {
	// EmployeeCount is how many EmployeeBalances reference this policy.
	// +optional
	EmployeeCount int32 `json:"employeeCount,omitempty"`
	// PendingCount is how many pending leave requests use this policy.
	// +optional
	PendingCount int32 `json:"pendingCount,omitempty"`
	// ApprovedHoursYTD is total approved leave hours starting in the current calendar year.
	// +optional
	ApprovedHoursYTD int32 `json:"approvedHoursYTD,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
