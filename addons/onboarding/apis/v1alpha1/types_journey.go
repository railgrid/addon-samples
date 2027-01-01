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
// +kubebuilder:resource:path=onboardingjourneys,scope=Cluster,shortName=objourney;objourneys
// +kubebuilder:printcolumn:name="Subject",type="string",JSONPath=".spec.subjectName"
// +kubebuilder:printcolumn:name="Kind",type="string",JSONPath=".spec.kind"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Progress BPS",type="integer",JSONPath=".status.progressBps"
// +kubebuilder:printcolumn:name="Overdue",type="integer",JSONPath=".status.overdueTasks"
// +kubebuilder:printcolumn:name="Start",type="string",JSONPath=".spec.startDate"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// OnboardingJourney tracks an individual hire, customer organization,
// contractor, or partner moving through an OnboardingPlan.
type OnboardingJourney struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              OnboardingJourneySpec   `json:"spec,omitempty"`
	Status            OnboardingJourneyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// OnboardingJourneyList is a list of OnboardingJourneys.
type OnboardingJourneyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []OnboardingJourney `json:"items"`
}

// OnboardingJourneySpec describes one onboarding journey instance.
type OnboardingJourneySpec struct {
	// PlanRef names the OnboardingPlan template this journey started from.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	PlanRef string `json:"planRef"`
	// SubjectName is the person or customer organization being onboarded.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	SubjectName string `json:"subjectName"`
	// SubjectEmail is the primary email address for the subject.
	//
	// +kubebuilder:validation:MaxLength=254
	// +optional
	SubjectEmail string `json:"subjectEmail,omitempty"`
	// Kind classifies the subject being onboarded.
	//
	// +kubebuilder:validation:Enum=employee;customer;contractor;partner
	// +kubebuilder:default=employee
	// +optional
	Kind string `json:"kind,omitempty"`
	// Department is the team, department, or customer segment.
	//
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Department string `json:"department,omitempty"`
	// ManagerEmail is the manager or account owner email address.
	//
	// +kubebuilder:validation:MaxLength=254
	// +optional
	ManagerEmail string `json:"managerEmail,omitempty"`
	// BuddyEmail is the onboarding buddy or implementation engineer email.
	//
	// +kubebuilder:validation:MaxLength=254
	// +optional
	BuddyEmail string `json:"buddyEmail,omitempty"`
	// StartDate is the UTC calendar start date (YYYY-MM-DD).
	//
	// +kubebuilder:validation:Pattern=`^\d{4}-\d{2}-\d{2}$`
	StartDate string `json:"startDate"`
	// TargetDate is the expected completion UTC date (YYYY-MM-DD).
	//
	// +kubebuilder:validation:Pattern=`^$|^\d{4}-\d{2}-\d{2}$`
	// +optional
	TargetDate string `json:"targetDate,omitempty"`
	// State is the lifecycle state of the journey.
	//
	// +kubebuilder:validation:Enum=planned;active;completed;paused;cancelled
	// +kubebuilder:default=active
	// +optional
	State string `json:"state,omitempty"`
	// Notes holds optional onboarding context or handoff notes.
	//
	// +kubebuilder:validation:MaxLength=2048
	// +optional
	Notes string `json:"notes,omitempty"`
	// WelcomeDocRef names the linked Worksuite Document created for this journey.
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	WelcomeDocRef string `json:"welcomeDocRef,omitempty"`
	// SandboxInstanceRef names the linked Infrastructure Instance provisioned for this journey.
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SandboxInstanceRef string `json:"sandboxInstanceRef,omitempty"`
	// SandboxTemplateRef names the Infrastructure Template used for the provisioned sandbox.
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SandboxTemplateRef string `json:"sandboxTemplateRef,omitempty"`
	// RepositoryRef names an optional Code repository tracked for first PR progress.
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	RepositoryRef string `json:"repositoryRef,omitempty"`
	// CRMAccountRef names an optional CRM Account linked to a customer journey.
	//
	// +kubebuilder:validation:MaxLength=253
	// +optional
	CRMAccountRef string `json:"crmAccountRef,omitempty"`
}

// OnboardingJourneyStatus summarizes materialized task progress in Postgres.
type OnboardingJourneyStatus struct {
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// TotalTasks is the total number of materialized checklist tasks.
	// +optional
	TotalTasks int32 `json:"totalTasks,omitempty"`
	// CompletedTasks is how many tasks are completed.
	// +optional
	CompletedTasks int32 `json:"completedTasks,omitempty"`
	// SkippedTasks is how many tasks were explicitly skipped.
	// +optional
	SkippedTasks int32 `json:"skippedTasks,omitempty"`
	// PendingTasks is how many tasks are pending or in progress.
	// +optional
	PendingTasks int32 `json:"pendingTasks,omitempty"`
	// OverdueTasks is how many non-terminal tasks are past their due date.
	// +optional
	OverdueTasks int32 `json:"overdueTasks,omitempty"`
	// RequiredRemaining is how many required tasks are not completed or skipped.
	// +optional
	RequiredRemaining int32 `json:"requiredRemaining,omitempty"`
	// ProgressBps is (completedTasks + skippedTasks) * 10000 / totalTasks.
	// +optional
	ProgressBps int64 `json:"progressBps,omitempty"`
	// Health is the derived journey health: on_track, at_risk, or blocked.
	// +optional
	Health string `json:"health,omitempty"`
	// WelcomeDocRef mirrors the linked Worksuite Document name.
	// +optional
	WelcomeDocRef string `json:"welcomeDocRef,omitempty"`
	// SandboxInstanceRef mirrors the provisioned Infrastructure Instance name.
	// +optional
	SandboxInstanceRef string `json:"sandboxInstanceRef,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
