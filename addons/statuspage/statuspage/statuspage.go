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

// Package statuspage implements domain validation, status rollup, uptime math,
// incident duration calculation, and workspace-scoped Postgres storage for the
// statuspage add-on.
package statuspage

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
)

// DefaultGroup is used when a ServiceComponent omits spec.group.
const DefaultGroup = "Core Services"

// Annotation keys used to link statuspage resources to optional platform
// resources without breaking the CRD schema.
const (
	AnnotationEdgeCluster      = "statuspage.samples.railgrid.ai/edge-cluster"
	AnnotationEdgeServer       = "statuspage.samples.railgrid.ai/edge-server"
	AnnotationInfraInstance    = "statuspage.samples.railgrid.ai/infra-instance"
	AnnotationPostmortemDoc    = "statuspage.samples.railgrid.ai/postmortem-doc"
	AnnotationPostmortemTitle  = "statuspage.samples.railgrid.ai/postmortem-doc-title"
	AnnotationFactoryWorkItem  = "statuspage.samples.railgrid.ai/factory-workitem"
	AnnotationFactoryPipeline  = "statuspage.samples.railgrid.ai/factory-pipeline"
)

// IncidentUpdate is one chronological entry in an incident timeline.
type IncidentUpdate struct {
	ID           string    `json:"id"`
	IncidentUID  string    `json:"incidentUID"`
	IncidentName string    `json:"incidentName"`
	Status       string    `json:"status"`
	Message      string    `json:"message"`
	Author       string    `json:"author"`
	CreatedAt    time.Time `json:"createdAt"`
}

// DailyUptime is one day's availability record for a ServiceComponent.
type DailyUptime struct {
	ComponentUID    string  `json:"componentUID"`
	ComponentName   string  `json:"componentName"`
	Day             string  `json:"day"`
	UptimePct       float64 `json:"uptimePct"`
	DowntimeMinutes int     `json:"downtimeMinutes"`
	IncidentsCount  int     `json:"incidentsCount"`
}

// UptimeStats holds derived 30-day and 90-day uptime strings.
type UptimeStats struct {
	Uptime30d string  `json:"uptime30d"`
	Uptime90d string  `json:"uptime90d"`
	Avg30d    float64 `json:"avg30d"`
	Avg90d    float64 `json:"avg90d"`
}

// ComponentSummary enriches a ServiceComponent with 90-day daily uptime strips.
type ComponentSummary struct {
	Name            string        `json:"name"`
	UID             string        `json:"uid"`
	DisplayName     string        `json:"displayName"`
	Group           string        `json:"group"`
	Description     string        `json:"description,omitempty"`
	Status          string        `json:"status"`
	DisplayOrder    int32         `json:"displayOrder"`
	Uptime30d       string        `json:"uptime30d"`
	Uptime90d       string        `json:"uptime90d"`
	ActiveIncidents int32         `json:"activeIncidents"`
	EdgeCluster     string        `json:"edgeCluster,omitempty"`
	EdgeServer      string        `json:"edgeServer,omitempty"`
	InfraInstance   string        `json:"infraInstance,omitempty"`
	DailyUptime     []DailyUptime `json:"dailyUptime"`
}

// GroupSummary groups components under a heading with rolled-up status.
type GroupSummary struct {
	Name       string             `json:"name"`
	Status     string             `json:"status"`
	Components []ComponentSummary `json:"components"`
}

// SummaryKPIs summarizes key health numbers for the workspace.
type SummaryKPIs struct {
	TotalComponents       int    `json:"totalComponents"`
	OperationalComponents int    `json:"operationalComponents"`
	DegradedComponents    int    `json:"degradedComponents"`
	OutageComponents      int    `json:"outageComponents"`
	MaintenanceComponents int    `json:"maintenanceComponents"`
	ActiveIncidents       int    `json:"activeIncidents"`
	ResolvedIncidents     int    `json:"resolvedIncidents"`
	UpcomingMaintenances  int    `json:"upcomingMaintenances"`
	ActiveMaintenances    int    `json:"activeMaintenances"`
	Uptime30d             string `json:"uptime30d"`
	Uptime90d             string `json:"uptime90d"`
}

