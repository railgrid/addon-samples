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

// ConditionReady is True when the WebhookEndpoint is properly configured and
// ready to verify and record deliveries.
const ConditionReady = "Ready"

// Supported signature verification algorithms.
const (
	SignatureAlgorithmHMACSHA256 = "hmac-sha256"
	SignatureAlgorithmNone       = "none"
	DefaultSignatureHeader       = "X-Signature-256"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=webhookendpoints,scope=Cluster
// +kubebuilder:printcolumn:name="Source",type="string",JSONPath=".spec.source"
// +kubebuilder:printcolumn:name="Algorithm",type="string",JSONPath=".spec.signatureAlgorithm"
// +kubebuilder:printcolumn:name="Total",type="integer",JSONPath=".status.totalDeliveries"
// +kubebuilder:printcolumn:name="Verified",type="integer",JSONPath=".status.verifiedDeliveries"
// +kubebuilder:printcolumn:name="Rejected",type="integer",JSONPath=".status.rejectedDeliveries"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// WebhookEndpoint defines a webhook ingestion target whose deliveries are
// signature-verified, filtered, stored in Postgres, and inspectable or
// replayable through the add-on's verbs, backend endpoints, MCP tools, and UI.
type WebhookEndpoint struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              WebhookEndpointSpec   `json:"spec,omitempty"`
	Status            WebhookEndpointStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// WebhookEndpointList is a list of WebhookEndpoints.
type WebhookEndpointList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []WebhookEndpoint `json:"items"`
}

// WebhookEndpointSpec configures how deliveries for an endpoint are verified,
// filtered, and annotated for routing.
type WebhookEndpointSpec struct {
	// DisplayName is a human-friendly name shown in the console.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	DisplayName string `json:"displayName,omitempty"`
	// Source is a freeform label describing the sender (e.g. stripe, github, shopify, custom).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Source string `json:"source"`
	// SignatureHeader is the HTTP header carrying the sender's signature.
	// +kubebuilder:validation:MaxLength=128
	// +kubebuilder:default="X-Signature-256"
	// +optional
	SignatureHeader string `json:"signatureHeader,omitempty"`
	// SignatureAlgorithm controls signature verification (hmac-sha256 or none).
	// +kubebuilder:validation:Enum=hmac-sha256;none
	// +kubebuilder:default="hmac-sha256"
	// +optional
	SignatureAlgorithm string `json:"signatureAlgorithm,omitempty"`
	// SecretRef names a Secret in the default namespace labeled
	// railgrid.ai/owner=webhook-router containing the HMAC signing secret.
	// Optional when signatureAlgorithm is none.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	SecretRef string `json:"secretRef,omitempty"`
	// EventFilter lists allowed event types (exact or trailing * wildcard, e.g. invoice.*).
	// Empty means all event types are accepted.
	// +optional
	EventFilter []string `json:"eventFilter,omitempty"`
	// TargetNote describes where matching events are routed or gives hints to an assistant.
	// +kubebuilder:validation:MaxLength=512
	// +optional
	TargetNote string `json:"targetNote,omitempty"`
	// Enabled controls whether incoming deliveries are accepted. Defaults to true.
	// +kubebuilder:default=true
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
}

// IsEnabled returns whether the endpoint accepts deliveries (true when unset).
func (s WebhookEndpointSpec) IsEnabled() bool {
	return s.Enabled == nil || *s.Enabled
}

// EffectiveAlgorithm returns the configured signature algorithm, defaulting to hmac-sha256.
func (s WebhookEndpointSpec) EffectiveAlgorithm() string {
	if s.SignatureAlgorithm == "" {
		return SignatureAlgorithmHMACSHA256
	}
	return s.SignatureAlgorithm
}

// EffectiveSignatureHeader returns the configured signature header, defaulting to X-Signature-256.
func (s WebhookEndpointSpec) EffectiveSignatureHeader() string {
	if s.SignatureHeader == "" {
		return DefaultSignatureHeader
	}
	return s.SignatureHeader
}

// WebhookEndpointStatus reports delivery counters and readiness for a WebhookEndpoint.
type WebhookEndpointStatus struct {
	// TotalDeliveries counts all deliveries processed for this endpoint.
	// +optional
	TotalDeliveries int64 `json:"totalDeliveries,omitempty"`
	// VerifiedDeliveries counts deliveries that passed verification.
	// +optional
	VerifiedDeliveries int64 `json:"verifiedDeliveries,omitempty"`
	// RejectedDeliveries counts deliveries that failed verification or were rejected.
	// +optional
	RejectedDeliveries int64 `json:"rejectedDeliveries,omitempty"`
	// LastDeliveryAt is the timestamp of the most recent delivery.
	// +optional
	LastDeliveryAt *metav1.Time `json:"lastDeliveryAt,omitempty"`
	// LastError records the most recent verification or delivery error message.
	// +optional
	LastError string `json:"lastError,omitempty"`
	// ObservedGeneration is the last metadata.generation reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
