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
	// ConditionReady reports whether the add-on reconciled this object.
	ConditionReady = "Ready"
)

// CheckType enumerates supported synthetic check and heartbeat monitor types.
// +kubebuilder:validation:Enum=http;tcp;dns;ssl;heartbeat
type CheckType string

const (
	CheckTypeHTTP      CheckType = "http"
	CheckTypeTCP       CheckType = "tcp"
	CheckTypeDNS       CheckType = "dns"
	CheckTypeSSL       CheckType = "ssl"
	CheckTypeHeartbeat CheckType = "heartbeat"
)

// MonitorState represents the derived health state of an UptimeMonitor.
// +kubebuilder:validation:Enum=up;degraded;down;paused;unknown
type MonitorState string

const (
	MonitorStateUp       MonitorState = "up"
	MonitorStateDegraded MonitorState = "degraded"
	MonitorStateDown     MonitorState = "down"
	MonitorStatePaused   MonitorState = "paused"
	MonitorStateUnknown  MonitorState = "unknown"
)

// AlertSeverity represents the severity level of an AlertPolicy.
// +kubebuilder:validation:Enum=warning;critical
type AlertSeverity string

const (
	AlertSeverityWarning  AlertSeverity = "warning"
	AlertSeverityCritical AlertSeverity = "critical"
)

// MaintenanceStatus represents the lifecycle state of a MaintenanceWindow.
// +kubebuilder:validation:Enum=scheduled;active;completed;cancelled
type MaintenanceStatus string

const (
	MaintenanceScheduled MaintenanceStatus = "scheduled"
	MaintenanceActive    MaintenanceStatus = "active"
	MaintenanceCompleted MaintenanceStatus = "completed"
	MaintenanceCancelled MaintenanceStatus = "cancelled"
)

// UptimeMonitorSpec describes a synthetic probe or heartbeat endpoint monitored by this workspace.
type UptimeMonitorSpec struct {
	// DisplayName is the human-readable monitor title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`
	// CheckType is the probe protocol: http, tcp, dns, ssl, or heartbeat.
	CheckType CheckType `json:"checkType"`
	// Target is the URL, host:port, domain name, or heartbeat key being monitored.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Target string `json:"target"`
	// Method is the HTTP verb for http checks (defaults to GET).
	// +kubebuilder:validation:MaxLength=16
	// +optional
	Method string `json:"method,omitempty"`
	// ExpectedStatus is the expected HTTP status code (defaults to 200 for http checks).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=599
	// +optional
	ExpectedStatus int `json:"expectedStatus,omitempty"`
	// TimeoutSeconds is the per-check timeout budget in seconds (defaults to 10).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=120
	// +optional
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
	// IntervalSeconds is the expected interval between checks or heartbeats in seconds (defaults to 60).
	// +kubebuilder:validation:Minimum=10
	// +kubebuilder:validation:Maximum=86400
	// +optional
	IntervalSeconds int `json:"intervalSeconds,omitempty"`
	// Region is the primary probe region label (e.g. us-east-1, eu-central-1).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Region string `json:"region,omitempty"`
	// Paused suppresses alerting and marks the monitor paused when true.
	// +optional
	Paused bool `json:"paused,omitempty"`
	// AlertPolicyRef names an AlertPolicy in this workspace governing thresholds and latency budgets.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	AlertPolicyRef string `json:"alertPolicyRef,omitempty"`
	// Tags are optional classification labels for filtering and SLA grouping.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// UptimeMonitorStatus reports rolling availability, latency percentiles, SSL expiry, and alert state.
type UptimeMonitorStatus struct {
	// State is the derived availability state: up, degraded, down, paused, or unknown.
	// +optional
	State MonitorState `json:"state,omitempty"`
	// Uptime24h is the formatted 24-hour availability percentage (e.g. "99.95%").
	// +optional
	Uptime24h string `json:"uptime24h,omitempty"`
	// Uptime30d is the formatted 30-day availability percentage (e.g. "99.98%").
	// +optional
	Uptime30d string `json:"uptime30d,omitempty"`
	// P50LatencyMs is the rolling median latency in milliseconds.
	// +optional
	P50LatencyMs int `json:"p50LatencyMs,omitempty"`
	// P95LatencyMs is the rolling 95th-percentile latency in milliseconds.
	// +optional
	P95LatencyMs int `json:"p95LatencyMs,omitempty"`
	// LastStatusCode is the most recent HTTP or protocol status code recorded.
	// +optional
	LastStatusCode int `json:"lastStatusCode,omitempty"`
	// LastCheckedAt is the timestamp of the most recent recorded check.
	// +optional
	LastCheckedAt *metav1.Time `json:"lastCheckedAt,omitempty"`
	// ConsecutiveFailures is the count of consecutive down checks since the last up check.
	// +optional
	ConsecutiveFailures int `json:"consecutiveFailures,omitempty"`
	// SSLDaysRemaining is the remaining TLS certificate validity in days, when reported.
	// +optional
	SSLDaysRemaining *int `json:"sslDaysRemaining,omitempty"`
	// Acknowledged indicates whether an operator has acknowledged the current incident state.
	// +optional
	Acknowledged bool `json:"acknowledged,omitempty"`
	// ObservedGeneration is the metadata.generation most recently reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions holds standard status conditions.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// UptimeMonitor defines a monitored endpoint or heartbeat in a Railgrid workspace.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,path=uptimemonitors,shortName=umon
// +kubebuilder:printcolumn:name="Display Name",type=string,JSONPath=.spec.displayName
// +kubebuilder:printcolumn:name="Type",type=string,JSONPath=.spec.checkType
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=.status.state
// +kubebuilder:printcolumn:name="30d Uptime",type=string,JSONPath=.status.uptime30d
// +kubebuilder:printcolumn:name="p95 ms",type=integer,JSONPath=.status.p95LatencyMs
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=.metadata.creationTimestamp
type UptimeMonitor struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   UptimeMonitorSpec   `json:"spec,omitempty"`
	Status UptimeMonitorStatus `json:"status,omitempty"`
}

// UptimeMonitorList contains a list of UptimeMonitor objects.
//
// +kubebuilder:object:root=true
type UptimeMonitorList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []UptimeMonitor `json:"items"`
}

