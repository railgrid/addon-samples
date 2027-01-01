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
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/okrs"
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "keyresults",
			Name:     "checkin",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in struct {
					Value      *int64 `json:"value"`
					Confidence string `json:"confidence"`
					Note       string `json:"note"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if in.Value == nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "value is required")
					return
				}
				conf, ok := okrs.ValidConfidence(in.Confidence)
				if !ok {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "confidence must be high, medium, or low")
					return
				}
				if err := requireVerb(r.Context(), call, keyResultsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				res, err := performCheckin(r.Context(), db, call, call.Name, *in.Value, in.Confidence, conf, strings.TrimSpace(in.Note))
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "objectives",
			Name:     "update-status",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in struct {
					State string `json:"state"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				state := strings.TrimSpace(in.State)
				if !validObjectiveState(state) {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "state must be one of on_track, at_risk, behind, completed, cancelled")
					return
				}
				if err := requireVerb(r.Context(), call, objectivesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				obj, err := getObjective(r.Context(), call, call.Name)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				obj.Spec.State = state
				updated, err := updateObject(r.Context(), call, objectivesGVR, obj)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{
					"objective": updated.GetName(),
					"state":     state,
				})
			},
		},
		{
			Resource: "cycles",
			Name:     "close-cycle",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in struct{}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, cyclesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				cycle, err := getCycle(r.Context(), call, call.Name)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				snapshot, err := computeCycleSnapshot(r.Context(), call, cycle)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				cycle.Spec.State = okrv1alpha1.CycleStateClosed
				if _, err := updateObject(r.Context(), call, cyclesGVR, cycle); err != nil {
					writeActionError(w, r, err)
					return
				}
				cycle.Status.ObjectiveCount = snapshot.ObjectiveCount
				cycle.Status.KeyResultCount = snapshot.KeyResultCount
				cycle.Status.AvgProgressPct = snapshot.AvgProgressPct
				cycle.Status.AtRiskCount = snapshot.AtRiskCount
				cycle.Status.ObservedGeneration = cycle.Generation
				meta.SetStatusCondition(&cycle.Status.Conditions, metav1.Condition{
					Type:               okrv1alpha1.ConditionReady,
					Status:             metav1.ConditionTrue,
					Reason:             "Closed",
					Message:            fmt.Sprintf("Cycle closed at %d%% average progress.", snapshot.AvgProgressPct),
					ObservedGeneration: cycle.Generation,
				})
				if err := updateStatus(r.Context(), call, cyclesGVR, cycle); err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{
					"cycle":    cycle.Name,
					"state":    okrv1alpha1.CycleStateClosed,
					"snapshot": snapshot,
				})
			},
		},
		{
			Resource: "cycles",
			Name:     "publish-qbr-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in struct {
					Library string `json:"library"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, cyclesGVR, call.Name, "get"); err != nil {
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
				res, err := publishCycleQBR(r.Context(), call, call.Name, in.Library)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "objectives",
			Name:     "publish-qbr-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in struct {
					Library string `json:"library"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, objectivesGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireVerb(r.Context(), call, keyResultsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				res, err := publishObjectiveQBR(r.Context(), db, call, call.Name, in.Library)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func publishCycleQBR(ctx context.Context, call addon.Call, cycleName, library string) (WorksuiteDocResult, error) {
	cycle, err := getCycle(ctx, call, cycleName)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	objs, err := listObjectives(ctx, call)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	krs, err := listKeyResults(ctx, call)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	now := time.Now().UTC()
	elapsed := okrs.CycleElapsedPct(cycle.Spec.StartsAt, cycle.Spec.EndsAt, now)

	krSummaries := make([]okrs.KeyResultSummary, 0)
	krsByObj := map[string][]okrs.WeightedKR{}
	for _, kr := range krs {
		if kr.Spec.CycleRef != cycle.Name {
			continue
		}
		p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
		st := okrs.DeriveStatus(p, elapsed)
		w := kr.Spec.Weight
		if w <= 0 {
			w = 1
		}
		conf := kr.Spec.Confidence
		if conf == "" {
			conf = okrv1alpha1.ConfidenceMedium
		}
		krSummaries = append(krSummaries, okrs.KeyResultSummary{
			Name: kr.Name, UID: string(kr.UID), Title: kr.Spec.Title,
			ObjectiveRef: kr.Spec.ObjectiveRef, CycleRef: kr.Spec.CycleRef,
			Owner: kr.Spec.Owner, MetricType: kr.Spec.MetricType,
			StartValue: kr.Spec.StartValue, TargetValue: kr.Spec.TargetValue,
			CurrentValue: kr.Spec.CurrentValue, Weight: w, Confidence: conf,
			ProgressPct: p, Status: st, CheckinCount: kr.Status.CheckinCount,
		})
		krsByObj[kr.Spec.ObjectiveRef] = append(krsByObj[kr.Spec.ObjectiveRef], okrs.WeightedKR{ProgressPct: p, Weight: int(w), Confidence: conf})
	}

	objSummaries := make([]okrs.ObjectiveSummary, 0)
	sum := 0
	activeCount := 0
	for _, o := range objs {
		if o.Spec.CycleRef != cycle.Name {
			continue
		}
		wkrs := krsByObj[o.Name]
		p := okrs.RollupObjectiveProgress(wkrs)
		if o.Spec.State != okrv1alpha1.ObjectiveStateCancelled {
			sum += p
			activeCount++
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
			Name: o.Name, UID: string(o.UID), Title: o.Spec.Title,
			Description: o.Spec.Description, CycleRef: o.Spec.CycleRef,
			ParentObjectiveRef: o.Spec.ParentObjectiveRef,
			Owner: o.Spec.Owner, Team: o.Spec.Team, Level: level, State: state,
			ProgressPct: p, Confidence: okrs.RollupConfidence(wkrs), KeyResultCount: len(wkrs),
		})
	}
	avg := 0
	if activeCount > 0 {
		avg = (sum + activeCount/2) / activeCount
	}
	tree := okrs.BuildAlignmentTree(objSummaries, krSummaries)
	md := okrs.BuildCycleQBRMarkdown(okrs.CycleQBRInput{
		CycleName:      cycle.Name,
		DisplayName:    cycle.Spec.DisplayName,
		StartsAt:       cycle.Spec.StartsAt,
		EndsAt:         cycle.Spec.EndsAt,
		State:          cycle.Spec.State,
		Description:    cycle.Spec.Description,
		ElapsedPct:     elapsed,
		AvgProgressPct: avg,
		Confidence:     okrs.ComputeConfidenceDistribution(krSummaries),
		Status:         okrs.ComputeStatusDistribution(krSummaries),
		Tree:           tree,
		GeneratedAt:    now,
	})
	docTitle := fmt.Sprintf("QBR OKR Readout — %s", cycle.Spec.DisplayName)
	docName := safeWorksuiteDocName("okr-qbr", cycle.Name, now)
	return createWorksuiteDocument(ctx, call, library, docName, docTitle, md)
}

func publishObjectiveQBR(ctx context.Context, db *database.DB, call addon.Call, objName, library string) (WorksuiteDocResult, error) {
	obj, err := getObjective(ctx, call, objName)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	allKRs, err := listKeyResults(ctx, call)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	now := time.Now().UTC()
	elapsed := 0
	if obj.Spec.CycleRef != "" {
		if cycle, cErr := getCycle(ctx, call, obj.Spec.CycleRef); cErr == nil {
			elapsed = okrs.CycleElapsedPct(cycle.Spec.StartsAt, cycle.Spec.EndsAt, now)
		}
	}
	krs := []okrs.KeyResultSummary{}
	weighted := []okrs.WeightedKR{}
	for _, kr := range allKRs {
		if kr.Spec.ObjectiveRef != obj.Name {
			continue
		}
		p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
		st := okrs.DeriveStatus(p, elapsed)
		w := kr.Spec.Weight
		if w <= 0 {
			w = 1
		}
		conf := kr.Spec.Confidence
		if conf == "" {
			conf = okrv1alpha1.ConfidenceMedium
		}
		krs = append(krs, okrs.KeyResultSummary{
			Name: kr.Name, UID: string(kr.UID), Title: kr.Spec.Title,
			ObjectiveRef: kr.Spec.ObjectiveRef, CycleRef: kr.Spec.CycleRef,
			Owner: kr.Spec.Owner, MetricType: kr.Spec.MetricType,
			StartValue: kr.Spec.StartValue, TargetValue: kr.Spec.TargetValue,
			CurrentValue: kr.Spec.CurrentValue, Weight: w, Confidence: conf,
			ProgressPct: p, Status: st, CheckinCount: kr.Status.CheckinCount,
		})
		weighted = append(weighted, okrs.WeightedKR{ProgressPct: p, Weight: int(w), Confidence: conf})
	}
	var checkins []okrs.Checkin
	if db != nil {
		if rows, cErr := okrs.ListCheckins(ctx, db.Workspace(call.Cluster), okrs.CheckinFilter{ObjectiveName: obj.Name, Limit: 25}); cErr == nil {
			checkins = rows
		}
	}
	level := obj.Spec.Level
	if level == "" {
		level = okrv1alpha1.ObjectiveLevelTeam
	}
	state := obj.Spec.State
	if state == "" {
		state = okrv1alpha1.ObjectiveStateOnTrack
	}
	md := okrs.BuildObjectiveQBRMarkdown(okrs.ObjectiveQBRInput{
		Objective: okrs.ObjectiveSummary{
			Name: obj.Name, UID: string(obj.UID), Title: obj.Spec.Title,
			Description: obj.Spec.Description, CycleRef: obj.Spec.CycleRef,
			Owner: obj.Spec.Owner, Team: obj.Spec.Team, Level: level, State: state,
			ProgressPct: okrs.RollupObjectiveProgress(weighted), Confidence: okrs.RollupConfidence(weighted),
			KeyResultCount: len(krs),
		},
		ElapsedPct:  elapsed,
		KeyResults:  krs,
		Checkins:    checkins,
		GeneratedAt: now,
	})
	docTitle := fmt.Sprintf("OKR QBR — %s", obj.Spec.Title)
	docName := safeWorksuiteDocName("okr-obj", obj.Name, now)
	return createWorksuiteDocument(ctx, call, library, docName, docTitle, md)
}

type cycleSnapshot struct {
	ObjectiveCount int32 `json:"objectiveCount"`
	KeyResultCount int32 `json:"keyResultCount"`
	AvgProgressPct int32 `json:"avgProgressPct"`
	AtRiskCount    int32 `json:"atRiskCount"`
}

func computeCycleSnapshot(ctx context.Context, call addon.Call, cycle *okrv1alpha1.Cycle) (cycleSnapshot, error) {
	objs, err := listObjectives(ctx, call)
	if err != nil {
		return cycleSnapshot{}, err
	}
	krs, err := listKeyResults(ctx, call)
	if err != nil {
		return cycleSnapshot{}, err
	}
	elapsed := okrs.CycleElapsedPct(cycle.Spec.StartsAt, cycle.Spec.EndsAt, time.Now().UTC())
	krsByObj := map[string][]okrs.WeightedKR{}
	var snap cycleSnapshot
	for _, kr := range krs {
		if kr.Spec.CycleRef != cycle.Name {
			continue
		}
		snap.KeyResultCount++
		p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
		st := okrs.DeriveStatus(p, elapsed)
		if st == okrv1alpha1.KRStatusAtRisk || st == okrv1alpha1.KRStatusBehind {
			snap.AtRiskCount++
		}
		w := int(kr.Spec.Weight)
		if w <= 0 {
			w = 1
		}
		krsByObj[kr.Spec.ObjectiveRef] = append(krsByObj[kr.Spec.ObjectiveRef], okrs.WeightedKR{ProgressPct: p, Weight: w})
	}
	var sum int32
	for _, o := range objs {
		if o.Spec.CycleRef != cycle.Name || o.Spec.State == okrv1alpha1.ObjectiveStateCancelled {
			continue
		}
		snap.ObjectiveCount++
		sum += int32(okrs.RollupObjectiveProgress(krsByObj[o.Name]))
		if o.Spec.State == okrv1alpha1.ObjectiveStateAtRisk || o.Spec.State == okrv1alpha1.ObjectiveStateBehind {
			snap.AtRiskCount++
		}
	}
	if snap.ObjectiveCount > 0 {
		snap.AvgProgressPct = (sum + snap.ObjectiveCount/2) / snap.ObjectiveCount
	}
	return snap, nil
}

func performCheckin(ctx context.Context, db *database.DB, call addon.Call, krName string, newValue int64, rawConfidence, normalizedConf, note string) (map[string]any, error) {
	kr, err := getKeyResult(ctx, call, krName)
	if err != nil {
		return nil, err
	}
	previousValue := kr.Spec.CurrentValue
	conf := normalizedConf
	if strings.TrimSpace(rawConfidence) == "" && kr.Spec.Confidence != "" {
		conf = kr.Spec.Confidence
	}

	var objUID string
	var parentObj *okrv1alpha1.Objective
	if kr.Spec.ObjectiveRef != "" {
		if obj, err := getObjective(ctx, call, kr.Spec.ObjectiveRef); err == nil {
			objUID = string(obj.UID)
			parentObj = obj
		}
	}

	elapsed := 0
	if kr.Spec.CycleRef != "" {
		if cycle, err := getCycle(ctx, call, kr.Spec.CycleRef); err == nil {
			elapsed = okrs.CycleElapsedPct(cycle.Spec.StartsAt, cycle.Spec.EndsAt, time.Now().UTC())
		}
	}

	progress := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, newValue)
	krStatus := okrs.DeriveStatus(progress, elapsed)

	author := "system"
	if call.Caller != nil && call.Caller.GetName() != "" {
		author = call.Caller.GetName()
	}

	// Write immutable check-in row first.
	checkin, err := okrs.RecordCheckin(ctx, db.Workspace(call.Cluster), okrs.Checkin{
		KRUID:         string(kr.UID),
		KRName:        kr.Name,
		ObjectiveUID:  objUID,
		ObjectiveName: kr.Spec.ObjectiveRef,
		Author:        author,
		PreviousValue: previousValue,
		NewValue:      newValue,
		ProgressPct:   progress,
		Confidence:    conf,
		Note:          note,
		CreatedAt:     time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}

	// Update KR spec currentValue and confidence.
	kr.Spec.CurrentValue = newValue
	kr.Spec.Confidence = conf
	updatedKRUnst, err := updateObject(ctx, call, keyResultsGVR, kr)
	if err != nil {
		return nil, err
	}
	var updatedKR okrv1alpha1.KeyResult
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updatedKRUnst.Object, &updatedKR); err != nil {
		return nil, err
	}

	// Update KR status immediately.
	cnt, lastAt, err := okrs.StatsForKeyResult(ctx, db.Workspace(call.Cluster), string(updatedKR.UID))
	if err == nil {
		updatedKR.Status.CheckinCount = cnt
		if lastAt != nil {
			t := metav1.NewTime(*lastAt)
			updatedKR.Status.LastCheckinAt = &t
		}
	}
	updatedKR.Status.ProgressPct = int32(progress)
	updatedKR.Status.Status = krStatus
	updatedKR.Status.ObservedGeneration = updatedKR.Generation
	meta.SetStatusCondition(&updatedKR.Status.Conditions, metav1.Condition{
		Type:               okrv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "CheckedIn",
		Message:            fmt.Sprintf("%d%% complete (%s), %d check-ins.", progress, krStatus, updatedKR.Status.CheckinCount),
		ObservedGeneration: updatedKR.Generation,
	})
	_ = updateStatus(ctx, call, keyResultsGVR, &updatedKR)

	// Recompute parent objective status rollup immediately so UI reflects the new value at once.
	objProgress := progress
	if parentObj != nil {
		if allKRs, err := listKeyResults(ctx, call); err == nil {
			weighted := make([]okrs.WeightedKR, 0)
			for _, item := range allKRs {
				if item.Spec.ObjectiveRef != parentObj.Name {
					continue
				}
				p := okrs.ComputeProgressPct(item.Spec.MetricType, item.Spec.StartValue, item.Spec.TargetValue, item.Spec.CurrentValue)
				w := int(item.Spec.Weight)
				if w <= 0 {
					w = 1
				}
				c := item.Spec.Confidence
				if c == "" {
					c = okrv1alpha1.ConfidenceMedium
				}
				weighted = append(weighted, okrs.WeightedKR{ProgressPct: p, Weight: w, Confidence: c})
			}
			objProgress = okrs.RollupObjectiveProgress(weighted)
			parentObj.Status.KeyResultCount = int32(len(weighted))
			parentObj.Status.ProgressPct = int32(objProgress)
			parentObj.Status.Confidence = okrs.RollupConfidence(weighted)
			t := metav1.NewTime(checkin.CreatedAt)
			parentObj.Status.LastCheckinAt = &t
			parentObj.Status.ObservedGeneration = parentObj.Generation
			meta.SetStatusCondition(&parentObj.Status.Conditions, metav1.Condition{
				Type:               okrv1alpha1.ConditionReady,
				Status:             metav1.ConditionTrue,
				Reason:             "Reconciled",
				Message:            fmt.Sprintf("%d%% across %d key results (%s confidence).", objProgress, len(weighted), parentObj.Status.Confidence),
				ObservedGeneration: parentObj.Generation,
			})
			_ = updateStatus(ctx, call, objectivesGVR, parentObj)
		}
	}

	return map[string]any{
		"checkin":              checkin,
		"keyResult":            updatedKR.Name,
		"progressPct":          progress,
		"status":               krStatus,
		"objectiveProgressPct": objProgress,
	}, nil
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only: %s is not served", call.Name, r.Method))
	return false
}

