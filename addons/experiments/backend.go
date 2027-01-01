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

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/klog/v2"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/experiments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// endpoints are the add-on's read-only GET backend resources:
//
//	GET .../overview
//	GET .../results?experiment=<name>   (or .../results/<name>)
//	GET .../assign?experiment=<name>&subjectId=<id>
//	GET .../integrations
//	GET .../sample-size?baselineRate=0.12&mdePct=10&confidenceLevel=0.95&power=0.8&variants=2&dailyTraffic=1000
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadExperiments(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				overview, err := buildOverview(r.Context(), db.Workspace(call.Cluster), call)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, overview)
			},
		},
		{
			Name: "results",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				name := strings.TrimSpace(call.Name)
				if name == "" {
					name = strings.TrimSpace(r.URL.Query().Get("experiment"))
				}
				if name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "query parameter experiment is required")
					return
				}
				if err := mayReadExperiments(r.Context(), call, name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				metricsMap := loadMetricsMap(r.Context(), call)
				results, err := experiments.ComputeResultsWithMetrics(r.Context(), db.Workspace(call.Cluster), exp, metricsMap)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, results)
			},
		},
		{
			Name: "assign",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				name := strings.TrimSpace(call.Name)
				if name == "" {
					name = strings.TrimSpace(r.URL.Query().Get("experiment"))
				}
				subjectID := strings.TrimSpace(r.URL.Query().Get("subjectId"))
				if name == "" || subjectID == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "query parameters experiment and subjectId are required")
					return
				}
				if err := mayReadExperiments(r.Context(), call, name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				exp, err := getExperiment(r.Context(), call, name)
				if err != nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				alloc := experiments.EffectiveAllocation(exp.Spec.TrafficAllocationPct)
				res := experiments.AssignVariant(exp.Spec.HashSalt, exp.Name, subjectID, alloc, exp.Spec.Variants)
				addon.Result(w, res)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadExperiments(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, probeIntegrations(r.Context(), call))
			},
		},
		{
			Name: "sample-size",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadExperiments(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				baseline := parseQueryFloat(q.Get("baselineRate"), 0.12)
				mde := parseQueryFloat(q.Get("mdePct"), 10)
				conf := parseQueryFloat(q.Get("confidenceLevel"), 0.95)
				power := parseQueryFloat(q.Get("power"), 0.80)
				variants := parseQueryInt(q.Get("variants"), 2)
				dailyTraffic := parseQueryInt(q.Get("dailyTraffic"), 0)
				allocPct := parseQueryInt(q.Get("allocationPct"), 100)
				est := experiments.ComputeSampleSize(baseline, mde, conf, power, variants, dailyTraffic, allocPct)
				addon.Result(w, est)
			},
		},
	}
}

func parseQueryFloat(raw string, fallback float64) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return fallback
	}
	return v
}

func parseQueryInt(raw string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return v
}

type experimentSummary struct {
	Name                 string   `json:"name"`
	DisplayName          string   `json:"displayName"`
	Hypothesis           string   `json:"hypothesis,omitempty"`
	State                string   `json:"state"`
	Owner                string   `json:"owner"`
	PrimaryMetricRef     string   `json:"primaryMetricRef"`
	GuardrailCount       int      `json:"guardrailCount"`
	RepositoryRef        string   `json:"repositoryRef,omitempty"`
	FeatureFlagKey       string   `json:"featureFlagKey,omitempty"`
	LinkedDocumentRef    string   `json:"linkedDocumentRef,omitempty"`
	LinkedWorkItemRef    string   `json:"linkedWorkItemRef,omitempty"`
	Tags                 []string `json:"tags,omitempty"`
	TrafficAllocationPct int      `json:"trafficAllocationPct"`
	TargetSampleSize     int      `json:"targetSampleSize"`
	TotalExposures       int64    `json:"totalExposures"`
	TotalConversions     int64    `json:"totalConversions"`
	BestLiftPct          string   `json:"bestLiftPct"`
	BestLiftValue        float64  `json:"bestLiftValue"`
	BestCILower          float64  `json:"bestCiLower"`
	BestCIUpper          float64  `json:"bestCiUpper"`
	BestPower            float64  `json:"bestPower"`
	PValue               string   `json:"pValue"`
	Significant          bool     `json:"significant"`
	SampleRatioMismatch  bool     `json:"sampleRatioMismatch"`
	SRMWarning           bool     `json:"srmWarning"`
	SRMPValue            float64  `json:"srmPValue"`
	WinningVariant       string   `json:"winningVariant,omitempty"`
}

type workspaceOverview struct {
	RunningExperiments int                 `json:"runningExperiments"`
	ConcludedWinners   int                 `json:"concludedWinners"`
	TotalExperiments   int                 `json:"totalExperiments"`
	TotalExposures     int64               `json:"totalExposures"`
	TotalConversions   int64               `json:"totalConversions"`
	SignificantResults int                 `json:"significantResults"`
	SRMAlerts          int                 `json:"srmAlerts"`
	MetricCount        int                 `json:"metricCount"`
	Experiments        []experimentSummary `json:"experiments"`
}

