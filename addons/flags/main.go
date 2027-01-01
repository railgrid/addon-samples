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

// The flags add-on provides Kubernetes-style feature flags with deterministic
// FNV-1a percentage rollouts, allow/deny targeting lists, per-environment
// rules, and instant kill switches.
//
//	apis/v1alpha1/   the API: cluster-scoped Flag kind
//	crds/            its CustomResourceDefinition, generated from the types
//	evaluate/        deterministic FNV-1a evaluation engine and precedence rules
//	controllers/     watch-driven reconciler updating activeEnvironments & Ready
//	main.go          the add-on: verbs (evaluate, toggle, kill-switch), tools, UI
//	tools.go         MCP tools: evaluate_flag, list_flags_summary, toggle_flag
//	portal/          console micro-frontend built to portal/dist/main.js
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	flagsv1alpha1 "github.com/railgrid/addon-samples/addons/flags/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/flags/controllers"
	"github.com/railgrid/addon-samples/addons/flags/evaluate"
)

//go:embed crds/*.yaml
var crdFiles embed.FS

func crds() fs.FS {
	files, err := fs.Sub(crdFiles, "crds")
	if err != nil {
		panic(err)
	}
	return files
}

// portalDist is the built micro-frontend (portal/dist/main.js).
//
//go:embed all:portal/dist
var portalDist embed.FS

func portalFiles() fs.FS {
	files, err := fs.Sub(portalDist, "portal/dist")
	if err != nil {
		panic(err)
	}
	return files
}

var flagsResource = flagsv1alpha1.SchemeGroupVersion.WithResource("flags")

type evaluateInput struct {
	Environment string `json:"environment"`
	Subject     string `json:"subject,omitempty"`
}

type toggleInput struct {
	Environment    string `json:"environment"`
	Enabled        bool   `json:"enabled"`
	RolloutPercent *int   `json:"rolloutPercent,omitempty"`
	Note           string `json:"note,omitempty"`
}

type toggleOutput struct {
	Flag               string `json:"flag"`
	Key                string `json:"key"`
	Environment        string `json:"environment"`
	Enabled            bool   `json:"enabled"`
	RolloutPercent     int    `json:"rolloutPercent"`
	ActiveEnvironments int    `json:"activeEnvironments"`
	LastToggledBy      string `json:"lastToggledBy"`
	LastToggledAt      string `json:"lastToggledAt"`
	Note               string `json:"note,omitempty"`
}

type killSwitchInput struct {
	Active bool   `json:"active"`
	Note   string `json:"note,omitempty"`
}

type killSwitchOutput struct {
	Flag               string `json:"flag"`
	Key                string `json:"key"`
	KillSwitch         bool   `json:"killSwitch"`
	ActiveEnvironments int    `json:"activeEnvironments"`
	LastToggledBy      string `json:"lastToggledBy"`
	LastToggledAt      string `json:"lastToggledAt"`
	Note               string `json:"note,omitempty"`
}

// applyToggle mutates flag in memory to upsert the requested environment rule
// and update audit status metadata.
func applyToggle(flag *flagsv1alpha1.Flag, env string, enabled bool, rolloutPercent *int, actor string, now time.Time) (flagsv1alpha1.EnvironmentRule, error) {
	env = strings.TrimSpace(env)
	if env == "" {
		return flagsv1alpha1.EnvironmentRule{}, fmt.Errorf("environment is required")
	}
	if len(env) > 64 {
		return flagsv1alpha1.EnvironmentRule{}, fmt.Errorf("environment must be 64 characters or fewer")
	}
	if rolloutPercent != nil && (*rolloutPercent < 0 || *rolloutPercent > 100) {
		return flagsv1alpha1.EnvironmentRule{}, fmt.Errorf("rolloutPercent must be between 0 and 100")
	}

	var updated flagsv1alpha1.EnvironmentRule
	if existing := evaluate.FindEnvironmentRule(flag.Spec.Environments, env); existing != nil {
		existing.Enabled = enabled
		if rolloutPercent != nil {
			existing.RolloutPercent = *rolloutPercent
		}
		updated = *existing
	} else {
		pct := 0
		if rolloutPercent != nil {
			pct = *rolloutPercent
		} else if enabled {
			pct = 100
		}
		updated = flagsv1alpha1.EnvironmentRule{
			Name:           env,
			Enabled:        enabled,
			RolloutPercent: pct,
		}
		flag.Spec.Environments = append(flag.Spec.Environments, updated)
	}

	ts := metav1.NewTime(now.UTC())
	flag.Status.ActiveEnvironments = evaluate.ActiveEnvironments(flag)
	flag.Status.LastToggledBy = actor
	flag.Status.LastToggledAt = &ts
	updateReadyCondition(flag)
	return updated, nil
}

