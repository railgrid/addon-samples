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
	// ConditionCertValid is True when the endpoint returned a reachable, non-expired certificate.
	ConditionCertValid = "CertValid"
	// ConditionReady is True when the endpoint's certificate is healthy and above warning thresholds.
	ConditionReady = "Ready"
)

// ProbeMode selects whether an endpoint is probed over the network or simulated deterministically.
// +kubebuilder:validation:Enum=live;mock
type ProbeMode string

const (
	ProbeModeLive ProbeMode = "live"
	ProbeModeMock ProbeMode = "mock"
)

// EndpointHealth summarizes the certificate and reachability status of a WatchedEndpoint.
// +kubebuilder:validation:Enum=Healthy;Warning;Critical;Unreachable
type EndpointHealth string

const (
	HealthHealthy     EndpointHealth = "Healthy"
	HealthWarning     EndpointHealth = "Warning"
	HealthCritical    EndpointHealth = "Critical"
	HealthUnreachable EndpointHealth = "Unreachable"
)

const (
	DefaultPort                 = 443
	DefaultWarnDaysBeforeExpiry = 30
	DefaultCriticalDaysExpiry   = 7
	DefaultCheckIntervalMinutes = 60
	MinCheckIntervalMinutes     = 5
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=watchedendpoints,scope=Cluster
// +kubebuilder:printcolumn:name="Host",type="string",JSONPath=".spec.host"
// +kubebuilder:printcolumn:name="Port",type="integer",JSONPath=".spec.port"
// +kubebuilder:printcolumn:name="Health",type="string",JSONPath=".status.health"
// +kubebuilder:printcolumn:name="Days",type="integer",JSONPath=".status.daysRemaining"
// +kubebuilder:printcolumn:name="Mode",type="string",JSONPath=".spec.probeMode"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// WatchedEndpoint tracks a TLS endpoint and monitors its certificate expiration,
// chain validity, DNS resolution, and optional HTTP status.
//
// It is cluster-scoped so verbs (check-now, inspect-chain) can be served on each object.
type WatchedEndpoint struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              WatchedEndpointSpec   `json:"spec,omitempty"`
	Status            WatchedEndpointStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// WatchedEndpointList is a list of WatchedEndpoint objects.
type WatchedEndpointList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []WatchedEndpoint `json:"items"`
}