func buildOverview(ctx context.Context, ws database.Workspace, call addon.Call) (*workspaceOverview, error) {
	exps, err := listExperiments(ctx, call)
	if err != nil {
		return nil, err
	}
	metrics, err := listMetrics(ctx, call)
	if err != nil {
		return nil, err
	}
	metricMap := make(map[string]experimentsv1alpha1.MetricDefinition, len(metrics))
	for _, m := range metrics {
		metricMap[m.Name] = m
	}

	sort.Slice(exps, func(i, j int) bool {
		return exps[i].Name < exps[j].Name
	})

	out := &workspaceOverview{
		TotalExperiments: len(exps),
		MetricCount:      len(metrics),
		Experiments:      make([]experimentSummary, 0, len(exps)),
	}

	for i := range exps {
		exp := &exps[i]
		results, err := experiments.ComputeResultsWithMetrics(ctx, ws, exp, metricMap)
		if err != nil {
			return nil, err
		}
		state := experiments.EffectiveState(exp.Spec.State)
		if state == experimentsv1alpha1.StateRunning {
			out.RunningExperiments++
		}
		if state == experimentsv1alpha1.StateConcluded && exp.Spec.WinningVariant != "" {
			out.ConcludedWinners++
		}
		if results.Significant {
			out.SignificantResults++
		}
		if results.SampleRatioMismatch || results.SRMWarning {
			out.SRMAlerts++
		}
		out.TotalExposures += results.TotalExposures
		out.TotalConversions += results.TotalConversions
		guardrails := len(exp.Spec.GuardrailMetricRefs) + len(exp.Spec.SecondaryMetricRefs)
		out.Experiments = append(out.Experiments, experimentSummary{
			Name:                 exp.Name,
			DisplayName:          exp.Spec.DisplayName,
			Hypothesis:           exp.Spec.Hypothesis,
			State:                state,
			Owner:                exp.Spec.Owner,
			PrimaryMetricRef:     exp.Spec.PrimaryMetricRef,
			GuardrailCount:       guardrails,
			RepositoryRef:        exp.Spec.RepositoryRef,
			FeatureFlagKey:       exp.Spec.FeatureFlagKey,
			LinkedDocumentRef:    exp.Spec.LinkedDocumentRef,
			LinkedWorkItemRef:    exp.Spec.LinkedWorkItemRef,
			Tags:                 exp.Spec.Tags,
			TrafficAllocationPct: experiments.EffectiveAllocation(exp.Spec.TrafficAllocationPct),
			TargetSampleSize:     exp.Spec.TargetSampleSize,
			TotalExposures:       results.TotalExposures,
			TotalConversions:     results.TotalConversions,
			BestLiftPct:          results.BestLiftPct,
			BestLiftValue:        results.BestLiftValue,
			BestCILower:          results.BestCILower,
			BestCIUpper:          results.BestCIUpper,
			BestPower:            results.BestPower,
			PValue:               results.PValue,
			Significant:          results.Significant,
			SampleRatioMismatch:  results.SampleRatioMismatch,
			SRMWarning:           results.SRMWarning,
			SRMPValue:            results.SRMPValue,
			WinningVariant:       exp.Spec.WinningVariant,
		})
	}
	return out, nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func mayReadExperiments(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    experimentsRes.Group,
		Version:  experimentsRes.Version,
		Resource: experimentsRes.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s experiments failed: %w", verb, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " experiments in this workspace")
	}
	return nil
}

func mayCreateExperiment(ctx context.Context, call addon.Call) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    experimentsRes.Group,
		Version:  experimentsRes.Version,
		Resource: experimentsRes.Resource,
		Verb:     "create",
	})
	if err != nil {
		return fmt.Errorf("checking permission to create experiments failed: %w", err)
	}
	if !allowed {
		return errors.New("you may not create experiments in this workspace")
	}
	return nil
}

func mayUpdateExperiment(ctx context.Context, call addon.Call, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    experimentsRes.Group,
		Version:  experimentsRes.Version,
		Resource: experimentsRes.Resource,
		Name:     name,
		Verb:     "update",
	})
	if err != nil {
		return fmt.Errorf("checking permission to update experiment %q failed: %w", name, err)
	}
	if !allowed {
		return errors.New("you may not update experiments in this workspace")
	}
	return nil
}

func mayReadMetrics(ctx context.Context, call addon.Call) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    metricsRes.Group,
		Version:  metricsRes.Version,
		Resource: metricsRes.Resource,
		Verb:     "list",
	})
	if err != nil {
		return fmt.Errorf("checking permission to list metrics failed: %w", err)
	}
	if !allowed {
		return errors.New("you may not list metrics in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "Database operation failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
