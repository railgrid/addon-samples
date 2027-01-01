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

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/onboarding"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, plansGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildOverview(r.Context(), db, call, time.Now().UTC())
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "journey-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if call.Name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "journey name is required in path")
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, plansGVR, "", "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, statusCode, code, err := buildJourneyDetail(r.Context(), db, call, call.Name, time.Now().UTC())
				if err != nil {
					if statusCode == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, statusCode, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "tasks",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				limit, _ := strconv.Atoi(q.Get("limit"))
				overdue := q.Get("overdue") == "true" || q.Get("overdue") == "1"
				filter := onboarding.TaskFilter{
					JourneyName: q.Get("journey"),
					Status:      q.Get("status"),
					Phase:       q.Get("phase"),
					Assignee:    q.Get("assignee"),
					OverdueOnly: overdue,
					Search:      q.Get("search"),
					Today:       onboarding.TodayUTC(time.Now().UTC()),
					Limit:       limit,
				}
				tasks, err := onboarding.ListAll(r.Context(), db.Workspace(call.Cluster), filter)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{
					"today": onboarding.FormatDate(filter.Today),
					"tasks": tasks,
				})
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, buildIntegrations(r.Context(), call))
			},
		},
		{
			Name: "export",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				journeys, err := listJourneys(r.Context(), call)
				if err != nil {
					addon.Fail(w, http.StatusBadGateway, "UpstreamError", err.Error())
					return
				}
				today := onboarding.TodayUTC(time.Now().UTC())
				grouped, err := onboarding.ListAllGroupedByJourney(r.Context(), db.Workspace(call.Cluster), today)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				csvBytes, err := onboarding.BuildCSV(journeys, grouped, today)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="onboarding-export-%s.csv"`, onboarding.FormatDate(today)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(csvBytes)
			},
		},
	}
}

type kindBreakdown struct {
	Kind           string `json:"kind"`
	JourneyCount   int32  `json:"journeyCount"`
	ActiveCount    int32  `json:"activeCount"`
	CompletedCount int32  `json:"completedCount"`
	AvgProgressBps int64  `json:"avgProgressBps"`
}

type journeySummary struct {
	Name               string `json:"name"`
	PlanRef            string `json:"planRef"`
	SubjectName        string `json:"subjectName"`
	SubjectEmail       string `json:"subjectEmail,omitempty"`
	Kind               string `json:"kind"`
	Department         string `json:"department,omitempty"`
	ManagerEmail       string `json:"managerEmail,omitempty"`
	BuddyEmail         string `json:"buddyEmail,omitempty"`
	StartDate          string `json:"startDate"`
	TargetDate         string `json:"targetDate,omitempty"`
	State              string `json:"state"`
	Health             string `json:"health"`
	TotalTasks         int32  `json:"totalTasks"`
	CompletedTasks     int32  `json:"completedTasks"`
	SkippedTasks       int32  `json:"skippedTasks"`
	PendingTasks       int32  `json:"pendingTasks"`
	OverdueTasks       int32  `json:"overdueTasks"`
	RequiredOverdue    int32  `json:"requiredOverdue"`
	DueWithin7Days     int32  `json:"dueWithin7Days"`
	RequiredRemaining  int32  `json:"requiredRemaining"`
	ProgressBps        int64  `json:"progressBps"`
	WelcomeDocRef      string `json:"welcomeDocRef,omitempty"`
	SandboxInstanceRef string `json:"sandboxInstanceRef,omitempty"`
	RepositoryRef      string `json:"repositoryRef,omitempty"`
	CRMAccountRef      string `json:"crmAccountRef,omitempty"`
}

type cohortSummary struct {
	Cohort            string `json:"cohort"`
	Label             string `json:"label"`
	JourneyCount      int32  `json:"journeyCount"`
	CompletedCount    int32  `json:"completedCount"`
	AvgProgressBps    int64  `json:"avgProgressBps"`
	CompletionRateBps int64  `json:"completionRateBps"`
}

type overviewPhaseSummary struct {
	Phase          string `json:"phase"`
	Label          string `json:"label"`
	TotalTasks     int32  `json:"totalTasks"`
	CompletedTasks int32  `json:"completedTasks"`
	SkippedTasks   int32  `json:"skippedTasks"`
	PendingTasks   int32  `json:"pendingTasks"`
	OverdueTasks   int32  `json:"overdueTasks"`
	ProgressBps    int64  `json:"progressBps"`
}

func formatCohortLabel(ym string) string {
	if len(ym) != 7 {
		return ym
	}
	t, err := time.Parse("2006-01", ym)
	if err != nil {
		return ym
	}
	return t.Format("Jan 2006")
}

func buildOverview(ctx context.Context, db *database.DB, call addon.Call, now time.Time) (map[string]any, error) {
	today := onboarding.TodayUTC(now)
	plans, err := listPlans(ctx, call)
	if err != nil {
		return nil, err
	}
	journeys, err := listJourneys(ctx, call)
	if err != nil {
		return nil, err
	}
	ws := db.Workspace(call.Cluster)
	grouped, err := onboarding.ListAllGroupedByJourney(ctx, ws, today)
	if err != nil {
		return nil, err
	}
	avgVelocityDays, err := onboarding.CompletionVelocity(ctx, ws)
	if err != nil {
		return nil, err
	}

	var activePlans int32
	for _, p := range plans {
		if p.Spec.Active {
			activePlans++
		}
	}

	var activeJourneys, completedJourneys, overdueTasks, dueWithin7d int32
	var onTrackCount, atRiskCount, blockedCount int32
	var totalProgressBps []int64
	var totalOnTimeDone, totalDone int32
	var allTasks []onboarding.Task
	kindBps := make(map[string][]int64)
	kindMap := make(map[string]*kindBreakdown)
	for _, k := range []string{"employee", "customer", "contractor", "partner"} {
		kindMap[k] = &kindBreakdown{Kind: k}
	}
	cohortMap := make(map[string]*cohortSummary)
	cohortBps := make(map[string][]int64)

	summaries := make([]journeySummary, 0, len(journeys))
	var overdueRadar []onboarding.Task

	for _, j := range journeys {
		tasks := grouped[string(j.UID)]
		allTasks = append(allTasks, tasks...)
		metrics := onboarding.SummarizeTasks(tasks, today)
		state := j.Spec.State
		if state == "" {
			state = "active"
		}
		kind := j.Spec.Kind
		if kind == "" {
			kind = "employee"
		}
		health := onboarding.JourneyHealth(metrics, state)
		switch health {
		case "blocked":
			blockedCount++
		case "at_risk":
			atRiskCount++
		default:
			onTrackCount++
		}

		kb, ok := kindMap[kind]
		if !ok {
			kb = &kindBreakdown{Kind: kind}
			kindMap[kind] = kb
		}
		kb.JourneyCount++
		if state == "active" || state == "planned" {
			activeJourneys++
			kb.ActiveCount++
		} else if state == "completed" {
			completedJourneys++
			kb.CompletedCount++
		}
		if len(j.Spec.StartDate) >= 7 {
			ym := j.Spec.StartDate[:7]
			cs, exists := cohortMap[ym]
			if !exists {
				cs = &cohortSummary{Cohort: ym, Label: formatCohortLabel(ym)}
				cohortMap[ym] = cs
			}
			cs.JourneyCount++
			if state == "completed" || (metrics.TotalTasks > 0 && metrics.ProgressBps == 10000) {
				cs.CompletedCount++
			}
			cohortBps[ym] = append(cohortBps[ym], metrics.ProgressBps)
		}

		overdueTasks += metrics.OverdueTasks
		dueWithin7d += metrics.DueWithin7Days
		totalProgressBps = append(totalProgressBps, metrics.ProgressBps)
		kindBps[kind] = append(kindBps[kind], metrics.ProgressBps)
		totalOnTimeDone += metrics.OnTimeDoneCount
		totalDone += metrics.DoneCount

		summaries = append(summaries, journeySummary{
			Name:               j.Name,
			PlanRef:            j.Spec.PlanRef,
			SubjectName:        j.Spec.SubjectName,
			SubjectEmail:       j.Spec.SubjectEmail,
			Kind:               kind,
			Department:         j.Spec.Department,
			ManagerEmail:       j.Spec.ManagerEmail,
			BuddyEmail:         j.Spec.BuddyEmail,
			StartDate:          j.Spec.StartDate,
			TargetDate:         j.Spec.TargetDate,
			State:              state,
			Health:             health,
			TotalTasks:         metrics.TotalTasks,
			CompletedTasks:     metrics.CompletedTasks,
			SkippedTasks:       metrics.SkippedTasks,
			PendingTasks:       metrics.PendingTasks,
			OverdueTasks:       metrics.OverdueTasks,
			RequiredOverdue:    metrics.RequiredOverdue,
			DueWithin7Days:     metrics.DueWithin7Days,
			RequiredRemaining:  metrics.RequiredRemaining,
			ProgressBps:        metrics.ProgressBps,
			WelcomeDocRef:      j.Spec.WelcomeDocRef,
			SandboxInstanceRef: j.Spec.SandboxInstanceRef,
			RepositoryRef:      j.Spec.RepositoryRef,
			CRMAccountRef:      j.Spec.CRMAccountRef,
		})
		for _, t := range tasks {
			if t.IsOverdue {
				overdueRadar = append(overdueRadar, t)
			}
		}
	}

	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].OverdueTasks != summaries[j].OverdueTasks {
			return summaries[i].OverdueTasks > summaries[j].OverdueTasks
		}
		return summaries[i].StartDate > summaries[j].StartDate
	})
	sort.Slice(overdueRadar, func(i, j int) bool {
		if overdueRadar[i].DaysOverdue != overdueRadar[j].DaysOverdue {
			return overdueRadar[i].DaysOverdue > overdueRadar[j].DaysOverdue
		}
		return overdueRadar[i].DueDate < overdueRadar[j].DueDate
	})
	if len(overdueRadar) > 25 {
		overdueRadar = overdueRadar[:25]
	}

	breakdown := make([]kindBreakdown, 0, len(kindMap))
	for _, k := range []string{"employee", "customer", "contractor", "partner"} {
		kb := kindMap[k]
		kb.AvgProgressBps = onboarding.AvgBps(kindBps[k])
		breakdown = append(breakdown, *kb)
	}
	var onTimeBps int64
	if totalDone > 0 {
		onTimeBps = (int64(totalOnTimeDone) * 10000) / int64(totalDone)
	}
	var cohortCompletionRateBps int64
	if len(journeys) > 0 {
		cohortCompletionRateBps = (int64(completedJourneys) * 10000) / int64(len(journeys))
	}

	phaseSums := onboarding.SummarizePhases(allTasks, today)
	phaseBreakdown := make([]overviewPhaseSummary, 0, len(phaseSums))
	for _, ps := range phaseSums {
		phaseBreakdown = append(phaseBreakdown, overviewPhaseSummary{
			Phase:          ps.Phase,
			Label:          phaseLabel(ps.Phase),
			TotalTasks:     ps.TotalTasks,
			CompletedTasks: ps.CompletedTasks,
			SkippedTasks:   ps.SkippedTasks,
			PendingTasks:   ps.PendingTasks,
			OverdueTasks:   ps.OverdueTasks,
			ProgressBps:    ps.ProgressBps,
		})
	}

	cohorts := make([]cohortSummary, 0, len(cohortMap))
	for ym, cs := range cohortMap {
		cs.AvgProgressBps = onboarding.AvgBps(cohortBps[ym])
		if cs.JourneyCount > 0 {
			cs.CompletionRateBps = (int64(cs.CompletedCount) * 10000) / int64(cs.JourneyCount)
		}
		cohorts = append(cohorts, *cs)
	}
	sort.Slice(cohorts, func(i, j int) bool {
		return cohorts[i].Cohort < cohorts[j].Cohort
	})
	if len(cohorts) > 6 {
		cohorts = cohorts[len(cohorts)-6:]
	}

	return map[string]any{
		"today": onboarding.FormatDate(today),
		"kpis": map[string]any{
			"totalJourneys":           len(journeys),
			"activeJourneys":          activeJourneys,
			"completedJourneys":       completedJourneys,
			"completionRateBps":       onboarding.AvgBps(totalProgressBps),
			"cohortCompletionRateBps": cohortCompletionRateBps,
			"onTrackCount":            onTrackCount,
			"atRiskCount":             atRiskCount,
			"blockedCount":            blockedCount,
			"onTimeBps":               onTimeBps,
			"overdueTasks":            overdueTasks,
			"dueWithin7Days":          dueWithin7d,
			"activePlans":             activePlans,
			"totalPlans":              len(plans),
			"avgCompletionDays":       avgVelocityDays,
		},
		"kindBreakdown":   breakdown,
		"phaseBreakdown":  phaseBreakdown,
		"cohortBreakdown": cohorts,
		"activeJourneys":  summaries,
		"overdueRadar":    overdueRadar,
	}, nil
}

type phaseGroup struct {
	Phase          string            `json:"phase"`
	Label          string            `json:"label"`
	TotalTasks     int32             `json:"totalTasks"`
	CompletedTasks int32             `json:"completedTasks"`
	SkippedTasks   int32             `json:"skippedTasks"`
	OverdueTasks   int32             `json:"overdueTasks"`
	ProgressBps    int64             `json:"progressBps"`
	Tasks          []onboarding.Task `json:"tasks"`
}

func phaseLabel(phase string) string {
	switch phase {
	case "pre_start":
		return "Pre-Start"
	case "day_1":
		return "Day 1"
	case "week_1":
		return "Week 1"
	case "day_30":
		return "Day 30"
	case "day_90":
		return "Day 90"
	default:
		return strings.ReplaceAll(phase, "_", " ")
	}
}

func buildJourneyDetail(ctx context.Context, db *database.DB, call addon.Call, name string, now time.Time) (map[string]any, int, string, error) {
	today := onboarding.TodayUTC(now)
	journey, err := getJourney(ctx, call, name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("onboarding journey %q not found", name)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	var plan *onboardingv1alpha1.OnboardingPlan
	if journey.Spec.PlanRef != "" {
		p, err := getPlan(ctx, call, journey.Spec.PlanRef)
		if err == nil {
			plan = p
		}
	}
	tasks, err := onboarding.ListByJourney(ctx, db.Workspace(call.Cluster), string(journey.UID), today)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	metrics := onboarding.SummarizeTasks(tasks, today)

	grouped := make(map[string][]onboarding.Task)
	for _, t := range tasks {
		grouped[t.Phase] = append(grouped[t.Phase], t)
	}
	phases := make([]phaseGroup, 0, len(onboarding.Phases))
	for _, p := range onboarding.Phases {
		pts := grouped[p]
		pm := onboarding.SummarizeTasks(pts, today)
		if pts == nil {
			pts = []onboarding.Task{}
		}
		phases = append(phases, phaseGroup{
			Phase:          p,
			Label:          phaseLabel(p),
			TotalTasks:     pm.TotalTasks,
			CompletedTasks: pm.CompletedTasks,
			SkippedTasks:   pm.SkippedTasks,
			OverdueTasks:   pm.OverdueTasks,
			ProgressBps:    pm.ProgressBps,
			Tasks:          pts,
		})
	}
	health := onboarding.JourneyHealth(metrics, journey.Spec.State)
	return map[string]any{
		"today":   onboarding.FormatDate(today),
		"journey": journey,
		"plan":    plan,
		"metrics": metrics,
		"health":  health,
		"phases":  phases,
		"tasks":   tasks,
	}, http.StatusOK, "", nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

// checkAllowed asks kcp whether the caller may perform verb on resource in the
// workspace. Every verb, endpoint, and MCP tool calls this before acting.
func checkAllowed(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking whether you may %s %s failed: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		if name != "" {
			return errors.New("you may not " + verb + " " + gvr.Resource + "/" + name + " in this workspace")
		}
		return errors.New("you may not " + verb + " " + gvr.Resource + " in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