// IncidentSummary is the wire representation of a StatusIncident in /summary.
type IncidentSummary struct {
	Name               string   `json:"name"`
	UID                string   `json:"uid"`
	Title              string   `json:"title"`
	Impact             string   `json:"impact"`
	Status             string   `json:"status"`
	AffectedComponents []string `json:"affectedComponents"`
	StartedAt          string   `json:"startedAt,omitempty"`
	ResolvedAt         string   `json:"resolvedAt,omitempty"`
	PostmortemSummary  string   `json:"postmortemSummary,omitempty"`
	PostmortemDoc      string   `json:"postmortemDoc,omitempty"`
	PostmortemDocTitle string   `json:"postmortemDocTitle,omitempty"`
	FactoryWorkItem    string   `json:"factoryWorkItem,omitempty"`
	FactoryPipeline    string   `json:"factoryPipeline,omitempty"`
	UpdateCount        int32    `json:"updateCount"`
	LastUpdateAt       string   `json:"lastUpdateAt,omitempty"`
	DurationMinutes    int32    `json:"durationMinutes"`
}

// MaintenanceSummary is the wire representation of a MaintenanceWindow in /summary.
type MaintenanceSummary struct {
	Name               string   `json:"name"`
	UID                string   `json:"uid"`
	Title              string   `json:"title"`
	Description        string   `json:"description,omitempty"`
	AffectedComponents []string `json:"affectedComponents"`
	ScheduledStart     string   `json:"scheduledStart"`
	ScheduledEnd       string   `json:"scheduledEnd"`
	Status             string   `json:"status"`
}

// Summary is the full payload served by GET /summary.
type Summary struct {
	OverallStatus        string               `json:"overallStatus"`
	OverallLabel         string               `json:"overallLabel"`
	GeneratedAt          time.Time            `json:"generatedAt"`
	KPIs                 SummaryKPIs          `json:"kpis"`
	Groups               []GroupSummary       `json:"groups"`
	ActiveIncidents      []IncidentSummary    `json:"activeIncidents"`
	RecentIncidents      []IncidentSummary    `json:"recentIncidents"`
	UpcomingMaintenances []MaintenanceSummary `json:"upcomingMaintenances"`
}

// ValidateComponentStatus checks that status is a known component health value.
func ValidateComponentStatus(status string) error {
	switch status {
	case statusv1alpha1.ComponentOperational,
		statusv1alpha1.ComponentDegraded,
		statusv1alpha1.ComponentPartialOutage,
		statusv1alpha1.ComponentMajorOutage,
		statusv1alpha1.ComponentMaintenance:
		return nil
	default:
		return fmt.Errorf("invalid component status %q: must be one of operational, degraded, partial_outage, major_outage, maintenance", status)
	}
}

// ValidateIncidentImpact checks that impact is a known severity.
func ValidateIncidentImpact(impact string) error {
	switch impact {
	case statusv1alpha1.ImpactNone,
		statusv1alpha1.ImpactMinor,
		statusv1alpha1.ImpactMajor,
		statusv1alpha1.ImpactCritical:
		return nil
	default:
		return fmt.Errorf("invalid incident impact %q: must be one of none, minor, major, critical", impact)
	}
}

// ValidateIncidentStatus checks that status is a known incident lifecycle phase.
func ValidateIncidentStatus(status string) error {
	switch status {
	case statusv1alpha1.IncidentInvestigating,
		statusv1alpha1.IncidentIdentified,
		statusv1alpha1.IncidentMonitoring,
		statusv1alpha1.IncidentResolved:
		return nil
	default:
		return fmt.Errorf("invalid incident status %q: must be one of investigating, identified, monitoring, resolved", status)
	}
}

