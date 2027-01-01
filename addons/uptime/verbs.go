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

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/uptime"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

var (
	monitorsGVR = uptimev1alpha1.SchemeGroupVersion.WithResource("uptimemonitors")
	policiesGVR = uptimev1alpha1.SchemeGroupVersion.WithResource("alertpolicies")
	windowsGVR  = uptimev1alpha1.SchemeGroupVersion.WithResource("maintenancewindows")
)

type recordCheckInput struct {
	Status           string `json:"status"`
	StatusCode       int    `json:"statusCode,omitempty"`
	LatencyMs        int    `json:"latencyMs,omitempty"`
	Region           string `json:"region,omitempty"`
	SSLDaysRemaining *int   `json:"sslDaysRemaining,omitempty"`
	ErrorMessage     string `json:"errorMessage,omitempty"`
	CheckedAt        string `json:"checkedAt,omitempty"`
}

type acknowledgeInput struct {
	Acknowledged *bool `json:"acknowledged,omitempty"`
}

type transitionInput struct {
	Status string `json:"status"`
}

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "uptimemonitors",
			Name:     "record-check",
			Handle:   handleRecordCheck(db),
		},
		{
			Resource: "uptimemonitors",
			Name:     "pause",
			Handle:   handleSetPaused(db, true),
		},
		{
			Resource: "uptimemonitors",
			Name:     "resume",
			Handle:   handleSetPaused(db, false),
		},
		{
			Resource: "uptimemonitors",
			Name:     "acknowledge",
			Handle:   handleAcknowledge(),
		},
		{
			Resource: "uptimemonitors",
			Name:     "publish-sla-report",
			Handle:   handlePublishSLAReport(db),
		},
		{
			Resource: "uptimemonitors",
			Name:     "create-remediation-workitem",
			Handle:   handleCreateRemediationWorkItem(db),
		},
		{
			Resource: "maintenancewindows",
			Name:     "transition",
			Handle:   handleTransitionWindow(),
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s/%s only accepts POST", call.Resource, call.Verb))
	return false
}

var mayAccess = func(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, verb, name string) error {
	return mayAccessSubresource(ctx, call, gvr, "", verb, name)
}

var mayAccessSubresource = func(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, subresource, verb, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:       gvr.Group,
		Version:     gvr.Version,
		Resource:    gvr.Resource,
		Subresource: subresource,
		Name:        name,
		Verb:        verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		target := gvr.Resource
		if subresource != "" {
			target += "/" + subresource
		}
		return fmt.Errorf("forbidden: caller may not %s %s in this workspace", verb, target)
	}
	return nil
}

func handleRecordCheck(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayAccess(r.Context(), call, monitorsGVR, "update", call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in recordCheckInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		check, mon, err := recordCheckAndRecompute(r.Context(), db, call, call.Name, in)
		if err != nil {
			var bi badInputError
			if errors.As(err, &bi) ||
				apierrors.IsNotFound(err) ||
				apierrors.IsForbidden(err) ||
				apierrors.IsUnauthorized(err) ||
				apierrors.IsInvalid(err) ||
				apierrors.IsBadRequest(err) ||
				apierrors.IsConflict(err) {
				writeMappedError(w, err)
				return
			}
			var ve *verbcall.Error
			if errors.As(err, &ve) {
				writeMappedError(w, err)
				return
			}
			databaseFailed(w, r, err)
			return
		}
		addon.Result(w, map[string]any{"check": check, "monitor": mon})
	}
}

func handleSetPaused(db *database.DB, paused bool) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayAccess(r.Context(), call, monitorsGVR, "update", call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		mon, err := setMonitorPaused(r.Context(), db, call, call.Name, paused)
		if err != nil {
			writeMappedError(w, err)
			return
		}
		addon.Result(w, map[string]any{"monitor": mon})
	}
}

func handleAcknowledge() func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayAccess(r.Context(), call, monitorsGVR, "update", call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in acknowledgeInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		ack := true
		if in.Acknowledged != nil {
			ack = *in.Acknowledged
		}
		mon, err := getMonitor(r.Context(), call, call.Name)
		if err != nil {
			writeMappedError(w, err)
			return
		}
		mon.Status.Acknowledged = ack
		updated, err := updateMonitorStatus(r.Context(), call, mon)
		if err != nil {
			writeMappedError(w, err)
			return
		}
		addon.Result(w, map[string]any{"monitor": updated})
	}
}

