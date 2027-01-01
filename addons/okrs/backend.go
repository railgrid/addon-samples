/*
Copyright 2026 The Railgrid Contrib Authors.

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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/okrs"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := requireVerb(r.Context(), call, cyclesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, objectivesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, keyResultsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildOverview(r.Context(), db, call)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := requireVerb(r.Context(), call, cyclesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, probeIntegrations(r.Context(), call.Workspace))
			},
		},
		{
			Name: "alignment",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := requireVerb(r.Context(), call, cyclesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, objectivesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, keyResultsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				cycleFilter := r.URL.Query().Get("cycle")
				out, err := buildAlignment(r.Context(), db, call, cycleFilter)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "checkins",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				krName := strings.TrimSpace(r.URL.Query().Get("kr"))
				objName := strings.TrimSpace(r.URL.Query().Get("objective"))
				if objName != "" {
					if err := requireVerb(r.Context(), call, objectivesGVR, objName, "get"); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
				}
				if krName != "" {
					if err := requireVerb(r.Context(), call, keyResultsGVR, krName, "get"); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
				}
				if objName != "" && krName != "" {
					kr, err := getKeyResult(r.Context(), call, krName)
					if err != nil {
						writeActionError(w, r, err)
						return
					}
					if kr.Spec.ObjectiveRef != objName {
						addon.Fail(w, http.StatusBadRequest, "BadInput", fmt.Sprintf("key result %q does not belong to objective %q", krName, objName))
						return
					}
				}
				if objName == "" && krName == "" {
					if err := requireVerb(r.Context(), call, keyResultsGVR, "", "list"); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
				}
				limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
				if limit <= 0 || limit > 500 {
					limit = 50
				}
				rows, err := okrs.ListCheckins(r.Context(), db.Workspace(call.Cluster), okrs.CheckinFilter{
					KRName:        krName,
					ObjectiveName: objName,
					Limit:         limit,
				})
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"checkins": rows})
			},
		},
	}
}

type cycleBrief struct {
	Name           string `json:"name"`
	DisplayName    string `json:"displayName"`
	StartsAt       string `json:"startsAt"`
	EndsAt         string `json:"endsAt"`
	State          string `json:"state"`
	Description    string `json:"description,omitempty"`
	ElapsedPct     int    `json:"elapsedPct"`
	ObjectiveCount int    `json:"objectiveCount"`
	KeyResultCount int    `json:"keyResultCount"`
	AvgProgressPct int    `json:"avgProgressPct"`
	AtRiskCount    int    `json:"atRiskCount"`
}

type teamSummary struct {
	Team           string `json:"team"`
	ObjectiveCount int    `json:"objectiveCount"`
	KeyResultCount int    `json:"keyResultCount"`
	AvgProgressPct int    `json:"avgProgressPct"`
	AtRiskCount    int    `json:"atRiskCount"`
}

func buildOverview(ctx context.Context, db *database.DB, call addon.Call) (map[string]any, error) {
	cycles, err := listCycles(ctx, call)
	if err != nil {
		return nil, err
	}
	objs, err := listObjectives(ctx, call)
	if err != nil {
		return nil, err
	}
	krs, err := listKeyResults(ctx, call)
	if err != nil {
		return nil, err
	}
	checkins7d, err := okrs.CountCheckinsSince(ctx, db.Workspace(call.Cluster), time.Now().UTC().Add(-7*24*time.Hour))
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	cycleSummaries := buildCycleBriefs(cycles, objs, krs, now)

	var active *cycleBrief
	for i := range cycleSummaries {
		if cycleSummaries[i].State == okrv1alpha1.CycleStateActive {
			active = &cycleSummaries[i]
			break
		}
	}
	if active == nil && len(cycleSummaries) > 0 {
		active = &cycleSummaries[0]
	}

	activeCycleName := ""
	activeCycleProgress := 0
	elapsedPct := 0
	if active != nil {
		activeCycleName = active.Name
		activeCycleProgress = active.AvgProgressPct
		elapsedPct = active.ElapsedPct
	}

	krsByObj := map[string][]okrs.WeightedKR{}
	activeKRSummaries := []okrs.KeyResultSummary{}
	atRiskTotal := 0
	for _, kr := range krs {
		if activeCycleName != "" && kr.Spec.CycleRef != activeCycleName {
			continue
		}
		p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
		st := okrs.DeriveStatus(p, elapsedPct)
		if st == okrv1alpha1.KRStatusAtRisk || st == okrv1alpha1.KRStatusBehind {
			atRiskTotal++
		}
		w := int(kr.Spec.Weight)
		if w <= 0 {
			w = 1
		}
		conf := kr.Spec.Confidence
		if conf == "" {
			conf = okrv1alpha1.ConfidenceMedium
		}
		activeKRSummaries = append(activeKRSummaries, okrs.KeyResultSummary{
			Name:         kr.Name,
			ObjectiveRef: kr.Spec.ObjectiveRef,
			CycleRef:     kr.Spec.CycleRef,
			ProgressPct:  p,
			Status:       st,
			Confidence:   conf,
			Weight:       int32(w),
		})
		krsByObj[kr.Spec.ObjectiveRef] = append(krsByObj[kr.Spec.ObjectiveRef], okrs.WeightedKR{ProgressPct: p, Weight: w, Confidence: conf})
	}

	type teamAcc struct {
		objs, krs, sum, atRisk int
	}
	teams := map[string]*teamAcc{}
	activeObjCount := 0
	for _, o := range objs {
		if o.Spec.State == okrv1alpha1.ObjectiveStateCancelled {
			continue
		}
		if activeCycleName != "" && o.Spec.CycleRef != activeCycleName {
			continue
		}
		activeObjCount++
		tName := o.Spec.Team
		if tName == "" {
			tName = "Unassigned"
		}
		acc := teams[tName]
		if acc == nil {
			acc = &teamAcc{}
			teams[tName] = acc
		}
		acc.objs++
		acc.krs += len(krsByObj[o.Name])
		acc.sum += okrs.RollupObjectiveProgress(krsByObj[o.Name])
		if o.Spec.State == okrv1alpha1.ObjectiveStateAtRisk || o.Spec.State == okrv1alpha1.ObjectiveStateBehind {
			acc.atRisk++
			atRiskTotal++
		}
	}

	teamList := make([]teamSummary, 0, len(teams))
	for name, acc := range teams {
		avg := 0
		if acc.objs > 0 {
			avg = (acc.sum + acc.objs/2) / acc.objs
		}
		teamList = append(teamList, teamSummary{
			Team:           name,
			ObjectiveCount: acc.objs,
			KeyResultCount: acc.krs,
			AvgProgressPct: avg,
			AtRiskCount:    acc.atRisk,
		})
	}
	sort.Slice(teamList, func(i, j int) bool { return teamList[i].Team < teamList[j].Team })

	confDist := okrs.ComputeConfidenceDistribution(activeKRSummaries)
	statusDist := okrs.ComputeStatusDistribution(activeKRSummaries)
	var trajectory []okrs.PacePoint
	if active != nil {
		var cycleCheckins []okrs.Checkin
		if db != nil {
			if rows, cErr := okrs.ListCheckins(ctx, db.Workspace(call.Cluster), okrs.CheckinFilter{Limit: 250}); cErr == nil {
				cycleKRs := map[string]bool{}
				for _, kr := range activeKRSummaries {
					cycleKRs[kr.Name] = true
				}
				for _, row := range rows {
					if cycleKRs[row.KRName] {
						cycleCheckins = append(cycleCheckins, row)
					}
				}
			}
		}
		trajectory = okrs.BuildPaceTrajectory(active.StartsAt, active.EndsAt, activeCycleProgress, cycleCheckins, now)
	}

	return map[string]any{
		"activeCycle":            active,
		"activeCycleProgressPct": activeCycleProgress,
		"elapsedPct":             elapsedPct,
		"objectiveCount":         len(objs),
		"activeObjectiveCount":   activeObjCount,
		"keyResultCount":         len(krs),
		"atRiskCount":            atRiskTotal,
		"checkinsLast7d":         checkins7d,
		"confidenceDistribution": confDist,
		"statusDistribution":     statusDist,
		"paceTrajectory":         trajectory,
		"teamBreakdown":          teamList,
		"cycles":                 cycleSummaries,
	}, nil
}

func buildAlignment(ctx context.Context, db *database.DB, call addon.Call, cycleFilter string) (map[string]any, error) {
	cycles, err := listCycles(ctx, call)
	if err != nil {
		return nil, err
	}
	objs, err := listObjectives(ctx, call)
	if err != nil {
		return nil, err
	}
	krs, err := listKeyResults(ctx, call)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	cycleSummaries := buildCycleBriefs(cycles, objs, krs, now)

	selected := cycleFilter
	if selected == "" {
		for _, c := range cycleSummaries {
			if c.State == okrv1alpha1.CycleStateActive {
				selected = c.Name
				break
			}
		}
		if selected == "" && len(cycleSummaries) > 0 {
			selected = cycleSummaries[0].Name
		}
	}

	var selectedBrief *cycleBrief
	elapsedPct := 0
	for i := range cycleSummaries {
		if cycleSummaries[i].Name == selected {
			elapsedPct = cycleSummaries[i].ElapsedPct
			selectedBrief = &cycleSummaries[i]
			break
		}
	}

	krSummaries := make([]okrs.KeyResultSummary, 0, len(krs))
	krsByObj := map[string][]okrs.WeightedKR{}
	for _, kr := range krs {
		if selected != "" && kr.Spec.CycleRef != selected {
			continue
		}
		p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
		st := okrs.DeriveStatus(p, elapsedPct)
		w := kr.Spec.Weight
		if w <= 0 {
			w = 1
		}
		conf := kr.Spec.Confidence
		if conf == "" {
			conf = okrv1alpha1.ConfidenceMedium
		}
		var last *time.Time
		if kr.Status.LastCheckinAt != nil {
			t := kr.Status.LastCheckinAt.Time.UTC()
			last = &t
		}
		krSummaries = append(krSummaries, okrs.KeyResultSummary{
			Name:          kr.Name,
			UID:           string(kr.UID),
			Title:         kr.Spec.Title,
			ObjectiveRef:  kr.Spec.ObjectiveRef,
			CycleRef:      kr.Spec.CycleRef,
			Owner:         kr.Spec.Owner,
			MetricType:    kr.Spec.MetricType,
			StartValue:    kr.Spec.StartValue,
			TargetValue:   kr.Spec.TargetValue,
			CurrentValue:  kr.Spec.CurrentValue,
			Weight:        w,
			Confidence:    conf,
			ProgressPct:   p,
			Status:        st,
			CheckinCount:  kr.Status.CheckinCount,
			LastCheckinAt: last,
		})
		krsByObj[kr.Spec.ObjectiveRef] = append(krsByObj[kr.Spec.ObjectiveRef], okrs.WeightedKR{ProgressPct: p, Weight: int(w), Confidence: conf})
	}

	objSummaries := make([]okrs.ObjectiveSummary, 0, len(objs))
	for _, o := range objs {
		if selected != "" && o.Spec.CycleRef != selected {
			continue
		}
		wkrs := krsByObj[o.Name]
		var last *time.Time
		if o.Status.LastCheckinAt != nil {
			t := o.Status.LastCheckinAt.Time.UTC()
			last = &t
		}
		level := o.Spec.Level
		if level == "" {
			level = okrv1alpha1.ObjectiveLevelTeam
		}
		state := o.Spec.State
		if state == "" {
			state = okrv1alpha1.ObjectiveStateOnTrack
		}
		objSummaries = append(objSummaries, okrs.ObjectiveSummary{
			Name:               o.Name,
			UID:                string(o.UID),
			Title:              o.Spec.Title,
			Description:        o.Spec.Description,
			CycleRef:           o.Spec.CycleRef,
			ParentObjectiveRef: o.Spec.ParentObjectiveRef,
			Owner:              o.Spec.Owner,
			Team:               o.Spec.Team,
			Level:              level,
			State:              state,
			ProgressPct:        okrs.RollupObjectiveProgress(wkrs),
			Confidence:         okrs.RollupConfidence(wkrs),
			KeyResultCount:     len(wkrs),
			LastCheckinAt:      last,
		})
	}

	tree := okrs.BuildAlignmentTree(objSummaries, krSummaries)
	confDist := okrs.ComputeConfidenceDistribution(krSummaries)
	statusDist := okrs.ComputeStatusDistribution(krSummaries)
	var trajectory []okrs.PacePoint
	if selectedBrief != nil {
		var cycleCheckins []okrs.Checkin
		if db != nil {
			if rows, cErr := okrs.ListCheckins(ctx, db.Workspace(call.Cluster), okrs.CheckinFilter{Limit: 250}); cErr == nil {
				cycleKRs := map[string]bool{}
				for _, kr := range krSummaries {
					cycleKRs[kr.Name] = true
				}
				for _, row := range rows {
					if cycleKRs[row.KRName] {
						cycleCheckins = append(cycleCheckins, row)
					}
				}
			}
		}
		trajectory = okrs.BuildPaceTrajectory(selectedBrief.StartsAt, selectedBrief.EndsAt, selectedBrief.AvgProgressPct, cycleCheckins, now)
	}
	return map[string]any{
		"cycle":                  selected,
		"elapsedPct":             elapsedPct,
		"cycles":                 cycleSummaries,
		"tree":                   tree,
		"confidenceDistribution": confDist,
		"statusDistribution":     statusDist,
		"paceTrajectory":         trajectory,
		"summary": map[string]any{
			"objectiveCount": len(objSummaries),
			"keyResultCount": len(krSummaries),
		},
	}, nil
}

func buildCycleBriefs(cycles []okrv1alpha1.Cycle, objs []okrv1alpha1.Objective, krs []okrv1alpha1.KeyResult, now time.Time) []cycleBrief {
	out := make([]cycleBrief, 0, len(cycles))
	for _, c := range cycles {
		elapsed := okrs.CycleElapsedPct(c.Spec.StartsAt, c.Spec.EndsAt, now)
		krsByObj := map[string][]okrs.WeightedKR{}
		krCount := 0
		atRisk := 0
		for _, kr := range krs {
			if kr.Spec.CycleRef != c.Name {
				continue
			}
			krCount++
			p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
			st := okrs.DeriveStatus(p, elapsed)
			if st == okrv1alpha1.KRStatusAtRisk || st == okrv1alpha1.KRStatusBehind {
				atRisk++
			}
			w := int(kr.Spec.Weight)
			if w <= 0 {
				w = 1
			}
			krsByObj[kr.Spec.ObjectiveRef] = append(krsByObj[kr.Spec.ObjectiveRef], okrs.WeightedKR{ProgressPct: p, Weight: w})
		}
		objCount := 0
		sum := 0
		for _, o := range objs {
			if o.Spec.CycleRef != c.Name || o.Spec.State == okrv1alpha1.ObjectiveStateCancelled {
				continue
			}
			objCount++
			sum += okrs.RollupObjectiveProgress(krsByObj[o.Name])
			if o.Spec.State == okrv1alpha1.ObjectiveStateAtRisk || o.Spec.State == okrv1alpha1.ObjectiveStateBehind {
				atRisk++
			}
		}
		avg := 0
		if objCount > 0 {
			avg = (sum + objCount/2) / objCount
		}
		state := c.Spec.State
		if state == "" {
			state = okrv1alpha1.CycleStateActive
		}
		out = append(out, cycleBrief{
			Name:           c.Name,
			DisplayName:    c.Spec.DisplayName,
			StartsAt:       c.Spec.StartsAt,
			EndsAt:         c.Spec.EndsAt,
			State:          state,
			Description:    c.Spec.Description,
			ElapsedPct:     elapsed,
			ObjectiveCount: objCount,
			KeyResultCount: krCount,
			AvgProgressPct: avg,
			AtRiskCount:    atRisk,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartsAt != out[j].StartsAt {
			return out[i].StartsAt > out[j].StartsAt
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		var vErr *verbcall.Error
		if errors.As(err, &vErr) {
			status := vErr.Status
			if status < 400 || status >= 600 {
				status = http.StatusBadGateway
			}
			code := strings.TrimSpace(vErr.Code)
			if code == "" {
				code = "UpstreamError"
			}
			addon.Fail(w, status, code, vErr.Message)
			return
		}
		if apierrors.IsForbidden(err) {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		if apierrors.IsNotFound(err) {
			addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
			return
		}
		if apierrors.IsBadRequest(err) || apierrors.IsInvalid(err) {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
	}
	klog.FromContext(r.Context()).Error(err, "Backend request failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's backend cannot serve this now; try again shortly")
}