// applyKillSwitch updates flag.Spec.KillSwitch and audit status metadata.
func applyKillSwitch(flag *flagsv1alpha1.Flag, active bool, actor string, now time.Time) {
	flag.Spec.KillSwitch = active
	ts := metav1.NewTime(now.UTC())
	flag.Status.ActiveEnvironments = evaluate.ActiveEnvironments(flag)
	flag.Status.LastToggledBy = actor
	flag.Status.LastToggledAt = &ts
	updateReadyCondition(flag)
}

func updateReadyCondition(flag *flagsv1alpha1.Flag) {
	reason := "Reconciled"
	message := fmt.Sprintf("Flag %q ready across %d active environment(s)", flag.Spec.Key, flag.Status.ActiveEnvironments)
	if flag.Spec.KillSwitch {
		reason = "KillSwitchActive"
		message = fmt.Sprintf("Kill switch active for flag %q; all evaluations return false", flag.Spec.Key)
	}
	meta.SetStatusCondition(&flag.Status.Conditions, metav1.Condition{
		Type:               flagsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: flag.Generation,
	})
}

func getFlag(ctx context.Context, client dynamic.Interface, name string) (*flagsv1alpha1.Flag, error) {
	object, err := client.Resource(flagsResource).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var flag flagsv1alpha1.Flag
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, &flag); err != nil {
		return nil, err
	}
	return &flag, nil
}

func persistFlagAndStatus(ctx context.Context, client dynamic.Interface, flag *flagsv1alpha1.Flag) (*flagsv1alpha1.Flag, error) {
	desiredStatus := flag.Status
	flag.TypeMeta = metav1.TypeMeta{APIVersion: flagsv1alpha1.SchemeGroupVersion.String(), Kind: "Flag"}
	specObj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(flag)
	if err != nil {
		return nil, err
	}
	updatedSpec, err := client.Resource(flagsResource).Update(ctx, &unstructured.Unstructured{Object: specObj}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}

	var saved flagsv1alpha1.Flag
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updatedSpec.Object, &saved); err != nil {
		return nil, err
	}
	saved.Status.ActiveEnvironments = evaluate.ActiveEnvironments(&saved)
	saved.Status.LastToggledBy = desiredStatus.LastToggledBy
	saved.Status.LastToggledAt = desiredStatus.LastToggledAt
	saved.Status.ObservedGeneration = saved.Generation
	updateReadyCondition(&saved)

	statusObj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&saved)
	if err != nil {
		return nil, err
	}
	updatedStatus, err := client.Resource(flagsResource).UpdateStatus(ctx, &unstructured.Unstructured{Object: statusObj}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updatedStatus.Object, &saved); err != nil {
		return nil, err
	}
	return &saved, nil
}

func handleEvaluate(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in evaluateInput
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "body must be {\"input\": {\"environment\": \"...\", \"subject\": \"...\"}}")
		return
	}
	if strings.TrimSpace(in.Environment) == "" {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "environment is required")
		return
	}
	flag, err := getFlag(r.Context(), call.Workspace, call.Name)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no Flag "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the Flag failed")
		return
	}
	addon.Result(w, evaluate.Evaluate(flag, in.Environment, in.Subject))
}

