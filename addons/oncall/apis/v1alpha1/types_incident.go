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
	// Incident lifecycle phases.
	PhaseTriggered    = "Triggered"
	PhaseAcknowledged = "Acknowledged"
	PhaseResolved     = "Resolved"

	// Incident severities.
	SeveritySev1 = "sev1"
	SeveritySev2 = "sev2"
	SeveritySev3 = "sev3"
	SeveritySev4 = "sev4"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=incidents,scope=Cluster
// +kubebuilder:printcolumn:name="Severity",type="string",JSONPath=".spec.severity"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Service",type="string",JSONPath=".spec.service"
// +kubebuilder:printcolumn:name="Connection",type="string",JSONPath=".spec.connectionRef"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Incident represents an on-call incident tracked in a workspace. Its lifecycle
// and metadata live on this object in kcp, while its audit timeline lives in the
// add-on's workspace-scoped Postgres table (incident_timeline) and is cleaned up
// via a finalizer on deletion.
type Incident struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              IncidentSpec   `json:"spec,omitempty"`
	Status            IncidentStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// IncidentList is a list of Incidents.
type IncidentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Incident `json:"items"`
}

// IncidentSpec describes an incident.
type IncidentSpec struct {
	// ConnectionRef names the OnCallConnection associated with this incident.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ConnectionRef string `json:"connectionRef"`

	// ExternalID is the incident identifier in the upstream provider, if any.
	// +kubebuilder:validation:MaxLength=256
	// +optional
	ExternalID string `json:"externalID,omitempty"`

	// Title is a short headline summarizing the incident.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	Title string `json:"title"`

	// Service names the affected service.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Service string `json:"service,omitempty"`

	// Severity classifies the incident impact.
	// +kubebuilder:validation:Enum=sev1;sev2;sev3;sev4
	Severity string `json:"severity"`

	// Summary gives additional context about the incident.
	// +kubebuilder:validation:MaxLength=4096
	// +optional
	Summary string `json:"summary,omitempty"`

	// AffectedEdge optionally names an edges.railgrid.ai KubernetesCluster affected.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	AffectedEdge string `json:"affectedEdge,omitempty"`
}

// IncidentStatus tracks the incident lifecycle, responder metadata, and postmortem draft.
type IncidentStatus struct {
	// Phase is the current lifecycle phase of the incident.
	// +kubebuilder:validation:Enum=Triggered;Acknowledged;Resolved
	// +optional
	Phase string `json:"phase,omitempty"`

	// AcknowledgedBy identifies who acknowledged the incident.
	// +optional
	AcknowledgedBy string `json:"acknowledgedBy,omitempty"`

	// AcknowledgedAt records when the incident was acknowledged.
	// +optional
	AcknowledgedAt *metav1.Time `json:"acknowledgedAt,omitempty"`

	// ResolvedBy identifies who resolved the incident.
	// +optional
	ResolvedBy string `json:"resolvedBy,omitempty"`

	// ResolvedAt records when the incident was resolved.
	// +optional
	ResolvedAt *metav1.Time `json:"resolvedAt,omitempty"`

	// PostmortemDraft holds the latest postmortem draft for the incident.
	// +optional
	PostmortemDraft string `json:"postmortemDraft,omitempty"`

	// LastError records the most recent reconciliation or enrichment issue.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// ObservedGeneration is the metadata generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report Ready status.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
