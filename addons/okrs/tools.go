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
	"encoding/json"
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/okrs"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_cycles",
			Description: "List OKR planning cycles in this workspace with rolled-up progress and objective counts.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := requireVerb(ctx, call, cyclesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, objectivesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, keyResultsGVR, "", "list"); err != nil {
					return nil, err
				}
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
				return map[string]any{"cycles": buildCycleBriefs(cycles, objs, krs, time.Now().UTC())}, nil
			},
		},
		{
			Name:        "list_objectives",
			Description: "List objectives in this workspace, optionally filtered by cycle, team, level, or state.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cycle": map[string]any{"type": "string", "description": "Cycle object name."},
					"team":  map[string]any{"type": "string", "description": "Owning team name."},
					"level": map[string]any{"type": "string", "enum": []string{"company", "department", "team"}},
					"state": map[string]any{"type": "string", "enum": []string{"on_track", "at_risk", "behind", "completed", "cancelled"}},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{ Cycle, Team, Level, State string }
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, objectivesGVR, "", "list"); err != nil {
					return nil, err
				}
				objs, err := listObjectives(ctx, call)
				if err != nil {
					return nil, err
				}
				out := make([]map[string]any, 0)
				for _, o := range objs {
					if in.Cycle != "" && o.Spec.CycleRef != in.Cycle {
						continue
					}
					if in.Team != "" && !strings.EqualFold(o.Spec.Team, in.Team) {
						continue
					}
					if in.Level != "" && o.Spec.Level != in.Level {
						continue
					}
					if in.State != "" && o.Spec.State != in.State {
						continue
					}
					out = append(out, map[string]any{
						"name":               o.Name,
						"title":              o.Spec.Title,
						"cycleRef":           o.Spec.CycleRef,
						"parentObjectiveRef": o.Spec.ParentObjectiveRef,
						"owner":              o.Spec.Owner,
						"team":               o.Spec.Team,
						"level":              o.Spec.Level,
						"state":              o.Spec.State,
						"progressPct":        o.Status.ProgressPct,
						"confidence":         o.Status.Confidence,
						"keyResultCount":     o.Status.KeyResultCount,
					})
				}
				return map[string]any{"objectives": out}, nil
			},
		},
		{
			Name:        "create_objective",
			Description: "Create a new Objective in a cycle, optionally aligned beneath a parent Objective.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":               map[string]any{"type": "string", "description": "DNS-safe object name (e.g. q1-platform-reliability)."},
					"title":              map[string]any{"type": "string"},
					"description":        map[string]any{"type": "string"},
					"cycleRef":           map[string]any{"type": "string"},
					"parentObjectiveRef": map[string]any{"type": "string"},
					"owner":              map[string]any{"type": "string"},
					"team":               map[string]any{"type": "string"},
					"level":              map[string]any{"type": "string", "enum": []string{"company", "department", "team"}},
				},
				"required":             []string{"name", "title", "cycleRef"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name               string `json:"name"`
					Title              string `json:"title"`
					Description        string `json:"description"`
					CycleRef           string `json:"cycleRef"`
					ParentObjectiveRef string `json:"parentObjectiveRef"`
					Owner              string `json:"owner"`
					Team               string `json:"team"`
					Level              string `json:"level"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := requireVerb(ctx, call, objectivesGVR, name, "create"); err != nil {
					return nil, err
				}
				level := in.Level
				if level == "" {
					level = okrv1alpha1.ObjectiveLevelTeam
				}
				obj := &okrv1alpha1.Objective{
					TypeMeta:   metav1.TypeMeta{APIVersion: okrv1alpha1.GroupName + "/" + okrv1alpha1.Version, Kind: "Objective"},
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: okrv1alpha1.ObjectiveSpec{
						Title:              strings.TrimSpace(in.Title),
						Description:        strings.TrimSpace(in.Description),
						CycleRef:           strings.TrimSpace(in.CycleRef),
						ParentObjectiveRef: strings.TrimSpace(in.ParentObjectiveRef),
						Owner:              strings.TrimSpace(in.Owner),
						Team:               strings.TrimSpace(in.Team),
						Level:              level,
						State:              okrv1alpha1.ObjectiveStateOnTrack,
					},
				}
				created, err := createObject(ctx, call, objectivesGVR, obj)
				if err != nil {
					return nil, err
				}
				return map[string]any{"name": created.GetName(), "title": obj.Spec.Title, "cycleRef": obj.Spec.CycleRef}, nil
			},
		},
		{
			Name:        "create_key_result",
			Description: "Create a measurable Key Result attached to an Objective.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":         map[string]any{"type": "string"},
					"title":        map[string]any{"type": "string"},
					"objectiveRef": map[string]any{"type": "string"},
					"cycleRef":     map[string]any{"type": "string"},
					"owner":        map[string]any{"type": "string"},
					"metricType":   map[string]any{"type": "string", "enum": []string{"number", "percent", "currency_cents", "boolean"}},
					"startValue":   map[string]any{"type": "integer"},
					"targetValue":  map[string]any{"type": "integer"},
					"currentValue": map[string]any{"type": "integer"},
					"weight":       map[string]any{"type": "integer"},
					"confidence":   map[string]any{"type": "string", "enum": []string{"high", "medium", "low"}},
					"notes":        map[string]any{"type": "string"},
				},
				"required":             []string{"name", "title", "objectiveRef", "cycleRef", "targetValue"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name         string `json:"name"`
					Title        string `json:"title"`
					ObjectiveRef string `json:"objectiveRef"`
					CycleRef     string `json:"cycleRef"`
					Owner        string `json:"owner"`
					MetricType   string `json:"metricType"`
					StartValue   int64  `json:"startValue"`
					TargetValue  int64  `json:"targetValue"`
					CurrentValue int64  `json:"currentValue"`
					Weight       int32  `json:"weight"`
					Confidence   string `json:"confidence"`
					Notes        string `json:"notes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				objRef := strings.TrimSpace(in.ObjectiveRef)
				cycleRef := strings.TrimSpace(in.CycleRef)
				if name == "" {
					return nil, fmt.Errorf("name is required")
				}
				if objRef == "" {
					return nil, fmt.Errorf("objectiveRef is required")
				}
				if err := requireVerb(ctx, call, keyResultsGVR, name, "create"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, objectivesGVR, objRef, "get"); err != nil {
					return nil, err
				}
				parentObj, err := getObjective(ctx, call, objRef)
				if err != nil {
					return nil, fmt.Errorf("parent objective %q not found: %w", objRef, err)
				}
				if cycleRef != "" && parentObj.Spec.CycleRef != "" && cycleRef != parentObj.Spec.CycleRef {
					return nil, fmt.Errorf("cycleRef %q does not match parent objective cycle %q", cycleRef, parentObj.Spec.CycleRef)
				}
				mt := in.MetricType
				if mt == "" {
					mt = okrv1alpha1.MetricTypeNumber
				}
				w := in.Weight
				if w <= 0 {
					w = 1
				}
				conf, ok := okrs.ValidConfidence(in.Confidence)
				if !ok {
					return nil, fmt.Errorf("confidence must be high, medium, or low")
				}
				kr := &okrv1alpha1.KeyResult{
					TypeMeta:   metav1.TypeMeta{APIVersion: okrv1alpha1.GroupName + "/" + okrv1alpha1.Version, Kind: "KeyResult"},
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: okrv1alpha1.KeyResultSpec{
						Title:        strings.TrimSpace(in.Title),
						ObjectiveRef: objRef,
						CycleRef:     cycleRef,
						Owner:        strings.TrimSpace(in.Owner),
						MetricType:   mt,
						StartValue:   in.StartValue,
						TargetValue:  in.TargetValue,
						CurrentValue: in.CurrentValue,
						Weight:       w,
						Confidence:   conf,
						Notes:        strings.TrimSpace(in.Notes),
					},
				}
				created, err := createObject(ctx, call, keyResultsGVR, kr)
				if err != nil {
					return nil, err
				}
				pct := okrs.ComputeProgressPct(mt, in.StartValue, in.TargetValue, in.CurrentValue)
				return map[string]any{"name": created.GetName(), "title": kr.Spec.Title, "progressPct": pct}, nil
			},
		},
		{
			Name:        "record_okr_checkin",
			Description: "Record an immutable check-in on a Key Result, updating its value, confidence, and parent objective rollup.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"keyResult":  map[string]any{"type": "string", "description": "KeyResult object name."},
					"value":      map[string]any{"type": "integer", "description": "New metric value."},
					"confidence": map[string]any{"type": "string", "enum": []string{"high", "medium", "low"}},
					"note":       map[string]any{"type": "string"},
				},
				"required":             []string{"keyResult", "value"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					KeyResult  string `json:"keyResult"`
					Value      int64  `json:"value"`
					Confidence string `json:"confidence"`
					Note       string `json:"note"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				krName := strings.TrimSpace(in.KeyResult)
				if krName == "" {
					return nil, fmt.Errorf("keyResult is required")
				}
				conf, ok := okrs.ValidConfidence(in.Confidence)
				if !ok {
					return nil, fmt.Errorf("confidence must be high, medium, or low")
				}
				if err := requireVerb(ctx, call, keyResultsGVR, krName, "update"); err != nil {
					return nil, err
				}
				return performCheckin(ctx, db, call, krName, in.Value, in.Confidence, conf, strings.TrimSpace(in.Note))
			},
		},
		{
			Name:        "get_alignment_tree",
			Description: "Return the hierarchical Company -> Department -> Team alignment tree with nested Key Results and rolled-up progress.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cycle": map[string]any{"type": "string", "description": "Optional cycle object name; defaults to the active cycle."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Cycle string `json:"cycle"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, cyclesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, objectivesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, keyResultsGVR, "", "list"); err != nil {
					return nil, err
				}
				return buildAlignment(ctx, db, call, strings.TrimSpace(in.Cycle))
			},
		},
		{
			Name:        "get_at_risk_okrs",
			Description: "List objectives and key results currently marked at_risk or behind expected cycle pace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cycle": map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Cycle string `json:"cycle"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, cyclesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, objectivesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, keyResultsGVR, "", "list"); err != nil {
					return nil, err
				}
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
				elapsedByCycle := map[string]int{}
				for _, c := range cycles {
					elapsedByCycle[c.Name] = okrs.CycleElapsedPct(c.Spec.StartsAt, c.Spec.EndsAt, now)
				}
				riskObjs := []map[string]any{}
				for _, o := range objs {
					if in.Cycle != "" && o.Spec.CycleRef != in.Cycle {
						continue
					}
					if o.Spec.State == okrv1alpha1.ObjectiveStateAtRisk || o.Spec.State == okrv1alpha1.ObjectiveStateBehind {
						riskObjs = append(riskObjs, map[string]any{
							"name":        o.Name,
							"title":       o.Spec.Title,
							"team":        o.Spec.Team,
							"owner":       o.Spec.Owner,
							"state":       o.Spec.State,
							"progressPct": o.Status.ProgressPct,
						})
					}
				}
				riskKRs := []map[string]any{}
				for _, kr := range krs {
					if in.Cycle != "" && kr.Spec.CycleRef != in.Cycle {
						continue
					}
					p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
					e := elapsedByCycle[kr.Spec.CycleRef]
					st := okrs.DeriveStatus(p, e)
					if st == okrv1alpha1.KRStatusAtRisk || st == okrv1alpha1.KRStatusBehind {
						riskKRs = append(riskKRs, map[string]any{
							"name":         kr.Name,
							"title":        kr.Spec.Title,
							"objectiveRef": kr.Spec.ObjectiveRef,
							"owner":        kr.Spec.Owner,
							"progressPct":  p,
							"elapsedPct":   e,
							"status":       st,
							"confidence":   kr.Spec.Confidence,
						})
					}
				}
				return map[string]any{
					"objectives": riskObjs,
					"keyResults": riskKRs,
				}, nil
			},
		},
		{
			Name:        "get_integrations_status",
			Description: "Inspect live availability of optional Railgrid platform add-ons (Worksuite, Planner, Code, Agents) in this workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := requireVerb(ctx, call, cyclesGVR, "", "list"); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call.Workspace), nil
			},
		},
		{
			Name:        "get_okr_metrics",
			Description: "Return confidence distribution, pace status distribution, and cycle pace trajectory points for the active or specified cycle.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cycle": map[string]any{"type": "string", "description": "Optional cycle object name; defaults to active cycle."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Cycle string `json:"cycle"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, cyclesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, objectivesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, keyResultsGVR, "", "list"); err != nil {
					return nil, err
				}
				al, err := buildAlignment(ctx, db, call, strings.TrimSpace(in.Cycle))
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"cycle":                  al["cycle"],
					"elapsedPct":             al["elapsedPct"],
					"confidenceDistribution": al["confidenceDistribution"],
					"statusDistribution":     al["statusDistribution"],
					"paceTrajectory":         al["paceTrajectory"],
					"summary":                al["summary"],
				}, nil
			},
		},
		{
			Name:        "publish_cycle_qbr_doc",
			Description: "Generate and publish a Quarterly Business Review (QBR) OKR readout Document into Worksuite for a cycle. Returns previewMarkdown cleanly if Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cycle":   map[string]any{"type": "string", "description": "Cycle object name."},
					"library": map[string]any{"type": "string", "description": "Optional Worksuite library name (defaults to 'default')."},
				},
				"required":             []string{"cycle"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Cycle   string `json:"cycle"`
					Library string `json:"library"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Cycle)
				if name == "" {
					return nil, fmt.Errorf("cycle is required")
				}
				if err := requireVerb(ctx, call, cyclesGVR, name, "get"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, objectivesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, keyResultsGVR, "", "list"); err != nil {
					return nil, err
				}
				return publishCycleQBR(ctx, call, name, in.Library)
			},
		},
		{
			Name:        "publish_objective_qbr_doc",
			Description: "Generate and publish a QBR readout Document into Worksuite for a single Objective. Returns previewMarkdown cleanly if Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"objective": map[string]any{"type": "string", "description": "Objective object name."},
					"library":   map[string]any{"type": "string", "description": "Optional Worksuite library name (defaults to 'default')."},
				},
				"required":             []string{"objective"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Objective string `json:"objective"`
					Library   string `json:"library"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Objective)
				if name == "" {
					return nil, fmt.Errorf("objective is required")
				}
				if err := requireVerb(ctx, call, objectivesGVR, name, "get"); err != nil {
					return nil, err
				}
				if err := requireVerb(ctx, call, keyResultsGVR, "", "list"); err != nil {
					return nil, err
				}
				return publishObjectiveQBR(ctx, db, call, name, in.Library)
			},
		},
	}
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
