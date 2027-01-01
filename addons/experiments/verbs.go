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
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/experiments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

// verbs returns the mutating POST-only actions mounted on Experiment objects:
//
//	POST .../experiments/<name>/start
//	POST .../experiments/<name>/pause
//	POST .../experiments/<name>/conclude
//	POST .../experiments/<name>/record-event
//	POST .../experiments/<name>/sync-warehouse-metrics
//	POST .../experiments/<name>/publish-readout
//	POST .../experiments/<name>/create-rollout-workitem
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "experiments",
			Name:     "start",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayUpdateExperiment(r.Context(), call, call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in map[string]any
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, call.Name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				if err := experiments.ValidateVariants(exp.Spec.Variants); err != nil {
					addon.Fail(w, http.StatusBadRequest, "InvalidVariants", err.Error())
					return
				}
				current := experiments.EffectiveState(exp.Spec.State)
				if err := experiments.ValidateTransition(current, experimentsv1alpha1.StateRunning); err != nil {
					addon.Fail(w, http.StatusConflict, "InvalidTransition", err.Error())
					return
				}
				exp.Spec.State = experimentsv1alpha1.StateRunning
				if exp.Spec.StartedAt == nil {
					now := metav1.NewTime(time.Now().UTC())
					exp.Spec.StartedAt = &now
				}
				updated, err := updateExperiment(r.Context(), call, exp)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "UpdateFailed", err.Error())
					return
				}
				addon.Result(w, map[string]any{"experiment": updated})
			},
		},
		{
			Resource: "experiments",
			Name:     "pause",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayUpdateExperiment(r.Context(), call, call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in map[string]any
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, call.Name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				current := experiments.EffectiveState(exp.Spec.State)
				if err := experiments.ValidateTransition(current, experimentsv1alpha1.StatePaused); err != nil {
					addon.Fail(w, http.StatusConflict, "InvalidTransition", err.Error())
					return
				}
				exp.Spec.State = experimentsv1alpha1.StatePaused
				updated, err := updateExperiment(r.Context(), call, exp)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "UpdateFailed", err.Error())
					return
				}
				addon.Result(w, map[string]any{"experiment": updated})
			},
		},
		{
			Resource: "experiments",
			Name:     "conclude",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayUpdateExperiment(r.Context(), call, call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					WinningVariant  string `json:"winningVariant"`
					ConclusionNotes string `json:"conclusionNotes"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, call.Name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				current := experiments.EffectiveState(exp.Spec.State)
				if err := experiments.ValidateTransition(current, experimentsv1alpha1.StateConcluded); err != nil {
					addon.Fail(w, http.StatusConflict, "InvalidTransition", err.Error())
					return
				}
				winner := strings.TrimSpace(in.WinningVariant)
				if winner != "" && !hasVariant(exp.Spec.Variants, winner) {
					addon.Fail(w, http.StatusBadRequest, "BadInput", fmt.Sprintf("unknown winning variant %q", winner))
					return
				}
				now := metav1.NewTime(time.Now().UTC())
				exp.Spec.State = experimentsv1alpha1.StateConcluded
				exp.Spec.ConcludedAt = &now
				exp.Spec.WinningVariant = winner
				exp.Spec.ConclusionNotes = strings.TrimSpace(in.ConclusionNotes)
				updated, err := updateExperiment(r.Context(), call, exp)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "UpdateFailed", err.Error())
					return
				}
				addon.Result(w, map[string]any{"experiment": updated})
			},
		},
		{
			Resource: "experiments",
			Name:     "record-event",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayUpdateExperiment(r.Context(), call, call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					SubjectID  string                   `json:"subjectId"`
					VariantKey string                   `json:"variantKey"`
					EventType  string                   `json:"eventType"`
					MetricName string                   `json:"metricName"`
					Segment    string                   `json:"segment"`
					Value      float64                  `json:"value"`
					OccurredAt string                   `json:"occurredAt"`
					Events     []experiments.EventInput `json:"events"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				batch := in.Events
				if len(batch) == 0 && (in.SubjectID != "" || in.EventType != "") {
					batch = []experiments.EventInput{{
						SubjectID:  in.SubjectID,
						VariantKey: in.VariantKey,
						EventType:  in.EventType,
						MetricName: in.MetricName,
						Segment:    in.Segment,
						Value:      in.Value,
						OccurredAt: in.OccurredAt,
					}}
				}
				if len(batch) == 0 {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "provide either a single event or a non-empty events batch")
					return
				}

				exp, err := getExperiment(r.Context(), call, call.Name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				ws := db.Workspace(call.Cluster)
				recorded, err := experiments.RecordEvents(r.Context(), ws, exp, batch)
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				metricsMap := loadMetricsMap(r.Context(), call)
				results, err := experiments.ComputeResultsWithMetrics(r.Context(), ws, exp, metricsMap)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				// Best-effort status refresh so list views reflect live numbers immediately.
				if err := updateExperimentStatusFromResults(r.Context(), call, exp, results); err != nil {
					klog.FromContext(r.Context()).Error(err, "Failed to update experiment status after record-event", "experiment", exp.Name)
				}
				addon.Result(w, map[string]any{"recorded": recorded, "results": results})
			},
		},
		{
			Resource: "experiments",
			Name:     "sync-warehouse-metrics",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayUpdateExperiment(r.Context(), call, call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in SyncWarehouseInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, call.Name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				res, err := syncWarehouseMetrics(r.Context(), db, call, exp, in)
				if err != nil {
					failUpstreamError(w, "SyncFailed", err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "experiments",
			Name:     "publish-readout",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayUpdateExperiment(r.Context(), call, call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in PublishReadoutInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, call.Name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				res, err := publishExperimentReadout(r.Context(), db, call, exp, in)
				if err != nil {
					failUpstreamError(w, "PublishFailed", err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "experiments",
			Name:     "create-rollout-workitem",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayUpdateExperiment(r.Context(), call, call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in CreateRolloutWorkItemInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, call.Name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				res, err := createRolloutWorkItem(r.Context(), db, call, exp, in)
				if err != nil {
					failUpstreamError(w, "WorkItemFailed", err)
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func failUpstreamError(w http.ResponseWriter, fallbackCode string, err error) {
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		status := http.StatusBadGateway
		if vcErr.Status >= 400 && vcErr.Status < 500 {
			status = vcErr.Status
		}
		code := vcErr.Code
		if code == "" {
			code = fallbackCode
		}
		addon.Fail(w, status, code, vcErr.Error())
		return
	}
	switch {
	case apierrors.IsInvalid(err):
		addon.Fail(w, http.StatusUnprocessableEntity, "InvalidResource", err.Error())
	case apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "BadRequest", err.Error())
	case apierrors.IsConflict(err), apierrors.IsAlreadyExists(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	default:
		addon.Fail(w, http.StatusBadGateway, fallbackCode, err.Error())
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only: %s is not served", call.Resource, r.Method))
	return false
}

func hasVariant(variants []experimentsv1alpha1.VariantSpec, key string) bool {
	for _, v := range variants {
		if v.Key == key {
			return true
		}
	}
	return false
}

func getExperiment(ctx context.Context, call addon.Call, name string) (*experimentsv1alpha1.Experiment, error) {
	u, err := call.Workspace.Resource(experimentsRes).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var exp experimentsv1alpha1.Experiment
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &exp); err != nil {
		return nil, fmt.Errorf("decoding experiment %q: %w", name, err)
	}
	return &exp, nil
}

func listExperiments(ctx context.Context, call addon.Call) ([]experimentsv1alpha1.Experiment, error) {
	ul, err := call.Workspace.Resource(experimentsRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]experimentsv1alpha1.Experiment, 0, len(ul.Items))
	for _, item := range ul.Items {
		var exp experimentsv1alpha1.Experiment
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &exp); err != nil {
			return nil, fmt.Errorf("decoding experiment %q: %w", item.GetName(), err)
		}
		out = append(out, exp)
	}
	return out, nil
}

func listMetrics(ctx context.Context, call addon.Call) ([]experimentsv1alpha1.MetricDefinition, error) {
	ul, err := call.Workspace.Resource(metricsRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]experimentsv1alpha1.MetricDefinition, 0, len(ul.Items))
	for _, item := range ul.Items {
		var m experimentsv1alpha1.MetricDefinition
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &m); err != nil {
			return nil, fmt.Errorf("decoding metric %q: %w", item.GetName(), err)
		}
		out = append(out, m)
	}
	return out, nil
}

func updateExperiment(ctx context.Context, call addon.Call, exp *experimentsv1alpha1.Experiment) (*experimentsv1alpha1.Experiment, error) {
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(exp)
	if err != nil {
		return nil, err
	}
	updatedU, err := call.Workspace.Resource(experimentsRes).Update(ctx, &unstructured.Unstructured{Object: obj}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var updated experimentsv1alpha1.Experiment
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updatedU.Object, &updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

func updateExperimentStatusFromResults(ctx context.Context, call addon.Call, exp *experimentsv1alpha1.Experiment, results *experiments.ExperimentResults) error {
	exp.Status.TotalExposures = results.TotalExposures
	exp.Status.TotalConversions = results.TotalConversions
	exp.Status.BestLiftPct = results.BestLiftPct
	exp.Status.PValue = results.PValue
	exp.Status.Significant = results.Significant
	exp.Status.ObservedGeneration = exp.Generation
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(exp)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(experimentsRes).UpdateStatus(ctx, &unstructured.Unstructured{Object: obj}, metav1.UpdateOptions{})
	return err
}