// WatchedEndpointSpec configures what TLS endpoint to probe and the expiry thresholds.
type WatchedEndpointSpec struct {
	// DisplayName is an optional human-friendly label for the endpoint.
	// +optional
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName,omitempty"`

	// Host is the DNS hostname or IP address to connect to.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Host string `json:"host"`

	// Port is the TCP port for the TLS handshake.
	// +optional
	// +kubebuilder:default=443
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Port int `json:"port,omitempty"`

	// Path is an optional HTTP GET path checked over TLS after certificate inspection.
	// +optional
	// +kubebuilder:validation:MaxLength=512
	Path string `json:"path,omitempty"`

	// ProbeMode selects live network probing ("live") or deterministic demo data ("mock").
	// +optional
	// +kubebuilder:default=live
	ProbeMode ProbeMode `json:"probeMode,omitempty"`

	// WarnDaysBeforeExpiry marks the certificate Warning when days remaining are at or below this value.
	// +optional
	// +kubebuilder:default=30
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=365
	WarnDaysBeforeExpiry int `json:"warnDaysBeforeExpiry,omitempty"`

	// CriticalDaysBeforeExpiry marks the certificate Critical when days remaining are at or below this value.
	// +optional
	// +kubebuilder:default=7
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=365
	CriticalDaysBeforeExpiry int `json:"criticalDaysBeforeExpiry,omitempty"`

	// CheckIntervalMinutes controls how often the reconciler re-probes the endpoint.
	// +optional
	// +kubebuilder:default=60
	// +kubebuilder:validation:Minimum=5
	// +kubebuilder:validation:Maximum=10080
	CheckIntervalMinutes int `json:"checkIntervalMinutes,omitempty"`

	// Tags are optional labels for grouping or filtering endpoints.
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// WatchedEndpointStatus records the latest probe result and conditions for a WatchedEndpoint.
type WatchedEndpointStatus struct {
	// Health is the classified endpoint state (Healthy, Warning, Critical, Unreachable).
	// +optional
	Health EndpointHealth `json:"health,omitempty"`

	// Subject is the leaf certificate subject common name or distinguished name.
	// +optional
	Subject string `json:"subject,omitempty"`

	// Issuer is the leaf certificate issuer common name or distinguished name.
	// +optional
	Issuer string `json:"issuer,omitempty"`

	// NotBefore is the leaf certificate start of validity.
	// +optional
	NotBefore *metav1.Time `json:"notBefore,omitempty"`

	// NotAfter is the leaf certificate expiration time.
	// +optional
	NotAfter *metav1.Time `json:"notAfter,omitempty"`

	// DaysRemaining is the floored whole days until NotAfter (negative when expired).
	DaysRemaining int `json:"daysRemaining"`

	// SANs lists DNS names and IP addresses from the leaf certificate Subject Alternative Names.
	// +optional
	SANs []string `json:"sans,omitempty"`

	// HTTPStatus is the status code returned by the optional HTTP GET check.
	// +optional
	HTTPStatus int `json:"httpStatus,omitempty"`

	// ResolvedIPs lists the IP addresses returned by DNS lookup for Host.
	// +optional
	ResolvedIPs []string `json:"resolvedIPs,omitempty"`

	// LastCheckedAt records when the endpoint was last probed.
	// +optional
	LastCheckedAt *metav1.Time `json:"lastCheckedAt,omitempty"`

	// LastError records the most recent probe failure message, if any.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// ObservedGeneration is the metadata.generation corresponding to this status.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report CertValid and Ready states for the endpoint.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// EffectiveDisplayName returns DisplayName when set, otherwise the object name or host.
func (e *WatchedEndpoint) EffectiveDisplayName() string {
	if e.Spec.DisplayName != "" {
		return e.Spec.DisplayName
	}
	if e.Name != "" {
		return e.Name
	}
	return e.Spec.Host
}

// EffectivePort returns the configured TCP port or DefaultPort (443).
func (e *WatchedEndpoint) EffectivePort() int {
	if e.Spec.Port <= 0 {
		return DefaultPort
	}
	return e.Spec.Port
}

// EffectiveProbeMode returns the configured probe mode or ProbeModeLive.
func (e *WatchedEndpoint) EffectiveProbeMode() ProbeMode {
	if e.Spec.ProbeMode == ProbeModeMock {
		return ProbeModeMock
	}
	return ProbeModeLive
}

// EffectiveWarnDays returns the configured warning threshold or DefaultWarnDaysBeforeExpiry (30).
func (e *WatchedEndpoint) EffectiveWarnDays() int {
	if e.Spec.WarnDaysBeforeExpiry <= 0 {
		return DefaultWarnDaysBeforeExpiry
	}
	return e.Spec.WarnDaysBeforeExpiry
}

// EffectiveCriticalDays returns the configured critical threshold or DefaultCriticalDaysExpiry (7).
func (e *WatchedEndpoint) EffectiveCriticalDays() int {
	if e.Spec.CriticalDaysBeforeExpiry <= 0 {
		return DefaultCriticalDaysExpiry
	}
	return e.Spec.CriticalDaysBeforeExpiry
}

// EffectiveCheckIntervalMinutes returns the check interval clamped to MinCheckIntervalMinutes (5).
func (e *WatchedEndpoint) EffectiveCheckIntervalMinutes() int {
	if e.Spec.CheckIntervalMinutes <= 0 {
		return DefaultCheckIntervalMinutes
	}
	if e.Spec.CheckIntervalMinutes < MinCheckIntervalMinutes {
		return MinCheckIntervalMinutes
	}
	return e.Spec.CheckIntervalMinutes
}
