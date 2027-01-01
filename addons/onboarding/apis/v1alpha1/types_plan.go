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

// ConditionReady is True once the add-on has reconciled the object for its
// current spec.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=onboardingplans,scope=Cluster,shortName=obplan;obplans
// +kubebuilder:printcolumn:name="Kind",type="string",JSONPath=".spec.kind"
// +kubebuilder:printcolumn:name="Tasks",type="integer",JSONPath=".status.taskCount"
// +kubebuilder:printcolumn:name="Active Journeys",type="integer",JSONPath=".status.activeJourneyCount"
// +kubebuilder:printcolumn:name="Avg BPS",type="integer",JSONPath=".status.avgCompletionBps"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// OnboardingPlan is a reusable onboarding playbook template for employees,
// customers, contractors, or partners.
type OnboardingPlan struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              OnboardingPlanSpec   `json:"spec,omitempty"`
	Status            OnboardingPlanStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// OnboardingPlanList is a list of OnboardingPlans.
type OnboardingPlanList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []OnboardingPlan `json:"items"`
}

// OnboardingPlanSpec describes a reusable playbook template.
type OnboardingPlanSpec struct {
	// DisplayName is the human-readable title of the playbook.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`
	// Slug is an optional short identifier for the playbook.
	//
	// +kubebuilder:validation:MaxLength=80
	// +optional
	Slug string `json:"slug,omitempty"`
	// Kind classifies who this playbook onboards.
	//
	// +kubebuilder:validation:Enum=employee;customer;contractor;partner
	// +kubebuilder:default=employee
	// +optional
	Kind string `json:"kind,omitempty"`
	// Department is the owning department or customer segment.
	//
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Department string `json:"department,omitempty"`
	// OwnerEmail is the playbook owner's email address.
	//
	// +kubebuilder:validation:MaxLength=254
	// +optional
	OwnerEmail string `json:"ownerEmail,omitempty"`
	// Description summarizes the playbook's goal and audience.
	//
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`
	// DurationDays is the expected length of the onboarding journey in days.
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=365
	// +kubebuilder:default=30
	// +optional
	DurationDays int32 `json:"durationDays,omitempty"`
	// Active controls whether the playbook is offered for new journeys.
	//
	// +kubebuilder:default=true
	// +optional
	Active bool `json:"active,omitempty"`
	// Tasks is the ordered checklist template materialized into each journey.
	//
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=100
	// +listType=map
	// +listMapKey=id
	Tasks []PlanTask `json:"tasks"`
}

// PlanTask is one template task inside an OnboardingPlan.
type PlanTask struct {
	// ID uniquely identifies this task within the playbook.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9_-]*$`
	ID string `json:"id"`
	// Title is the short action headline.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	Title string `json:"title"`
	// Description explains how to complete the task.
	//
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`
	// Phase groups the task into an onboarding milestone.
	//
	// +kubebuilder:validation:Enum=pre_start;day_1;week_1;day_30;day_90
	// +kubebuilder:default=day_1
	// +optional
	Phase string `json:"phase,omitempty"`
	// OwnerRole names the role responsible for completing this task (e.g.
	// Manager, Buddy, New Hire, IT, HR, CS, Customer).
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	OwnerRole string `json:"ownerRole"`
	// DayOffset is the due date offset in calendar days relative to the
	// journey startDate (-14..180).
	//
	// +kubebuilder:validation:Minimum=-14
	// +kubebuilder:validation:Maximum=180
	// +kubebuilder:default=0
	// +optional
	DayOffset int32 `json:"dayOffset,omitempty"`
	// Required marks tasks that cannot be skipped or left incomplete when
	// completing a journey without an explicit overrideReason.
	//
	// +optional
	Required bool `json:"required,omitempty"`
	// LinkURL is an optional http(s) guide or resource link.
	//
	// +kubebuilder:validation:MaxLength=512
	// +optional
	LinkURL string `json:"linkUrl,omitempty"`
	// ActionHint suggests a Railgrid platform integration action for this task.
	//
	// +kubebuilder:validation:Enum="";worksuite_doc;provision_sandbox;code_pr;schedule_kickoff;crm_sync
	// +optional
	ActionHint string `json:"actionHint,omitempty"`
}

// OnboardingPlanStatus summarizes the playbook and its journeys.
type OnboardingPlanStatus struct {
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// TaskCount is the total number of template tasks in this playbook.
	// +optional
	TaskCount int32 `json:"taskCount,omitempty"`
	// RequiredCount is how many template tasks are marked required.
	// +optional
	RequiredCount int32 `json:"requiredCount,omitempty"`
	// JourneyCount is the total number of journeys referencing this plan.
	// +optional
	JourneyCount int32 `json:"journeyCount,omitempty"`
	// ActiveJourneyCount is the count of active or planned journeys.
	// +optional
	ActiveJourneyCount int32 `json:"activeJourneyCount,omitempty"`
	// AvgCompletionBps is the average journey progress in basis points (0..10000).
	// +optional
	AvgCompletionBps int64 `json:"avgCompletionBps,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
