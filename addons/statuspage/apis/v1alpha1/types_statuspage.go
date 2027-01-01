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

// ConditionReady is True once the add-on has reconciled the object's status
// for its current generation.
const ConditionReady = "Ready"

// Component health states.
const (
	ComponentOperational   = "operational"
	ComponentDegraded      = "degraded"
	ComponentPartialOutage = "partial_outage"
	ComponentMajorOutage   = "major_outage"
	ComponentMaintenance   = "maintenance"
)

// Incident impact severities.
const (
	ImpactNone     = "none"
	ImpactMinor    = "minor"
	ImpactMajor    = "major"
	ImpactCritical = "critical"
)

// Incident lifecycle states.
const (
	IncidentInvestigating = "investigating"
	IncidentIdentified    = "identified"
	IncidentMonitoring    = "monitoring"
	IncidentResolved      = "resolved"
)

// Maintenance window lifecycle states.
const (
	MaintenanceScheduled  = "scheduled"
	MaintenanceInProgress = "in_progress"
	MaintenanceCompleted  = "completed"
	MaintenanceCancelled  = "cancelled"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=servicecomponents,scope=Cluster
// +kubebuilder:printcolumn:name="Group",type="string",JSONPath=".spec.group"
// +kubebuilder:printcolumn:name="Status",type="string",JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="Uptime 30d",type="string",JSONPath=".status.uptime30d"
// +kubebuilder:printcolumn:name="Uptime 90d",type="string",JSONPath=".status.uptime90d"
// +kubebuilder:printcolumn:name="Active Incidents",type="integer",JSONPath=".status.activeIncidents"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ServiceComponent represents a monitored service shown on the workspace status
// page. Historical daily uptime rows live in Postgres keyed by component UID.
type ServiceComponent struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ServiceComponentSpec   `json:"spec,omitempty"`
	Status            ServiceComponentStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ServiceComponentList is a list of ServiceComponent objects.
type ServiceComponentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ServiceComponent `json:"items"`
}

// ServiceComponentSpec defines a service component.
type ServiceComponentSpec struct {
	// DisplayName is the human-friendly name shown on the status page.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`
	// Group organizes related components (e.g. Core API, Data Plane, Edge).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=80
	// +kubebuilder:default="Core Services"
	// +optional
	Group string `json:"group,omitempty"`
	// Description explains what this service covers.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	Description string `json:"description,omitempty"`
	// Status is the current operational state of the component.
	// +kubebuilder:validation:Enum=operational;degraded;partial_outage;major_outage;maintenance
	// +kubebuilder:default=operational
	// +optional
	Status string `json:"status,omitempty"`
	// DisplayOrder controls sorting within a group (lower first).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=10000
	// +kubebuilder:default=0
	// +optional
	DisplayOrder int32 `json:"displayOrder,omitempty"`
}

