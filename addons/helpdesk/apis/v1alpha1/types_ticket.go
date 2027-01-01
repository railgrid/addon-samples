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

const (
	TicketPriorityLow    = "low"
	TicketPriorityNormal = "normal"
	TicketPriorityHigh   = "high"
	TicketPriorityUrgent = "urgent"

	TicketStatusOpen     = "open"
	TicketStatusPending  = "pending"
	TicketStatusResolved = "resolved"
	TicketStatusClosed   = "closed"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:printcolumn:name="Queue",type=string,JSONPath=".spec.queueRef"
// +kubebuilder:printcolumn:name="Subject",type=string,JSONPath=".spec.subject"
// +kubebuilder:printcolumn:name="Priority",type=string,JSONPath=".spec.priority"
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="Assignee",type=string,JSONPath=".spec.assignee"
// +kubebuilder:printcolumn:name="Breached",type=boolean,JSONPath=".status.slaBreached"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// Ticket represents a customer support request in a helpdesk workspace.
type Ticket struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TicketSpec   `json:"spec,omitempty"`
	Status TicketStatus `json:"status,omitempty"`
}

// TicketSpec defines the desired state of Ticket.
type TicketSpec struct {
	// QueueRef names the SupportQueue governing SLA targets and default routing.
	// +kubebuilder:validation:MinLength=1
	QueueRef string `json:"queueRef"`

	// Subject is the short summary line of the support ticket.
	// +kubebuilder:validation:MinLength=1
	Subject string `json:"subject"`

	// Description is the initial customer problem description.
	Description string `json:"description,omitempty"`

	// RequesterEmail is the customer email address.
	// +kubebuilder:validation:MinLength=1
	RequesterEmail string `json:"requesterEmail"`

	// RequesterName is the customer display name.
	RequesterName string `json:"requesterName,omitempty"`

	// Priority is the urgency level of the ticket.
	// +kubebuilder:validation:Enum=low;normal;high;urgent
	// +kubebuilder:default=normal
	Priority string `json:"priority,omitempty"`

	// Status is the current workflow state of the ticket.
	// +kubebuilder:validation:Enum=open;pending;resolved;closed
	// +kubebuilder:default=open
	Status string `json:"status,omitempty"`

	// Assignee is the support agent handling the ticket.
	Assignee string `json:"assignee,omitempty"`

	// Tags are categorization labels applied to the ticket.
	Tags []string `json:"tags,omitempty"`

	// CSATRating is the optional 1..5 customer satisfaction score.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=5
	CSATRating *int `json:"csatRating,omitempty"`

	// CSATComment is optional customer feedback accompanying the rating.
	CSATComment string `json:"csatComment,omitempty"`
}

// TicketStatus defines the observed state of Ticket.
type TicketStatus struct {
	FirstResponseAt    *metav1.Time       `json:"firstResponseAt,omitempty"`
	ResolvedAt         *metav1.Time       `json:"resolvedAt,omitempty"`
	FirstResponseDueAt *metav1.Time       `json:"firstResponseDueAt,omitempty"`
	ResolutionDueAt    *metav1.Time       `json:"resolutionDueAt,omitempty"`
	SLABreached        bool               `json:"slaBreached,omitempty"`
	MessageCount       int                `json:"messageCount,omitempty"`
	LastMessageAt      *metav1.Time       `json:"lastMessageAt,omitempty"`
	ObservedGeneration int64              `json:"observedGeneration,omitempty"`
	Conditions         []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true

// TicketList contains a list of Ticket.
type TicketList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Ticket `json:"items"`
}