// ValidateMaintenanceStatus checks that status is a known maintenance state.
func ValidateMaintenanceStatus(status string) error {
	switch status {
	case statusv1alpha1.MaintenanceScheduled,
		statusv1alpha1.MaintenanceInProgress,
		statusv1alpha1.MaintenanceCompleted,
		statusv1alpha1.MaintenanceCancelled:
		return nil
	default:
		return fmt.Errorf("invalid maintenance status %q: must be one of scheduled, in_progress, completed, cancelled", status)
	}
}

// ValidateUptimeSample validates a daily uptime sample.
func ValidateUptimeSample(day string, uptimePct float64, downtimeMinutes, incidentsCount int) (string, error) {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(day))
	if err != nil {
		return "", fmt.Errorf("invalid day %q: expected YYYY-MM-DD", day)
	}
	if math.IsNaN(uptimePct) || math.IsInf(uptimePct, 0) || uptimePct < 0 || uptimePct > 100 {
		return "", fmt.Errorf("uptimePct must be between 0 and 100, got %v", uptimePct)
	}
	if downtimeMinutes < 0 {
		return "", fmt.Errorf("downtimeMinutes must be >= 0, got %d", downtimeMinutes)
	}
	if incidentsCount < 0 {
		return "", fmt.Errorf("incidentsCount must be >= 0, got %d", incidentsCount)
	}
	return parsed.Format("2006-01-02"), nil
}

// ComponentStatusSeverity ranks component states from healthiest (0) to worst (4).
func ComponentStatusSeverity(status string) int {
	switch status {
	case statusv1alpha1.ComponentMajorOutage:
		return 4
	case statusv1alpha1.ComponentPartialOutage:
		return 3
	case statusv1alpha1.ComponentDegraded:
		return 2
	case statusv1alpha1.ComponentMaintenance:
		return 1
	default:
		return 0
	}
}

// RollupStatus computes the worst status across a list of component states.
func RollupStatus(statuses []string) string {
	best := statusv1alpha1.ComponentOperational
	bestRank := 0
	for _, s := range statuses {
		if r := ComponentStatusSeverity(s); r > bestRank {
			best = s
			bestRank = r
		}
	}
	return best
}

// OverallStatusLabel turns a rolled-up status into an executive banner title.
func OverallStatusLabel(status string) string {
	switch status {
	case statusv1alpha1.ComponentMajorOutage:
		return "Major system outage"
	case statusv1alpha1.ComponentPartialOutage:
		return "Partial system outage"
	case statusv1alpha1.ComponentDegraded:
		return "Degraded system performance"
	case statusv1alpha1.ComponentMaintenance:
		return "Scheduled maintenance in progress"
	default:
		return "All systems operational"
	}
}

// FormatUptime formats a percentage with 3 decimals (e.g. "99.982%").
func FormatUptime(pct float64) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return fmt.Sprintf("%.3f%%", pct)
}

// AverageUptime computes the arithmetic mean of daily uptime percentages.
// Returns 100 when there are no samples.
func AverageUptime(samples []DailyUptime) float64 {
	if len(samples) == 0 {
		return 100
	}
	var sum float64
	for _, s := range samples {
		sum += s.UptimePct
	}
	return math.Round((sum/float64(len(samples)))*1000) / 1000
}

// ComputeUptimeStats computes trailing 30-day and 90-day uptime statistics
// relative to ref (UTC date).
func ComputeUptimeStats(samples []DailyUptime, ref time.Time) UptimeStats {
	refDay := time.Date(ref.UTC().Year(), ref.UTC().Month(), ref.UTC().Day(), 0, 0, 0, 0, time.UTC)
	cutoff30 := refDay.AddDate(0, 0, -29).Format("2006-01-02")
	cutoff90 := refDay.AddDate(0, 0, -89).Format("2006-01-02")

	var s30, s90 []DailyUptime
	for _, s := range samples {
		if s.Day >= cutoff90 {
			s90 = append(s90, s)
		}
		if s.Day >= cutoff30 {
			s30 = append(s30, s)
		}
	}
	avg30 := AverageUptime(s30)
	avg90 := AverageUptime(s90)
	return UptimeStats{
		Uptime30d: FormatUptime(avg30),
		Uptime90d: FormatUptime(avg90),
		Avg30d:    avg30,
		Avg90d:    avg90,
	}
}