func handlePublishSLAReport(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayAccess(r.Context(), call, monitorsGVR, "update", call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in publishSLAReportRequest
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, err := performPublishSLAReport(r.Context(), db, call, call.Name, in)
		if err != nil {
			writeMappedError(w, err)
			return
		}
		addon.Result(w, res)
	}
}

func handleCreateRemediationWorkItem(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayAccess(r.Context(), call, monitorsGVR, "update", call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in createRemediationWorkItemRequest
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, err := performCreateRemediationWorkItem(r.Context(), db, call, call.Name, in)
		if err != nil {
			writeMappedError(w, err)
			return
		}
		addon.Result(w, res)
	}
}

func handleTransitionWindow() func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayAccess(r.Context(), call, windowsGVR, "update", call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in transitionInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		next := uptimev1alpha1.MaintenanceStatus(strings.ToLower(strings.TrimSpace(in.Status)))
		mw, err := getWindow(r.Context(), call, call.Name)
		if err != nil {
			writeMappedError(w, err)
			return
		}
		if err := uptime.ValidateMaintenanceTransition(mw.Spec.Status, next); err != nil {
			addon.Fail(w, http.StatusBadRequest, "InvalidTransition", err.Error())
			return
		}
		mw.Spec.Status = next
		updated, err := updateWindow(r.Context(), call, mw)
		if err != nil {
			writeMappedError(w, err)
			return
		}
		addon.Result(w, map[string]any{"maintenanceWindow": updated})
	}
}

func recordCheckAndRecompute(ctx context.Context, db *database.DB, call addon.Call, name string, in recordCheckInput) (uptime.Check, *uptimev1alpha1.UptimeMonitor, error) {
	mon, err := getMonitor(ctx, call, name)
	if err != nil {
		return uptime.Check{}, nil, err
	}
	checkedAt := time.Now().UTC()
	if strings.TrimSpace(in.CheckedAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(in.CheckedAt))
		if err != nil {
			return uptime.Check{}, nil, badInputError{msg: fmt.Sprintf("checkedAt must be RFC 3339: %v", err)}
		}
		checkedAt = parsed.UTC()
	}
	region := strings.TrimSpace(in.Region)
	if region == "" {
		region = mon.Spec.Region
	}
	if region == "" {
		region = "global"
	}
	candidate := uptime.Check{
		MonitorUID:       string(mon.UID),
		MonitorName:      mon.Name,
		Region:           region,
		Status:           in.Status,
		StatusCode:       in.StatusCode,
		LatencyMs:        in.LatencyMs,
		SSLDaysRemaining: in.SSLDaysRemaining,
		ErrorMessage:     in.ErrorMessage,
		CheckedAt:        checkedAt,
	}
	if err := uptime.ValidateCheck(&candidate); err != nil {
		return uptime.Check{}, nil, badInputError{msg: err.Error()}
	}
	check, err := uptime.InsertCheck(ctx, db.Workspace(call.Cluster), candidate)
	if err != nil {
		return uptime.Check{}, nil, err
	}
	updated, err := recomputeMonitorStatus(ctx, db, call, mon, time.Now().UTC())
	if err != nil {
		return check, nil, err
	}
	return check, updated, nil
}

func setMonitorPaused(ctx context.Context, db *database.DB, call addon.Call, name string, paused bool) (*uptimev1alpha1.UptimeMonitor, error) {
	mon, err := getMonitor(ctx, call, name)
	if err != nil {
		return nil, err
	}
	mon.Spec.Paused = paused
	updated, err := updateMonitor(ctx, call, mon)
	if err != nil {
		return nil, err
	}
	return recomputeMonitorStatus(ctx, db, call, updated, time.Now().UTC())
}

func recomputeMonitorStatus(ctx context.Context, db *database.DB, call addon.Call, mon *uptimev1alpha1.UptimeMonitor, now time.Time) (*uptimev1alpha1.UptimeMonitor, error) {
	var policy *uptimev1alpha1.AlertPolicy
	if mon.Spec.AlertPolicyRef != "" {
		if p, err := getPolicy(ctx, call, mon.Spec.AlertPolicyRef); err == nil {
			policy = p
		}
	}
	windows, err := listWindows(ctx, call)
	if err != nil {
		return nil, err
	}
	checks, err := uptime.ListChecksSince(ctx, db.Workspace(call.Cluster), string(mon.UID), now.Add(-30*24*time.Hour), 2000)
	if err != nil {
		return nil, err
	}
	inMaint := uptime.IsMonitorInMaintenance(windows, mon.Name, now)
	derived := uptime.DeriveMetrics(mon, checks, policy, inMaint, now)
	mon.Status.State = derived.State
	mon.Status.Uptime24h = derived.Uptime24h
	mon.Status.Uptime30d = derived.Uptime30d
	mon.Status.P50LatencyMs = derived.P50LatencyMs
	mon.Status.P95LatencyMs = derived.P95LatencyMs
	mon.Status.LastStatusCode = derived.LastStatusCode
	mon.Status.LastCheckedAt = derived.LastCheckedAt
	mon.Status.ConsecutiveFailures = derived.ConsecutiveFailures
	mon.Status.SSLDaysRemaining = derived.SSLDaysRemaining
	mon.Status.Acknowledged = derived.Acknowledged
	mon.Status.ObservedGeneration = mon.Generation
	meta.SetStatusCondition(&mon.Status.Conditions, metav1.Condition{
		Type:               uptimev1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("State is %s (%d checks in 30d window).", derived.State, len(checks)),
		ObservedGeneration: mon.Generation,
	})
	return updateMonitorStatus(ctx, call, mon)
}

