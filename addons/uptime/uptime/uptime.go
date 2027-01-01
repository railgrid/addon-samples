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

// Package uptime holds the domain validation, percentile and availability math,
// state derivation, SLA report aggregation, and workspace-scoped SQL storage
// for the uptime add-on.
package uptime

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

const (
	// CheckStatusUp indicates a healthy probe or heartbeat.
	CheckStatusUp = "up"
	// CheckStatusDegraded indicates elevated latency or partial degradation.
	CheckStatusDegraded = "degraded"
	// CheckStatusDown indicates a failed probe or missed heartbeat.
	CheckStatusDown = "down"

	// DefaultFailureThreshold is consecutive down checks required to declare a monitor down.
	DefaultFailureThreshold = 2
	// DefaultRecoveryThreshold is consecutive up checks required to recover from down.
	DefaultRecoveryThreshold = 1
	// DefaultCheckLimit is the default row cap for GET /checks.
	DefaultCheckLimit = 100
	// MaxCheckLimit is the hard cap for GET /checks.
	MaxCheckLimit = 500
	// RecentBarsLimit is the number of recent check-bar statuses included in /overview.
	RecentBarsLimit = 30

	// AnnotationSLADoc stores the name of the latest published Worksuite SLA report Document.
	AnnotationSLADoc = "uptime.samples.railgrid.ai/sla-report-doc"
	// AnnotationSLADocTitle stores the title of the latest published Worksuite SLA report Document.
	AnnotationSLADocTitle = "uptime.samples.railgrid.ai/sla-report-title"
	// AnnotationFactoryWorkItem stores the name of the latest Draft Factory remediation WorkItem.
	AnnotationFactoryWorkItem = "uptime.samples.railgrid.ai/factory-workitem"
	// AnnotationFactoryPipeline stores the pipeline ref for the latest remediation WorkItem.
	AnnotationFactoryPipeline = "uptime.samples.railgrid.ai/factory-pipeline"
)

// Check is a single probe or heartbeat execution persisted in uptime_checks.
type Check struct {
	ID               string    `json:"id"`
	MonitorUID       string    `json:"monitorUID"`
	MonitorName      string    `json:"monitorName"`
	Region           string    `json:"region"`
	Status           string    `json:"status"`
	StatusCode       int       `json:"statusCode"`
	LatencyMs        int       `json:"latencyMs"`
	SSLDaysRemaining *int      `json:"sslDaysRemaining,omitempty"`
	ErrorMessage     string    `json:"errorMessage,omitempty"`
	CheckedAt        time.Time `json:"checkedAt"`
}

// CheckFilter narrows ListChecks.
type CheckFilter struct {
	MonitorUID  string
	MonitorName string
	Search      string
	Limit       int
}

// EscapeLikePattern escapes PostgreSQL LIKE wildcards (\, %, _) so user search
// strings match literally when paired with ESCAPE '\'.
func EscapeLikePattern(raw string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(raw)
}

// DerivedMetrics holds rolled-up metrics computed from a monitor's checks.
type DerivedMetrics struct {
	State               uptimev1alpha1.MonitorState
	Uptime24h           string
	Uptime30d           string
	P50LatencyMs        int
	P95LatencyMs        int
	P99LatencyMs        int
	LastStatusCode      int
	LastCheckedAt       *metav1.Time
	ConsecutiveFailures int
	SSLDaysRemaining    *int
	Acknowledged        bool
}