func handleToggle(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in toggleInput
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "body must be {\"input\": {\"environment\": \"...\", \"enabled\": true}}")
		return
	}
	flag, err := getFlag(r.Context(), call.Workspace, call.Name)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no Flag "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the Flag failed")
		return
	}
	now := time.Now().UTC()
	actor := ""
	if call.Caller != nil {
		actor = call.Caller.GetName()
	}
	rule, err := applyToggle(flag, in.Environment, in.Enabled, in.RolloutPercent, actor, now)
	if err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", err.Error())
		return
	}
	saved, err := persistFlagAndStatus(r.Context(), call.Workspace, flag)
	if apierrors.IsConflict(err) {
		addon.Fail(w, http.StatusConflict, "Conflict", "the Flag was modified concurrently; retry")
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "updating the Flag failed")
		return
	}
	toggledAt := now.Format(time.RFC3339)
	if saved.Status.LastToggledAt != nil {
		toggledAt = saved.Status.LastToggledAt.UTC().Format(time.RFC3339)
	}
	addon.Result(w, toggleOutput{
		Flag:               saved.Name,
		Key:                saved.Spec.Key,
		Environment:        rule.Name,
		Enabled:            rule.Enabled,
		RolloutPercent:     rule.RolloutPercent,
		ActiveEnvironments: saved.Status.ActiveEnvironments,
		LastToggledBy:      saved.Status.LastToggledBy,
		LastToggledAt:      toggledAt,
		Note:               strings.TrimSpace(in.Note),
	})
}

func handleKillSwitch(w http.ResponseWriter, r *http.Request, call addon.Call) {
	var in killSwitchInput
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "InvalidInput", "body must be {\"input\": {\"active\": true}}")
		return
	}
	flag, err := getFlag(r.Context(), call.Workspace, call.Name)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no Flag "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the Flag failed")
		return
	}
	now := time.Now().UTC()
	actor := ""
	if call.Caller != nil {
		actor = call.Caller.GetName()
	}
	applyKillSwitch(flag, in.Active, actor, now)
	saved, err := persistFlagAndStatus(r.Context(), call.Workspace, flag)
	if apierrors.IsConflict(err) {
		addon.Fail(w, http.StatusConflict, "Conflict", "the Flag was modified concurrently; retry")
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "updating the Flag failed")
		return
	}
	toggledAt := now.Format(time.RFC3339)
	if saved.Status.LastToggledAt != nil {
		toggledAt = saved.Status.LastToggledAt.UTC().Format(time.RFC3339)
	}
	addon.Result(w, killSwitchOutput{
		Flag:               saved.Name,
		Key:                saved.Spec.Key,
		KillSwitch:         saved.Spec.KillSwitch,
		ActiveEnvironments: saved.Status.ActiveEnvironments,
		LastToggledBy:      saved.Status.LastToggledBy,
		LastToggledAt:      toggledAt,
		Note:               strings.TrimSpace(in.Note),
	})
}

func main() {
	addon.Main(definition())
}

// definition is the add-on: everything it is, in one value, which main runs
// and main_test.go checks installs.
func definition() addon.Addon {
	return addon.Addon{
		Name:        "flags",
		Group:       flagsv1alpha1.GroupName,
		Version:     flagsv1alpha1.Version,
		AddToScheme: flagsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Feature flags with deterministic FNV-1a percentage rollouts, allow/deny targeting lists, and instant kill switches.",
		},
		Verbs: []addon.Verb{
			{Resource: "flags", Name: "evaluate", ReadOnly: true, Handle: handleEvaluate},
			{Resource: "flags", Name: "toggle", Handle: handleToggle},
			{Resource: "flags", Name: "kill-switch", Handle: handleKillSwitch},
		},
		Tools:       tools,
		Controllers: []func(mcmanager.Manager) error{controllers.SetupFlags},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Feature Flags", Path: "flags"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "flags", PathTemplate: "flags/{name}"},
			},
		},
	}
}
