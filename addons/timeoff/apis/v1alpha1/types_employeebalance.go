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

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=employeebalances,scope=Cluster
// +kubebuilder:printcolumn:name="Employee",type="string",JSONPath=".spec.employeeName"
// +kubebuilder:printcolumn:name="Department",type="string",JSONPath=".spec.department"
// +kubebuilder:printcolumn:name="Policy",type="string",JSONPath=".spec.policyRef"
// +kubebuilder:printcolumn:name="Available (h)",type="integer",JSONPath=".status.availableHours"
// +kubebuilder:printcolumn:name="Pending",type="integer",JSONPath=".status.pendingRequestCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// EmployeeBalance tracks one employee's leave policy binding, starting and
// accrued hours, and live derived balance status computed from leave_requests
// and leave_ledger. All durations use exact integer hours.
type EmployeeBalance struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              EmployeeBalanceSpec   `json:"spec,omitempty"`
	Status            EmployeeBalanceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EmployeeBalanceList is a list of EmployeeBalances.
type EmployeeBalanceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []EmployeeBalance `json:"items"`
}

// EmployeeBalanceSpec describes an employee's leave policy assignment and base hours.
type EmployeeBalanceSpec struct {
	// EmployeeName is the employee's full display name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	EmployeeName string `json:"employeeName"`

	// EmployeeEmail is the employee's work email address.
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=254
	EmployeeEmail string `json:"employeeEmail"`

	// Department groups employees for team OOO coverage conflict detection.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Department string `json:"department"`

	// ManagerEmail is the approving manager's email address.
	// +kubebuilder:validation:MaxLength=254
	// +optional
	ManagerEmail string `json:"managerEmail,omitempty"`

	// PolicyRef is the metadata.name of the LeavePolicy governing this balance.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	PolicyRef string `json:"policyRef"`

	// StartingHours is the opening balance in exact integer hours.
	// +kubebuilder:validation:Minimum=-400
	// +kubebuilder:validation:Maximum=2080
	StartingHours int32 `json:"startingHours"`

	// AccruedHours is the accrued allowance so far in exact integer hours.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=2080
	AccruedHours int32 `json:"accruedHours"`

	// Notes holds optional HR or balance notes.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// EmployeeBalanceStatus holds the derived integer-hour balance summary.
type EmployeeBalanceStatus struct {
	// UsedHours is total hours across approved leave requests.
	// +optional
	UsedHours int32 `json:"usedHours,omitempty"`
	// PendingHours is total hours across pending leave requests.
	// +optional
	PendingHours int32 `json:"pendingHours,omitempty"`
	// AdjustedHours is the net sum of adjustment, accrual, and carryover ledger rows.
	// +optional
	AdjustedHours int32 `json:"adjustedHours,omitempty"`
	// AvailableHours equals starting + accrued + adjusted - used - pending.
	// +optional
	AvailableHours int32 `json:"availableHours,omitempty"`
	// PendingRequestCount is the count of pending requests for this employee.
	// +optional
	PendingRequestCount int32 `json:"pendingRequestCount,omitempty"`
	// UpcomingRequestCount is the count of approved requests ending on or after today.
	// +optional
	UpcomingRequestCount int32 `json:"upcomingRequestCount,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