// AlertPolicySpec defines failure/recovery thresholds and latency budgets for monitors.
type AlertPolicySpec struct {
	// DisplayName is the human-readable policy title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`
	// FailureThreshold is consecutive down checks required before marking a monitor down (defaults to 2).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=20
	// +optional
	FailureThreshold int `json:"failureThreshold,omitempty"`
	// RecoveryThreshold is consecutive up checks required before clearing a failure (defaults to 1).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=20
	// +optional
	RecoveryThreshold int `json:"recoveryThreshold,omitempty"`
	// LatencyBudgetMs flags a monitor as degraded when p95 latency exceeds this threshold (0 disables).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=120000
	// +optional
	LatencyBudgetMs int `json:"latencyBudgetMs,omitempty"`
	// Severity is the incident severity: warning or critical.
	Severity AlertSeverity `json:"severity"`
	// EscalationNote describes runbook or escalation guidance (zero external SaaS keys required).
	// +kubebuilder:validation:MaxLength=512
	// +optional
	EscalationNote string `json:"escalationNote,omitempty"`
}

// AlertPolicyStatus reports how many monitors reference this policy and how many are currently firing.
type AlertPolicyStatus struct {
	// MonitorCount is the number of UptimeMonitors referencing this policy.
	// +optional
	MonitorCount int `json:"monitorCount,omitempty"`
	// FiringCount is the number of referencing monitors currently down or degraded and unacknowledged.
	// +optional
	FiringCount int `json:"firingCount,omitempty"`
	// ObservedGeneration is the metadata.generation most recently reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions holds standard status conditions.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// AlertPolicy defines alerting thresholds, latency budgets, and escalation notes for monitors.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,path=alertpolicies,shortName=upol
// +kubebuilder:printcolumn:name="Display Name",type=string,JSONPath=.spec.displayName
// +kubebuilder:printcolumn:name="Severity",type=string,JSONPath=.spec.severity
// +kubebuilder:printcolumn:name="Monitors",type=integer,JSONPath=.status.monitorCount
// +kubebuilder:printcolumn:name="Firing",type=integer,JSONPath=.status.firingCount
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=.metadata.creationTimestamp
type AlertPolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AlertPolicySpec   `json:"spec,omitempty"`
	Status AlertPolicyStatus `json:"status,omitempty"`
}

// AlertPolicyList contains a list of AlertPolicy objects.
//
// +kubebuilder:object:root=true
type AlertPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AlertPolicy `json:"items"`
}

// MaintenanceWindowSpec defines a planned maintenance period suppressing alerts on matching monitors.
type MaintenanceWindowSpec struct {
	// DisplayName is the human-readable maintenance title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`
	// Description explains the planned change.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`
	// MonitorRefs lists UptimeMonitor names covered by this window; empty applies to all monitors.
	// +kubebuilder:validation:MaxItems=100
	// +optional
	MonitorRefs []string `json:"monitorRefs,omitempty"`
	// StartsAt is when the maintenance window begins.
	StartsAt metav1.Time `json:"startsAt"`
	// EndsAt is when the maintenance window ends.
	EndsAt metav1.Time `json:"endsAt"`
	// Status is the window lifecycle state: scheduled, active, completed, or cancelled.
	Status MaintenanceStatus `json:"status"`
}

// MaintenanceWindowStatus reports reconciliation state of a MaintenanceWindow.
type MaintenanceWindowStatus struct {
	// ObservedGeneration is the metadata.generation most recently reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions holds standard status conditions.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// MaintenanceWindow suppresses incident firing for covered monitors while active.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,path=maintenancewindows,shortName=umw
// +kubebuilder:printcolumn:name="Display Name",type=string,JSONPath=.spec.displayName
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=.spec.status
// +kubebuilder:printcolumn:name="Starts",type=string,JSONPath=.spec.startsAt
// +kubebuilder:printcolumn:name="Ends",type=string,JSONPath=.spec.endsAt
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=.metadata.creationTimestamp
type MaintenanceWindow struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MaintenanceWindowSpec   `json:"spec,omitempty"`
	Status MaintenanceWindowStatus `json:"status,omitempty"`
}

// MaintenanceWindowList contains a list of MaintenanceWindow objects.
//
// +kubebuilder:object:root=true
type MaintenanceWindowList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MaintenanceWindow `json:"items"`
}