// DurationMinutes computes elapsed or total incident duration in whole minutes.
// Uses resolvedAt when set, otherwise falls back to endRef (e.g. lastUpdateAt or now).
func DurationMinutes(startedAt, resolvedAt *time.Time, endRef time.Time) int32 {
	if startedAt == nil || startedAt.IsZero() {
		return 0
	}
	end := endRef
	if resolvedAt != nil && !resolvedAt.IsZero() {
		end = *resolvedAt
	}
	if end.IsZero() || !end.After(*startedAt) {
		return 0
	}
	return int32(math.Floor(end.Sub(*startedAt).Minutes()))
}

// EffectiveComponentStatus returns a defaulted component status.
func EffectiveComponentStatus(status string) string {
	if status == "" {
		return statusv1alpha1.ComponentOperational
	}
	return status
}

// EffectiveGroup returns a defaulted component group.
func EffectiveGroup(group string) string {
	if strings.TrimSpace(group) == "" {
		return DefaultGroup
	}
	return strings.TrimSpace(group)
}

// EffectiveIncidentStatus returns a defaulted incident status.
func EffectiveIncidentStatus(status string) string {
	if status == "" {
		return statusv1alpha1.IncidentInvestigating
	}
	return status
}

// EffectiveIncidentImpact returns a defaulted incident impact.
func EffectiveIncidentImpact(impact string) string {
	if impact == "" {
		return statusv1alpha1.ImpactMinor
	}
	return impact
}

// EffectiveMaintenanceStatus returns a defaulted maintenance status.
func EffectiveMaintenanceStatus(status string) string {
	if status == "" {
		return statusv1alpha1.MaintenanceScheduled
	}
	return status
}