// MonitorSummary is the overview response entry for one UptimeMonitor.
type MonitorSummary struct {
	Name                string                      `json:"name"`
	UID                 string                      `json:"uid"`
	DisplayName         string                      `json:"displayName"`
	CheckType           uptimev1alpha1.CheckType    `json:"checkType"`
	Target              string                      `json:"target"`
	Region              string                      `json:"region"`
	Paused              bool                        `json:"paused"`
	AlertPolicyRef      string                      `json:"alertPolicyRef,omitempty"`
	Tags                []string                    `json:"tags,omitempty"`
	State               uptimev1alpha1.MonitorState `json:"state"`
	Uptime24h           string                      `json:"uptime24h"`
	Uptime30d           string                      `json:"uptime30d"`
	P50LatencyMs        int                         `json:"p50LatencyMs"`
	P95LatencyMs        int                         `json:"p95LatencyMs"`
	P99LatencyMs        int                         `json:"p99LatencyMs"`
	LastStatusCode      int                         `json:"lastStatusCode"`
	LastCheckedAt       *time.Time                  `json:"lastCheckedAt,omitempty"`
	ConsecutiveFailures int                         `json:"consecutiveFailures"`
	SSLDaysRemaining    *int                        `json:"sslDaysRemaining,omitempty"`
	Acknowledged        bool                        `json:"acknowledged"`
	InMaintenance       bool                        `json:"inMaintenance"`
	RecentChecks        []string                    `json:"recentChecks"`
}

// OverviewResponse is returned by GET /overview and get_uptime_overview.
type OverviewResponse struct {
	GeneratedAt      time.Time        `json:"generatedAt"`
	AvgUptime30d     string           `json:"avgUptime30d"`
	MonitorsTotal    int              `json:"monitorsTotal"`
	MonitorsUp       int              `json:"monitorsUp"`
	MonitorsDegraded int              `json:"monitorsDegraded"`
	MonitorsDown     int              `json:"monitorsDown"`
	MonitorsPaused   int              `json:"monitorsPaused"`
	MonitorsUnknown  int              `json:"monitorsUnknown"`
	AvgP95LatencyMs  int              `json:"avgP95LatencyMs"`
	AvgP99LatencyMs  int              `json:"avgP99LatencyMs"`
	FiringAlerts     int              `json:"firingAlerts"`
	Monitors         []MonitorSummary `json:"monitors"`
}

// SLAMonitorEntry summarizes SLA metrics for a single monitor.
type SLAMonitorEntry struct {
	MonitorUID   string  `json:"monitorUID"`
	MonitorName  string  `json:"monitorName"`
	TotalChecks  int     `json:"totalChecks"`
	UpChecks     int     `json:"upChecks"`
	Degraded     int     `json:"degradedChecks"`
	DownChecks   int     `json:"downChecks"`
	UptimePct    float64 `json:"uptimePct"`
	Uptime       string  `json:"uptime"`
	P50LatencyMs int     `json:"p50LatencyMs"`
	P95LatencyMs int     `json:"p95LatencyMs"`
	P99LatencyMs int     `json:"p99LatencyMs"`
	AvgLatencyMs int     `json:"avgLatencyMs"`
}

// SLAReport is returned by GET /sla and get_sla_report.
type SLAReport struct {
	GeneratedAt   time.Time         `json:"generatedAt"`
	Days          int               `json:"days"`
	From          time.Time         `json:"from"`
	To            time.Time         `json:"to"`
	OverallUptime string            `json:"overallUptime"`
	TotalChecks   int               `json:"totalChecks"`
	Monitors      []SLAMonitorEntry `json:"monitors"`
}

// NewCheckID generates a random hex identifier for a check row.
func NewCheckID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("chk-%d", time.Now().UnixNano())
	}
	return "chk-" + hex.EncodeToString(b)
}

// ValidateCheckType validates supported monitor check types.
func ValidateCheckType(ct uptimev1alpha1.CheckType) error {
	switch ct {
	case uptimev1alpha1.CheckTypeHTTP, uptimev1alpha1.CheckTypeTCP, uptimev1alpha1.CheckTypeDNS, uptimev1alpha1.CheckTypeSSL, uptimev1alpha1.CheckTypeHeartbeat:
		return nil
	default:
		return fmt.Errorf("invalid checkType %q: must be one of http, tcp, dns, ssl, heartbeat", ct)
	}
}

// ValidateCheckStatus validates check run status values.
func ValidateCheckStatus(status string) error {
	switch status {
	case CheckStatusUp, CheckStatusDegraded, CheckStatusDown:
		return nil
	default:
		return fmt.Errorf("invalid status %q: must be one of up, degraded, down", status)
	}
}