func validObjectiveState(s string) bool {
	switch s {
	case okrv1alpha1.ObjectiveStateOnTrack,
		okrv1alpha1.ObjectiveStateAtRisk,
		okrv1alpha1.ObjectiveStateBehind,
		okrv1alpha1.ObjectiveStateCompleted,
		okrv1alpha1.ObjectiveStateCancelled:
		return true
	default:
		return false
	}
}

// checkAllowed allows unit tests to stub RBAC authorization checks.
var checkAllowed = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func requireVerb(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := checkAllowed(ctx, call, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking authorization for %s %s failed: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, gvr.Resource)
	}
	return nil
}

func safeWorksuiteDocName(prefix, raw string, now time.Time) string {
	var b strings.Builder
	prevHyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevHyphen = false
		} else if !prevHyphen && b.Len() > 0 {
			b.WriteByte('-')
			prevHyphen = true
		}
		if b.Len() >= 42 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "doc"
	}
	var rnd [2]byte
	_, _ = rand.Read(rnd[:])
	suffix := now.UTC().Format("060102") + "-" + hex.EncodeToString(rnd[:])
	maxSlug := 63 - len(prefix) - 1 - 1 - len(suffix)
	if maxSlug < 1 {
		maxSlug = 1
	}
	if len(slug) > maxSlug {
		slug = strings.TrimRight(slug[:maxSlug], "-")
		if slug == "" {
			slug = "doc"
		}
	}
	return prefix + "-" + slug + "-" + suffix
}

