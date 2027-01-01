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

// ConditionReady is True once the add-on has reconciled the resource's metrics
// from the database for its current spec.
const ConditionReady = "Ready"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=standupteams,scope=Cluster
// +kubebuilder:printcolumn:name="Team",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Members",type="integer",JSONPath=".status.memberCount"
// +kubebuilder:printcolumn:name="Prompts",type="integer",JSONPath=".status.promptCount"
// +kubebuilder:printcolumn:name="Blockers",type="integer",JSONPath=".status.openBlockerCount"
// +kubebuilder:printcolumn:name="ParticipationBps",type="integer",JSONPath=".status.participationBps7d"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// StandupTeam represents an engineering or product team running async check-ins.
type StandupTeam struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              StandupTeamSpec   `json:"spec,omitempty"`
	Status            StandupTeamStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// StandupTeamList is a list of StandupTeams.
type StandupTeamList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []StandupTeam `json:"items"`
}

// TeamMember is a single member participating in a team's async check-ins.
type TeamMember struct {
	// Name is the member's display name.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	Name string `json:"name"`
	// Email uniquely identifies the member inside the team.
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=254
	Email string `json:"email"`
	// Role describes the member's function on the team.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Role string `json:"role,omitempty"`
}

// StandupTeamSpec defines the team roster and check-in schedule.
type StandupTeamSpec struct {
	// DisplayName is the human-friendly name of the team.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`
	// Slug is a short URL-safe identifier for the team. Defaults to metadata.name.
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +optional
	Slug string `json:"slug,omitempty"`
	// Timezone is an IANA timezone name (e.g. America/Los_Angeles, UTC).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:default="UTC"
	// +optional
	Timezone string `json:"timezone,omitempty"`
	// ScheduleDays lists the ISO weekdays when check-ins are expected (1=Mon..7=Sun).
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=7
	// +optional
	ScheduleDays []int32 `json:"scheduleDays,omitempty"`
	// PromptHour is the local hour (0..23) when check-in reminders are expected.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=23
	// +kubebuilder:default=9
	// +optional
	PromptHour int32 `json:"promptHour,omitempty"`
	// Members is the team's roster.
	// +kubebuilder:validation:MaxItems=100
	// +listType=map
	// +listMapKey=email
	// +optional
	Members []TeamMember `json:"members,omitempty"`
	// LeadEmail is the email of the team lead or escalation contact.
	// +kubebuilder:validation:MaxLength=254
	// +optional
	LeadEmail string `json:"leadEmail,omitempty"`
	// Active controls whether the team is currently running check-ins.
	// +kubebuilder:default=true
	// +optional
	Active *bool `json:"active,omitempty"`
	// Notes holds optional team charter or standup norms.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Notes string `json:"notes,omitempty"`
}

// IsActive returns true when spec.active is nil or true.
func (t *StandupTeam) IsActive() bool {
	return t.Spec.Active == nil || *t.Spec.Active
}

// StandupTeamStatus holds reconciled team metrics computed with exact integer math.
type StandupTeamStatus struct {
	// MemberCount is the number of members in the roster.
	// +optional
	MemberCount int32 `json:"memberCount,omitempty"`
	// PromptCount is the number of CheckinPrompts referencing this team.
	// +optional
	PromptCount int32 `json:"promptCount,omitempty"`
	// OpenBlockerCount is the number of open or escalated blockers for this team.
	// +optional
	OpenBlockerCount int32 `json:"openBlockerCount,omitempty"`
	// EntriesToday is the number of check-in entries submitted for today's date in the team timezone.
	// +optional
	EntriesToday int32 `json:"entriesToday,omitempty"`
	// ParticipationBps7d is the 7-day participation rate in basis points (0..10000).
	// +optional
	ParticipationBps7d int64 `json:"participationBps7d,omitempty"`
	// AvgMoodScoreBps is the 7-day average mood in hundredths (100..500; 0 when no entries).
	// +optional
	AvgMoodScoreBps int64 `json:"avgMoodScoreBps,omitempty"`
	// ObservedGeneration is the last spec generation observed by the reconciler.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions records the team's readiness condition.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