// ValidateMaintenanceTransition checks whether a transition to next is valid.
func ValidateMaintenanceTransition(current, next uptimev1alpha1.MaintenanceStatus) error {
	switch next {
	case uptimev1alpha1.MaintenanceScheduled, uptimev1alpha1.MaintenanceActive, uptimev1alpha1.MaintenanceCompleted, uptimev1alpha1.MaintenanceCancelled:
	default:
		return fmt.Errorf("invalid maintenance status %q: must be scheduled, active, completed, or cancelled", next)
	}
	if current == next {
		return nil
	}
	switch current {
	case "", uptimev1alpha1.MaintenanceScheduled:
		return nil
	case uptimev1alpha1.MaintenanceActive:
		if next == uptimev1alpha1.MaintenanceCompleted || next == uptimev1alpha1.MaintenanceCancelled {
			return nil
		}
	case uptimev1alpha1.MaintenanceCompleted, uptimev1alpha1.MaintenanceCancelled:
		return fmt.Errorf("cannot transition maintenance window from %s to %s", current, next)
	}
	return fmt.Errorf("cannot transition maintenance window from %s to %s", current, next)
}

// ValidateCheck validates and normalizes a Check before insertion.
func ValidateCheck(c *Check) error {
	if c == nil {
		return errors.New("check is required")
	}
	c.MonitorUID = strings.TrimSpace(c.MonitorUID)
	c.MonitorName = strings.TrimSpace(c.MonitorName)
	c.Region = strings.TrimSpace(c.Region)
	c.Status = strings.ToLower(strings.TrimSpace(c.Status))
	c.ErrorMessage = strings.TrimSpace(c.ErrorMessage)
	if c.MonitorUID == "" {
		return errors.New("monitorUID is required")
	}
	if c.MonitorName == "" {
		return errors.New("monitorName is required")
	}
	if c.Region == "" {
		c.Region = "global"
	}
	if err := ValidateCheckStatus(c.Status); err != nil {
		return err
	}
	if c.LatencyMs < 0 {
		return errors.New("latencyMs must be >= 0")
	}
	if c.SSLDaysRemaining != nil && *c.SSLDaysRemaining < 0 {
		return errors.New("sslDaysRemaining must be >= 0")
	}
	if c.ID == "" {
		c.ID = NewCheckID()
	}
	if c.CheckedAt.IsZero() {
		c.CheckedAt = time.Now().UTC()
	} else {
		c.CheckedAt = c.CheckedAt.UTC()
	}
	return nil
}