func writeActionError(w http.ResponseWriter, r *http.Request, err error) {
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
	if apierrors.IsUnauthorized(err) {
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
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
	if apierrors.IsAlreadyExists(err) {
		addon.Fail(w, http.StatusConflict, "AlreadyExists", err.Error())
		return
	}
	if apierrors.IsConflict(err) {
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
		return
	}
	databaseFailed(w, r, err)
}

func getCycle(ctx context.Context, call addon.Call, name string) (*okrv1alpha1.Cycle, error) {
	u, err := call.Workspace.Resource(cyclesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out okrv1alpha1.Cycle
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getObjective(ctx context.Context, call addon.Call, name string) (*okrv1alpha1.Objective, error) {
	u, err := call.Workspace.Resource(objectivesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out okrv1alpha1.Objective
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getKeyResult(ctx context.Context, call addon.Call, name string) (*okrv1alpha1.KeyResult, error) {
	u, err := call.Workspace.Resource(keyResultsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out okrv1alpha1.KeyResult
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listCycles(ctx context.Context, call addon.Call) ([]okrv1alpha1.Cycle, error) {
	list, err := call.Workspace.Resource(cyclesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]okrv1alpha1.Cycle, 0, len(list.Items))
	for i := range list.Items {
		var c okrv1alpha1.Cycle
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func listObjectives(ctx context.Context, call addon.Call) ([]okrv1alpha1.Objective, error) {
	list, err := call.Workspace.Resource(objectivesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]okrv1alpha1.Objective, 0, len(list.Items))
	for i := range list.Items {
		var o okrv1alpha1.Objective
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &o); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

func listKeyResults(ctx context.Context, call addon.Call) ([]okrv1alpha1.KeyResult, error) {
	list, err := call.Workspace.Resource(keyResultsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]okrv1alpha1.KeyResult, 0, len(list.Items))
	for i := range list.Items {
		var kr okrv1alpha1.KeyResult
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &kr); err != nil {
			return nil, err
		}
		out = append(out, kr)
	}
	return out, nil
}

func updateObject(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, obj any) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: m}
	return call.Workspace.Resource(gvr).Update(ctx, u, metav1.UpdateOptions{})
}

func updateStatus(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, obj any) error {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return err
	}
	u := &unstructured.Unstructured{Object: m}
	_, err = call.Workspace.Resource(gvr).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}

func createObject(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, obj any) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: m}
	return call.Workspace.Resource(gvr).Create(ctx, u, metav1.CreateOptions{})
}
