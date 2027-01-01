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
	// ModeMock serves deterministic SaaS billing fixtures with zero credentials.
	ModeMock = "mock"
	// ModeLive calls the real Stripe REST API using the referenced Secret's apiKey.
	ModeLive = "live"

	// ConditionValidated reports whether credentials / fixtures validated cleanly.
	ConditionValidated = "Validated"
	// ConditionReady reports whether the connection is ready for lookups and refunds.
	ConditionReady = "Ready"

	// DefaultMaxRefundCents is the default per-refund approval cap ($500.00).
	DefaultMaxRefundCents int64 = 50000

	// SecretOwnerLabelKey is the label required on Secrets claimed by stripe-ops.
	SecretOwnerLabelKey = "railgrid.ai/owner"
	// SecretOwnerLabelValue is the label value required on Secrets claimed by stripe-ops.
	SecretOwnerLabelValue = "stripe-ops"
	// SecretNamespace is the namespace where workspace Stripe API key Secrets live.
	SecretNamespace = "default"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=stripeconnections,scope=Cluster
// +kubebuilder:printcolumn:name="Display Name",type="string",JSONPath=".spec.displayName"
// +kubebuilder:printcolumn:name="Mode",type="string",JSONPath=".spec.mode"
// +kubebuilder:printcolumn:name="Max Refund (¢)",type="integer",JSONPath=".spec.maxRefundCents"
// +kubebuilder:printcolumn:name="Account",type="string",JSONPath=".status.accountName"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// StripeConnection configures a workspace's connection to Stripe (or deterministic
// mock fixtures) along with its per-refund approval policy cap.
//
// It is cluster-scoped so verbs like lookup-customer can be served on it.
type StripeConnection struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              StripeConnectionSpec   `json:"spec,omitempty"`
	Status            StripeConnectionStatus `json:"status,omitempty"`
}

// EffectiveMode returns the connection mode, defaulting to mock.
func (c *StripeConnection) EffectiveMode() string {
	if c.Spec.Mode == ModeLive {
		return ModeLive
	}
	return ModeMock
}

// EffectiveMaxRefundCents returns the policy cap in cents, defaulting to 50000 ($500.00).
func (c *StripeConnection) EffectiveMaxRefundCents() int64 {
	if c.Spec.MaxRefundCents > 0 {
		return c.Spec.MaxRefundCents
	}
	return DefaultMaxRefundCents
}

// +kubebuilder:object:root=true

// StripeConnectionList is a list of StripeConnections.
type StripeConnectionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []StripeConnection `json:"items"`
}

// StripeConnectionSpec defines the desired state of a StripeConnection.
type StripeConnectionSpec struct {
	// DisplayName is a human-readable label shown in the console.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// Mode selects whether lookups and refunds hit deterministic mock fixtures
	// ("mock") or the live Stripe REST API ("live").
	//
	// +optional
	// +kubebuilder:default=mock
	// +kubebuilder:validation:Enum=mock;live
	Mode string `json:"mode,omitempty"`

	// SecretRef is the name of the Secret in the default namespace holding an
	// apiKey field when mode is "live". The Secret must carry the label
	// railgrid.ai/owner=stripe-ops. Optional in "mock" mode.
	//
	// +optional
	// +kubebuilder:validation:MaxLength=253
	SecretRef string `json:"secretRef,omitempty"`

	// MaxRefundCents is the maximum single refund amount (in cents) permitted
	// through approve-and-issue. Defaults to 50000 ($500.00).
	//
	// +optional
	// +kubebuilder:default=50000
	// +kubebuilder:validation:Minimum=1
	MaxRefundCents int64 `json:"maxRefundCents,omitempty"`
}

// StripeConnectionStatus reports the observed state of a StripeConnection.
type StripeConnectionStatus struct {
	// AccountName is the Stripe account display name (or mock account label).
	// +optional
	AccountName string `json:"accountName,omitempty"`

	// Currency is the account's default lowercase ISO currency code (e.g. "usd").
	// +optional
	Currency string `json:"currency,omitempty"`

	// ObservedGeneration is the generation the status was reconciled for.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report Validated and Ready status for the connection.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