func fromUnstructured[T any](u *unstructured.Unstructured) (*T, error) {
	var obj T
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &obj); err != nil {
		return nil, err
	}
	return &obj, nil
}

func toUnstructured(obj any) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}

func getMonitor(ctx context.Context, call addon.Call, name string) (*uptimev1alpha1.UptimeMonitor, error) {
	if call.Workspace == nil {
		return nil, errors.New("workspace client unavailable")
	}
	u, err := call.Workspace.Resource(monitorsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[uptimev1alpha1.UptimeMonitor](u)
}

func listMonitors(ctx context.Context, call addon.Call) ([]uptimev1alpha1.UptimeMonitor, error) {
	if call.Workspace == nil {
		return nil, errors.New("workspace client unavailable")
	}
	uList, err := call.Workspace.Resource(monitorsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]uptimev1alpha1.UptimeMonitor, 0, len(uList.Items))
	for i := range uList.Items {
		m, err := fromUnstructured[uptimev1alpha1.UptimeMonitor](&uList.Items[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, nil
}

func createMonitorObj(ctx context.Context, call addon.Call, mon *uptimev1alpha1.UptimeMonitor) (*uptimev1alpha1.UptimeMonitor, error) {
	mon.TypeMeta = metav1.TypeMeta{APIVersion: uptimev1alpha1.GroupName + "/" + uptimev1alpha1.Version, Kind: "UptimeMonitor"}
	u, err := toUnstructured(mon)
	if err != nil {
		return nil, err
	}
	created, err := call.Workspace.Resource(monitorsGVR).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[uptimev1alpha1.UptimeMonitor](created)
}

func updateMonitor(ctx context.Context, call addon.Call, mon *uptimev1alpha1.UptimeMonitor) (*uptimev1alpha1.UptimeMonitor, error) {
	u, err := toUnstructured(mon)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(monitorsGVR).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[uptimev1alpha1.UptimeMonitor](updated)
}

func updateMonitorStatus(ctx context.Context, call addon.Call, mon *uptimev1alpha1.UptimeMonitor) (*uptimev1alpha1.UptimeMonitor, error) {
	u, err := toUnstructured(mon)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(monitorsGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[uptimev1alpha1.UptimeMonitor](updated)
}

func getPolicy(ctx context.Context, call addon.Call, name string) (*uptimev1alpha1.AlertPolicy, error) {
	u, err := call.Workspace.Resource(policiesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[uptimev1alpha1.AlertPolicy](u)
}

func getWindow(ctx context.Context, call addon.Call, name string) (*uptimev1alpha1.MaintenanceWindow, error) {
	if call.Workspace == nil {
		return nil, errors.New("workspace client unavailable")
	}
	u, err := call.Workspace.Resource(windowsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[uptimev1alpha1.MaintenanceWindow](u)
}

func listWindows(ctx context.Context, call addon.Call) ([]uptimev1alpha1.MaintenanceWindow, error) {
	if call.Workspace == nil {
		return nil, errors.New("workspace client unavailable")
	}
	uList, err := call.Workspace.Resource(windowsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]uptimev1alpha1.MaintenanceWindow, 0, len(uList.Items))
	for i := range uList.Items {
		w, err := fromUnstructured[uptimev1alpha1.MaintenanceWindow](&uList.Items[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, nil
}

func updateWindow(ctx context.Context, call addon.Call, mw *uptimev1alpha1.MaintenanceWindow) (*uptimev1alpha1.MaintenanceWindow, error) {
	u, err := toUnstructured(mw)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(windowsGVR).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[uptimev1alpha1.MaintenanceWindow](updated)
}