// BuildSummary assembles the executive /summary payload from workspace CRs and
// preloaded 90-day uptime rows grouped by component UID.
func BuildSummary(
	now time.Time,
	components []statusv1alpha1.ServiceComponent,
	incidents []statusv1alpha1.StatusIncident,
	maintenances []statusv1alpha1.MaintenanceWindow,
	uptimeByUID map[string][]DailyUptime,
) Summary {
	now = now.UTC()

	// Count active incidents per component name and split active vs recent resolved.
	activeIncCount := map[string]int32{}
	activeIncs := []IncidentSummary{}
	resolvedIncs := []IncidentSummary{}
	for _, inc := range incidents {
		status := EffectiveIncidentStatus(inc.Spec.Status)
		item := toIncidentSummary(inc, now)
		if status == statusv1alpha1.IncidentResolved {
			resolvedIncs = append(resolvedIncs, item)
		} else {
			activeIncs = append(activeIncs, item)
			for _, name := range inc.Spec.AffectedComponents {
				activeIncCount[name]++
			}
		}
	}
	sort.Slice(activeIncs, func(i, j int) bool {
		if activeIncs[i].StartedAt != activeIncs[j].StartedAt {
			return activeIncs[i].StartedAt > activeIncs[j].StartedAt
		}
		return activeIncs[i].Name < activeIncs[j].Name
	})
	sort.Slice(resolvedIncs, func(i, j int) bool {
		if resolvedIncs[i].ResolvedAt != resolvedIncs[j].ResolvedAt {
			return resolvedIncs[i].ResolvedAt > resolvedIncs[j].ResolvedAt
		}
		return resolvedIncs[i].Name < resolvedIncs[j].Name
	})
	if len(resolvedIncs) > 10 {
		resolvedIncs = resolvedIncs[:10]
	}

	// Build grouped components and aggregate KPIs.
	groupMap := map[string][]ComponentSummary{}
	groupOrder := []string{}
	allStatuses := make([]string, 0, len(components))
	var kpis SummaryKPIs
	var avg30Sum, avg90Sum float64
	kpis.TotalComponents = len(components)

	for _, comp := range components {
		st := EffectiveComponentStatus(comp.Spec.Status)
		grp := EffectiveGroup(comp.Spec.Group)
		allStatuses = append(allStatuses, st)
		switch st {
		case statusv1alpha1.ComponentOperational:
			kpis.OperationalComponents++
		case statusv1alpha1.ComponentDegraded:
			kpis.DegradedComponents++
		case statusv1alpha1.ComponentPartialOutage, statusv1alpha1.ComponentMajorOutage:
			kpis.OutageComponents++
		case statusv1alpha1.ComponentMaintenance:
			kpis.MaintenanceComponents++
		}

		samples := uptimeByUID[string(comp.UID)]
		stats := ComputeUptimeStats(samples, now)
		avg30Sum += stats.Avg30d
		avg90Sum += stats.Avg90d

		if samples == nil {
			samples = []DailyUptime{}
		}
		activeCnt := activeIncCount[comp.Name]
		if activeCnt == 0 && comp.Status.ActiveIncidents > 0 {
			activeCnt = comp.Status.ActiveIncidents
		}

		cs := ComponentSummary{
			Name:            comp.Name,
			UID:             string(comp.UID),
			DisplayName:     comp.Spec.DisplayName,
			Group:           grp,
			Description:     comp.Spec.Description,
			Status:          st,
			DisplayOrder:    comp.Spec.DisplayOrder,
			Uptime30d:       stats.Uptime30d,
			Uptime90d:       stats.Uptime90d,
			ActiveIncidents: activeCnt,
			EdgeCluster:     comp.Annotations[AnnotationEdgeCluster],
			EdgeServer:      comp.Annotations[AnnotationEdgeServer],
			InfraInstance:   comp.Annotations[AnnotationInfraInstance],
			DailyUptime:     samples,
		}
		if cs.DisplayName == "" {
			cs.DisplayName = comp.Name
		}
		if _, exists := groupMap[grp]; !exists {
			groupOrder = append(groupOrder, grp)
		}
		groupMap[grp] = append(groupMap[grp], cs)
	}

	sort.Strings(groupOrder)
	groups := make([]GroupSummary, 0, len(groupOrder))
	for _, gName := range groupOrder {
		items := groupMap[gName]
		sort.Slice(items, func(i, j int) bool {
			if items[i].DisplayOrder != items[j].DisplayOrder {
				return items[i].DisplayOrder < items[j].DisplayOrder
			}
			return items[i].DisplayName < items[j].DisplayName
		})
		gStatuses := make([]string, len(items))
		for i, it := range items {
			gStatuses[i] = it.Status
		}
		groups = append(groups, GroupSummary{
			Name:       gName,
			Status:     RollupStatus(gStatuses),
			Components: items,
		})
	}

	// Upcoming / active maintenances.
	upcoming := []MaintenanceSummary{}
	for _, mw := range maintenances {
		st := EffectiveMaintenanceStatus(mw.Spec.Status)
		if st == statusv1alpha1.MaintenanceInProgress {
			kpis.ActiveMaintenances++
		} else if st == statusv1alpha1.MaintenanceScheduled {
			kpis.UpcomingMaintenances++
		} else {
			continue
		}
		aff := mw.Spec.AffectedComponents
		if aff == nil {
			aff = []string{}
		}
		upcoming = append(upcoming, MaintenanceSummary{
			Name:               mw.Name,
			UID:                string(mw.UID),
			Title:              mw.Spec.Title,
			Description:        mw.Spec.Description,
			AffectedComponents: aff,
			ScheduledStart:     mw.Spec.ScheduledStart.UTC().Format(time.RFC3339),
			ScheduledEnd:       mw.Spec.ScheduledEnd.UTC().Format(time.RFC3339),
			Status:             st,
		})
	}
	sort.Slice(upcoming, func(i, j int) bool {
		return upcoming[i].ScheduledStart < upcoming[j].ScheduledStart
	})

	kpis.ActiveIncidents = len(activeIncs)
	kpis.ResolvedIncidents = len(incidents) - len(activeIncs)
	if len(components) > 0 {
		kpis.Uptime30d = FormatUptime(avg30Sum / float64(len(components)))
		kpis.Uptime90d = FormatUptime(avg90Sum / float64(len(components)))
	} else {
		kpis.Uptime30d = FormatUptime(100)
		kpis.Uptime90d = FormatUptime(100)
	}

	overall := RollupStatus(allStatuses)
	if overall == statusv1alpha1.ComponentOperational && kpis.ActiveMaintenances > 0 {
		overall = statusv1alpha1.ComponentMaintenance
	}

	return Summary{
		OverallStatus:        overall,
		OverallLabel:         OverallStatusLabel(overall),
		GeneratedAt:          now,
		KPIs:                 kpis,
		Groups:               groups,
		ActiveIncidents:      activeIncs,
		RecentIncidents:      resolvedIncs,
		UpcomingMaintenances: upcoming,
	}
}