// ServiceComponentStatus reports derived uptime and incident metrics.
type ServiceComponentStatus struct {
	// Uptime30d is the trailing 30-day uptime percentage (e.g. "99.982%").
	// +optional
	Uptime30d string `json:"uptime30d,omitempty"`
	// Uptime90d is the trailing 90-day uptime percentage (e.g. "99.941%").
	// +optional
	Uptime90d string `json:"uptime90d,omitempty"`
	// ActiveIncidents counts unresolved StatusIncidents affecting this component.
	// +optional
	ActiveIncidents int32 `json:"activeIncidents,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=statusincidents,scope=Cluster
// +kubebuilder:printcolumn:name="Impact",type="string",JSONPath=".spec.impact"
// +kubebuilder:printcolumn:name="Status",type="string",JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="Updates",type="integer",JSONPath=".status.updateCount"
// +kubebuilder:printcolumn:name="Duration (m)",type="integer",JSONPath=".status.durationMinutes"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// StatusIncident tracks an operational incident and links to its timeline
// updates stored in Postgres.
type StatusIncident struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              StatusIncidentSpec   `json:"spec,omitempty"`
	Status            StatusIncidentStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// StatusIncidentList is a list of StatusIncident objects.
type StatusIncidentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []StatusIncident `json:"items"`
}

// StatusIncidentSpec defines an incident.
type StatusIncidentSpec struct {
	// Title is a concise summary of the incident.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`
	// Impact classifies customer severity.
	// +kubebuilder:validation:Enum=none;minor;major;critical
	// +kubebuilder:default=minor
	// +optional
	Impact string `json:"impact,omitempty"`
	// Status is the current lifecycle phase.
	// +kubebuilder:validation:Enum=investigating;identified;monitoring;resolved
	// +kubebuilder:default=investigating
	// +optional
	Status string `json:"status,omitempty"`
	// AffectedComponents lists ServiceComponent object names impacted.
	// +optional
	AffectedComponents []string `json:"affectedComponents,omitempty"`
	// StartedAt records when the incident began (RFC 3339).
	// +optional
	StartedAt *metav1.Time `json:"startedAt,omitempty"`
	// ResolvedAt records when the incident was resolved (RFC 3339).
	// +optional
	ResolvedAt *metav1.Time `json:"resolvedAt,omitempty"`
	// PostmortemSummary captures root cause, mitigation, and follow-up actions.
	// +kubebuilder:validation:MaxLength=4000
	// +optional
	PostmortemSummary string `json:"postmortemSummary,omitempty"`
}

// StatusIncidentStatus reports derived timeline and duration statistics.
type StatusIncidentStatus struct {
	// UpdateCount is the number of timeline updates persisted for this incident.
	// +optional
	UpdateCount int32 `json:"updateCount,omitempty"`
	// LastUpdateAt is the timestamp of the most recent timeline update.
	// +optional
	LastUpdateAt *metav1.Time `json:"lastUpdateAt,omitempty"`
	// DurationMinutes is the elapsed/total duration in whole minutes.
	// +optional
	DurationMinutes int32 `json:"durationMinutes,omitempty"`
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=maintenancewindows,scope=Cluster
// +kubebuilder:printcolumn:name="Status",type="string",JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="Start",type="string",JSONPath=".spec.scheduledStart"
// +kubebuilder:printcolumn:name="End",type="string",JSONPath=".spec.scheduledEnd"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// MaintenanceWindow represents a planned maintenance event affecting one or
// more ServiceComponents.
type MaintenanceWindow struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              MaintenanceWindowSpec   `json:"spec,omitempty"`
	Status            MaintenanceWindowStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MaintenanceWindowList is a list of MaintenanceWindow objects.
type MaintenanceWindowList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MaintenanceWindow `json:"items"`
}

// MaintenanceWindowSpec defines a planned maintenance window.
type MaintenanceWindowSpec struct {
	// Title describes the planned work.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`
	// Description provides customer-facing details and expected impact.
	// +kubebuilder:validation:MaxLength=2000
	// +optional
	Description string `json:"description,omitempty"`
	// AffectedComponents lists ServiceComponent object names impacted.
	// +optional
	AffectedComponents []string `json:"affectedComponents,omitempty"`
	// ScheduledStart is when maintenance begins (RFC 3339).
	// +kubebuilder:validation:Format=date-time
	ScheduledStart metav1.Time `json:"scheduledStart"`
	// ScheduledEnd is when maintenance concludes (RFC 3339).
	// +kubebuilder:validation:Format=date-time
	ScheduledEnd metav1.Time `json:"scheduledEnd"`
	// Status tracks the maintenance lifecycle.
	// +kubebuilder:validation:Enum=scheduled;in_progress;completed;cancelled
	// +kubebuilder:default=scheduled
	// +optional
	Status string `json:"status,omitempty"`
}

// MaintenanceWindowStatus reports reconciliation state.
type MaintenanceWindowStatus struct {
	// ObservedGeneration is the last spec generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