// Percentile computes the nearest-rank percentile (0..100) for a slice of integers.
func Percentile(values []int, pct float64) int {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]int, len(values))
	copy(sorted, values)
	sort.Ints(sorted)
	if pct <= 0 {
		return sorted[0]
	}
	if pct >= 100 {
		return sorted[len(sorted)-1]
	}
	rank := int(math.Ceil((pct / 100.0) * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

// FormatUptime formats a percentage ratio (0..100) to two decimal places with "%".
func FormatUptime(pct float64) string {
	return fmt.Sprintf("%.2f%%", pct)
}

// AvailabilityPct computes availability percentage across checks where up and
// degraded count as available and down counts as unavailable.
func AvailabilityPct(checks []Check) (float64, bool) {
	if len(checks) == 0 {
		return 0, false
	}
	available := 0
	for _, c := range checks {
		if c.Status != CheckStatusDown {
			available++
		}
	}
	return (float64(available) / float64(len(checks))) * 100.0, true
}

// IsMonitorInMaintenance reports whether any active MaintenanceWindow covers monitorName at now.
func IsMonitorInMaintenance(windows []uptimev1alpha1.MaintenanceWindow, monitorName string, now time.Time) bool {
	for i := range windows {
		w := &windows[i]
		if w.Spec.Status != uptimev1alpha1.MaintenanceActive {
			continue
		}
		if !w.Spec.StartsAt.IsZero() && now.Before(w.Spec.StartsAt.Time) {
			continue
		}
		if !w.Spec.EndsAt.IsZero() && now.After(w.Spec.EndsAt.Time) {
			continue
		}
		if len(w.Spec.MonitorRefs) == 0 {
			return true
		}
		for _, ref := range w.Spec.MonitorRefs {
			if ref == monitorName {
				return true
			}
		}
	}
	return false
}

// PolicyThresholds resolves effective thresholds from an optional AlertPolicy.
func PolicyThresholds(policy *uptimev1alpha1.AlertPolicy) (failureThreshold, recoveryThreshold, latencyBudgetMs int) {
	failureThreshold = DefaultFailureThreshold
	recoveryThreshold = DefaultRecoveryThreshold
	if policy == nil {
		return
	}
	if policy.Spec.FailureThreshold > 0 {
		failureThreshold = policy.Spec.FailureThreshold
	}
	if policy.Spec.RecoveryThreshold > 0 {
		recoveryThreshold = policy.Spec.RecoveryThreshold
	}
	if policy.Spec.LatencyBudgetMs > 0 {
		latencyBudgetMs = policy.Spec.LatencyBudgetMs
	}
	return
}

// DeriveMetrics computes rolling uptime, latency percentiles, consecutive failures,
// SSL days remaining, and derived monitor state from checks (any sort order).
func DeriveMetrics(
	monitor *uptimev1alpha1.UptimeMonitor,
	checks []Check,
	policy *uptimev1alpha1.AlertPolicy,
	inMaintenance bool,
	now time.Time,
) DerivedMetrics {
	out := DerivedMetrics{
		State:        uptimev1alpha1.MonitorStateUnknown,
		Uptime24h:    "—",
		Uptime30d:    "—",
		Acknowledged: monitor.Status.Acknowledged,
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if len(checks) > 0 {
		// Copy and sort newest first.
		ordered := make([]Check, len(checks))
		copy(ordered, checks)
		sort.Slice(ordered, func(i, j int) bool {
			return ordered[i].CheckedAt.After(ordered[j].CheckedAt)
		})

		latest := ordered[0]
		out.LastStatusCode = latest.StatusCode
		t := metav1.NewTime(latest.CheckedAt.UTC())
		out.LastCheckedAt = &t

		if latest.SSLDaysRemaining != nil {
			v := *latest.SSLDaysRemaining
			out.SSLDaysRemaining = &v
		} else {
			for _, c := range ordered {
				if c.SSLDaysRemaining != nil {
					v := *c.SSLDaysRemaining
					out.SSLDaysRemaining = &v
					break
				}
			}
		}

		// Window filters for 24h and 30d.
		cut24h := now.Add(-24 * time.Hour)
		cut30d := now.Add(-30 * 24 * time.Hour)
		var win24h, win30d []Check
		var latencies []int
		for _, c := range ordered {
			if !c.CheckedAt.Before(cut30d) {
				win30d = append(win30d, c)
				if c.LatencyMs > 0 {
					latencies = append(latencies, c.LatencyMs)
				}
			}
			if !c.CheckedAt.Before(cut24h) {
				win24h = append(win24h, c)
			}
		}
		if pct, ok := AvailabilityPct(win24h); ok {
			out.Uptime24h = FormatUptime(pct)
		}
		if pct, ok := AvailabilityPct(win30d); ok {
			out.Uptime30d = FormatUptime(pct)
		}
		out.P50LatencyMs = Percentile(latencies, 50)
		out.P95LatencyMs = Percentile(latencies, 95)
		out.P99LatencyMs = Percentile(latencies, 99)

		// Consecutive failures counting from newest backwards.
		for _, c := range ordered {
			if c.Status == CheckStatusDown {
				out.ConsecutiveFailures++
			} else {
				break
			}
		}

		// Count consecutive up checks from newest backwards for recovery threshold.
		consecutiveUp := 0
		for _, c := range ordered {
			if c.Status == CheckStatusUp {
				consecutiveUp++
			} else {
				break
			}
		}

		failureThreshold, recoveryThreshold, latencyBudgetMs := PolicyThresholds(policy)

		// A fresh down check resets acknowledged.
		if latest.Status == CheckStatusDown && monitor.Status.LastCheckedAt != nil && latest.CheckedAt.After(monitor.Status.LastCheckedAt.Time) {
			out.Acknowledged = false
		}

		switch {
		case monitor.Spec.Paused:
			out.State = uptimev1alpha1.MonitorStatePaused
		case inMaintenance:
			if latest.Status == CheckStatusUp {
				out.State = uptimev1alpha1.MonitorStateUp
			} else {
				out.State = uptimev1alpha1.MonitorStateDegraded
			}
		case out.ConsecutiveFailures >= failureThreshold:
			out.State = uptimev1alpha1.MonitorStateDown
		case out.ConsecutiveFailures > 0:
			out.State = uptimev1alpha1.MonitorStateDegraded
		case monitor.Status.State == uptimev1alpha1.MonitorStateDown && consecutiveUp < recoveryThreshold:
			out.State = uptimev1alpha1.MonitorStateDegraded
		case latest.Status == CheckStatusDegraded:
			out.State = uptimev1alpha1.MonitorStateDegraded
		case latencyBudgetMs > 0 && out.P95LatencyMs > latencyBudgetMs:
			out.State = uptimev1alpha1.MonitorStateDegraded
		default:
			out.State = uptimev1alpha1.MonitorStateUp
			out.Acknowledged = false
		}
	} else if monitor.Spec.Paused {
		out.State = uptimev1alpha1.MonitorStatePaused
	}

	return out
}

// IsFiring reports whether a monitor should count toward firing alerts.
func IsFiring(m *uptimev1alpha1.UptimeMonitor, inMaintenance bool) bool {
	if m.Spec.Paused || m.Status.Acknowledged || inMaintenance {
		return false
	}
	return m.Status.State == uptimev1alpha1.MonitorStateDown || m.Status.State == uptimev1alpha1.MonitorStateDegraded
}

// InsertCheck inserts a single check run into uptime_checks scoped to ws.
func InsertCheck(ctx context.Context, ws database.Workspace, c Check) (Check, error) {
	if err := ValidateCheck(&c); err != nil {
		return Check{}, err
	}
	var ssl any
	if c.SSLDaysRemaining != nil {
		ssl = *c.SSLDaysRemaining
	}
	_, err := ws.Exec(ctx, `
		INSERT INTO uptime_checks (
			workspace, id, monitor_uid, monitor_name, region,
			status, status_code, latency_ms, ssl_days_remaining,
			error_message, checked_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		c.ID, c.MonitorUID, c.MonitorName, c.Region,
		c.Status, c.StatusCode, c.LatencyMs, ssl,
		c.ErrorMessage, c.CheckedAt,
	)
	if err != nil {
		return Check{}, err
	}
	return c, nil
}

// ListChecks reads check history scoped to ws, newest first.
func ListChecks(ctx context.Context, ws database.Workspace, f CheckFilter) ([]Check, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultCheckLimit
	}
	if limit > MaxCheckLimit {
		limit = MaxCheckLimit
	}
	searchPattern := ""
	if trimmed := strings.TrimSpace(f.Search); trimmed != "" {
		searchPattern = "%" + EscapeLikePattern(trimmed) + "%"
	}
	rows, err := ws.Query(ctx, `
		SELECT id, monitor_uid, monitor_name, region, status, status_code,
		       latency_ms, ssl_days_remaining, error_message, checked_at
		FROM uptime_checks
		WHERE workspace = $1
		  AND ($2 = '' OR monitor_uid = $2)
		  AND ($3 = '' OR monitor_name = $3)
		  AND ($4 = '' OR error_message ILIKE $4 ESCAPE '\' OR region ILIKE $4 ESCAPE '\' OR status ILIKE $4 ESCAPE '\' OR monitor_name ILIKE $4 ESCAPE '\')
		ORDER BY checked_at DESC, id DESC
		LIMIT $5`,
		strings.TrimSpace(f.MonitorUID), strings.TrimSpace(f.MonitorName), searchPattern, limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Check{}
	for rows.Next() {
		var c Check
		var ssl sql.NullInt64
		if err := rows.Scan(
			&c.ID, &c.MonitorUID, &c.MonitorName, &c.Region, &c.Status,
			&c.StatusCode, &c.LatencyMs, &ssl, &c.ErrorMessage, &c.CheckedAt,
		); err != nil {
			return nil, err
		}
		if ssl.Valid {
			v := int(ssl.Int64)
			c.SSLDaysRemaining = &v
		}
		c.CheckedAt = c.CheckedAt.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListChecksSince reads checks for a specific monitor UID since the cutoff time, newest first.
func ListChecksSince(ctx context.Context, ws database.Workspace, monitorUID string, since time.Time, limit int) ([]Check, error) {
	if limit <= 0 || limit > 5000 {
		limit = 2000
	}
	rows, err := ws.Query(ctx, `
		SELECT id, monitor_uid, monitor_name, region, status, status_code,
		       latency_ms, ssl_days_remaining, error_message, checked_at
		FROM uptime_checks
		WHERE workspace = $1 AND monitor_uid = $2 AND checked_at >= $3
		ORDER BY checked_at DESC, id DESC
		LIMIT $4`,
		monitorUID, since.UTC(), limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Check{}
	for rows.Next() {
		var c Check
		var ssl sql.NullInt64
		if err := rows.Scan(
			&c.ID, &c.MonitorUID, &c.MonitorName, &c.Region, &c.Status,
			&c.StatusCode, &c.LatencyMs, &ssl, &c.ErrorMessage, &c.CheckedAt,
		); err != nil {
			return nil, err
		}
		if ssl.Valid {
			v := int(ssl.Int64)
			c.SSLDaysRemaining = &v
		}
		c.CheckedAt = c.CheckedAt.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteChecksByMonitor deletes all uptime_checks rows owned by monitorUID.
func DeleteChecksByMonitor(ctx context.Context, ws database.Workspace, monitorUID string) (int64, error) {
	res, err := ws.Exec(ctx, `DELETE FROM uptime_checks WHERE workspace = $1 AND monitor_uid = $2`, monitorUID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RecentStatusesByMonitor returns up to limit check statuses (oldest-to-newest for bar strips)
// keyed by monitor_uid.
func RecentStatusesByMonitor(ctx context.Context, ws database.Workspace, limit int) (map[string][]string, error) {
	if limit <= 0 || limit > 100 {
		limit = RecentBarsLimit
	}
	rows, err := ws.Query(ctx, `
		SELECT monitor_uid, status
		FROM (
			SELECT monitor_uid, status, checked_at, id,
			       ROW_NUMBER() OVER (PARTITION BY monitor_uid ORDER BY checked_at DESC, id DESC) AS rn
			FROM uptime_checks
			WHERE workspace = $1
		) ranked
		WHERE rn <= $2
		ORDER BY monitor_uid, rn DESC`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := map[string][]string{}
	for rows.Next() {
		var uid, status string
		if err := rows.Scan(&uid, &status); err != nil {
			return nil, err
		}
		out[uid] = append(out[uid], status)
	}
	return out, rows.Err()
}

// P99LatencyByMonitor computes 30-day p99 latency in milliseconds keyed by monitor_uid.
func P99LatencyByMonitor(ctx context.Context, ws database.Workspace, since time.Time) (map[string]int, error) {
	rows, err := ws.Query(ctx, `
		SELECT monitor_uid, latency_ms
		FROM uptime_checks
		WHERE workspace = $1 AND checked_at >= $2 AND latency_ms > 0`,
		since.UTC(),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	latencies := map[string][]int{}
	for rows.Next() {
		var uid string
		var ms int
		if err := rows.Scan(&uid, &ms); err != nil {
			return nil, err
		}
		latencies[uid] = append(latencies[uid], ms)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make(map[string]int, len(latencies))
	for uid, vals := range latencies {
		out[uid] = Percentile(vals, 99)
	}
	return out, nil
}

// BuildOverview combines workspace UptimeMonitors, MaintenanceWindows, and recent DB check strips.
func BuildOverview(
	ctx context.Context,
	ws database.Workspace,
	monitors []uptimev1alpha1.UptimeMonitor,
	windows []uptimev1alpha1.MaintenanceWindow,
	now time.Time,
) (OverviewResponse, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	recent, err := RecentStatusesByMonitor(ctx, ws, RecentBarsLimit)
	if err != nil {
		return OverviewResponse{}, err
	}
	p99Map, err := P99LatencyByMonitor(ctx, ws, now.Add(-30*24*time.Hour))
	if err != nil {
		return OverviewResponse{}, err
	}

	resp := OverviewResponse{
		GeneratedAt:   now.UTC(),
		AvgUptime30d:  "—",
		MonitorsTotal: len(monitors),
		Monitors:      make([]MonitorSummary, 0, len(monitors)),
	}

	var p95Sum, p95Count int
	var p99Sum, p99Count int
	var uptimeSum float64
	var uptimeCount int

	for i := range monitors {
		m := &monitors[i]
		inMaint := IsMonitorInMaintenance(windows, m.Name, now)
		state := m.Status.State
		if state == "" {
			if m.Spec.Paused {
				state = uptimev1alpha1.MonitorStatePaused
			} else {
				state = uptimev1alpha1.MonitorStateUnknown
			}
		}
		switch state {
		case uptimev1alpha1.MonitorStateUp:
			resp.MonitorsUp++
		case uptimev1alpha1.MonitorStateDegraded:
			resp.MonitorsDegraded++
		case uptimev1alpha1.MonitorStateDown:
			resp.MonitorsDown++
		case uptimev1alpha1.MonitorStatePaused:
			resp.MonitorsPaused++
		default:
			resp.MonitorsUnknown++
		}
		if IsFiring(m, inMaint) {
			resp.FiringAlerts++
		}
		if m.Status.P95LatencyMs > 0 {
			p95Sum += m.Status.P95LatencyMs
			p95Count++
		}
		p99 := p99Map[string(m.UID)]
		if p99 > 0 {
			p99Sum += p99
			p99Count++
		}
		if pct, ok := parsePct(m.Status.Uptime30d); ok {
			uptimeSum += pct
			uptimeCount++
		}
		var lastChecked *time.Time
		if m.Status.LastCheckedAt != nil {
			t := m.Status.LastCheckedAt.Time.UTC()
			lastChecked = &t
		}
		bars := recent[string(m.UID)]
		if bars == nil {
			bars = []string{}
		}
		resp.Monitors = append(resp.Monitors, MonitorSummary{
			Name:                m.Name,
			UID:                 string(m.UID),
			DisplayName:         m.Spec.DisplayName,
			CheckType:           m.Spec.CheckType,
			Target:              m.Spec.Target,
			Region:              m.Spec.Region,
			Paused:              m.Spec.Paused,
			AlertPolicyRef:      m.Spec.AlertPolicyRef,
			Tags:                m.Spec.Tags,
			State:               state,
			Uptime24h:           m.Status.Uptime24h,
			Uptime30d:           m.Status.Uptime30d,
			P50LatencyMs:        m.Status.P50LatencyMs,
			P95LatencyMs:        m.Status.P95LatencyMs,
			P99LatencyMs:        p99,
			LastStatusCode:      m.Status.LastStatusCode,
			LastCheckedAt:       lastChecked,
			ConsecutiveFailures: m.Status.ConsecutiveFailures,
			SSLDaysRemaining:    m.Status.SSLDaysRemaining,
			Acknowledged:        m.Status.Acknowledged,
			InMaintenance:       inMaint,
			RecentChecks:        bars,
		})
	}
	if p95Count > 0 {
		resp.AvgP95LatencyMs = int(math.Round(float64(p95Sum) / float64(p95Count)))
	}
	if p99Count > 0 {
		resp.AvgP99LatencyMs = int(math.Round(float64(p99Sum) / float64(p99Count)))
	}
	if uptimeCount > 0 {
		resp.AvgUptime30d = FormatUptime(uptimeSum / float64(uptimeCount))
	}
	sort.Slice(resp.Monitors, func(i, j int) bool {
		return resp.Monitors[i].Name < resp.Monitors[j].Name
	})
	return resp, nil
}

func parsePct(s string) (float64, bool) {
	trimmed := strings.TrimSpace(strings.TrimSuffix(s, "%"))
	if trimmed == "" || trimmed == "—" {
		return 0, false
	}
	var v float64
	if _, err := fmt.Sscanf(trimmed, "%f", &v); err != nil {
		return 0, false
	}
	return v, true
}

// BuildSLAReport aggregates availability and latency percentiles over the last days (1..365).
func BuildSLAReport(ctx context.Context, ws database.Workspace, days int, now time.Time) (SLAReport, error) {
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		days = 365
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	to := now.UTC()
	from := to.Add(-time.Duration(days) * 24 * time.Hour)

	rows, err := ws.Query(ctx, `
		SELECT monitor_uid, monitor_name, status, latency_ms
		FROM uptime_checks
		WHERE workspace = $1 AND checked_at >= $2 AND checked_at <= $3
		ORDER BY monitor_name, monitor_uid`,
		from, to,
	)
	if err != nil {
		return SLAReport{}, err
	}
	defer func() { _ = rows.Close() }()

	type acc struct {
		uid       string
		name      string
		total     int
		up        int
		degraded  int
		down      int
		latSum    int
		latencies []int
	}
	byUID := map[string]*acc{}
	var order []string
	var totalChecks, totalAvailable int

	for rows.Next() {
		var uid, name, status string
		var latency int
		if err := rows.Scan(&uid, &name, &status, &latency); err != nil {
			return SLAReport{}, err
		}
		a, ok := byUID[uid]
		if !ok {
			a = &acc{uid: uid, name: name}
			byUID[uid] = a
			order = append(order, uid)
		}
		a.name = name
		a.total++
		totalChecks++
		switch status {
		case CheckStatusUp:
			a.up++
			totalAvailable++
		case CheckStatusDegraded:
			a.degraded++
			totalAvailable++
		case CheckStatusDown:
			a.down++
		}
		if latency > 0 {
			a.latSum += latency
			a.latencies = append(a.latencies, latency)
		}
	}
	if err := rows.Err(); err != nil {
		return SLAReport{}, err
	}

	report := SLAReport{
		GeneratedAt:   to,
		Days:          days,
		From:          from,
		To:            to,
		OverallUptime: "—",
		TotalChecks:   totalChecks,
		Monitors:      make([]SLAMonitorEntry, 0, len(order)),
	}
	if totalChecks > 0 {
		report.OverallUptime = FormatUptime((float64(totalAvailable) / float64(totalChecks)) * 100.0)
	}
	for _, uid := range order {
		a := byUID[uid]
		pct := (float64(a.up+a.degraded) / float64(a.total)) * 100.0
		avg := 0
		if len(a.latencies) > 0 {
			avg = int(math.Round(float64(a.latSum) / float64(len(a.latencies))))
		}
		report.Monitors = append(report.Monitors, SLAMonitorEntry{
			MonitorUID:   a.uid,
			MonitorName:  a.name,
			TotalChecks:  a.total,
			UpChecks:     a.up,
			Degraded:     a.degraded,
			DownChecks:   a.down,
			UptimePct:    math.Round(pct*100) / 100,
			Uptime:       FormatUptime(pct),
			P50LatencyMs: Percentile(a.latencies, 50),
			P95LatencyMs: Percentile(a.latencies, 95),
			P99LatencyMs: Percentile(a.latencies, 99),
			AvgLatencyMs: avg,
		})
	}
	sort.Slice(report.Monitors, func(i, j int) bool {
		return report.Monitors[i].MonitorName < report.Monitors[j].MonitorName
	})
	return report, nil
}