func toIncidentSummary(inc statusv1alpha1.StatusIncident, now time.Time) IncidentSummary {
	aff := inc.Spec.AffectedComponents
	if aff == nil {
		aff = []string{}
	}
	var startedPtr, resolvedPtr *time.Time
	startedStr, resolvedStr, lastUpdateStr := "", "", ""
	if inc.Spec.StartedAt != nil && !inc.Spec.StartedAt.IsZero() {
		t := inc.Spec.StartedAt.UTC()
		startedPtr = &t
		startedStr = t.Format(time.RFC3339)
	} else if !inc.CreationTimestamp.IsZero() {
		t := inc.CreationTimestamp.UTC()
		startedPtr = &t
		startedStr = t.Format(time.RFC3339)
	}
	if inc.Spec.ResolvedAt != nil && !inc.Spec.ResolvedAt.IsZero() {
		t := inc.Spec.ResolvedAt.UTC()
		resolvedPtr = &t
		resolvedStr = t.Format(time.RFC3339)
	}
	if inc.Status.LastUpdateAt != nil && !inc.Status.LastUpdateAt.IsZero() {
		lastUpdateStr = inc.Status.LastUpdateAt.UTC().Format(time.RFC3339)
	}
	dur := inc.Status.DurationMinutes
	if dur == 0 || EffectiveIncidentStatus(inc.Spec.Status) != statusv1alpha1.IncidentResolved {
		dur = DurationMinutes(startedPtr, resolvedPtr, now)
	}
	return IncidentSummary{
		Name:               inc.Name,
		UID:                string(inc.UID),
		Title:              inc.Spec.Title,
		Impact:             EffectiveIncidentImpact(inc.Spec.Impact),
		Status:             EffectiveIncidentStatus(inc.Spec.Status),
		AffectedComponents: aff,
		StartedAt:          startedStr,
		ResolvedAt:         resolvedStr,
		PostmortemSummary:  inc.Spec.PostmortemSummary,
		PostmortemDoc:      inc.Annotations[AnnotationPostmortemDoc],
		PostmortemDocTitle: inc.Annotations[AnnotationPostmortemTitle],
		FactoryWorkItem:    inc.Annotations[AnnotationFactoryWorkItem],
		FactoryPipeline:    inc.Annotations[AnnotationFactoryPipeline],
		UpdateCount:        inc.Status.UpdateCount,
		LastUpdateAt:       lastUpdateStr,
		DurationMinutes:    dur,
	}
}
