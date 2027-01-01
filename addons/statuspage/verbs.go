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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: statusIncidentsGVR.Resource,
			Name:     "post-update",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := requireAllowed(r.Context(), call, statusIncidentsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Status  string `json:"status"`
					Message string `json:"message"`
					Author  string `json:"author"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := doPostIncidentUpdate(r.Context(), db, call, call.Name, in.Status, in.Message, in.Author)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: statusIncidentsGVR.Resource,
			Name:     "resolve",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := requireAllowed(r.Context(), call, statusIncidentsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Message           string `json:"message"`
					PostmortemSummary string `json:"postmortemSummary"`
					Author            string `json:"author"`
					ResolvedAt        string `json:"resolvedAt"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := doResolveIncident(r.Context(), db, call, call.Name, in.Message, in.PostmortemSummary, in.Author, in.ResolvedAt)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: statusIncidentsGVR.Resource,
			Name:     "publish-postmortem",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := requireAllowed(r.Context(), call, statusIncidentsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in publishPostmortemRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := performPublishPostmortem(r.Context(), db, call, call.Name, in)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: statusIncidentsGVR.Resource,
			Name:     "create-followup-workitem",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := requireAllowed(r.Context(), call, statusIncidentsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in createFollowupWorkItemRequest
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := performCreateFollowupWorkItem(r.Context(), db, call, call.Name, in)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: serviceComponentsGVR.Resource,
			Name:     "set-status",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := requireAllowed(r.Context(), call, serviceComponentsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Status string `json:"status"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				comp, err := doSetComponentStatus(r.Context(), call, call.Name, in.Status)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"name": comp.Name, "status": comp.Spec.Status})
			},
		},
		{
			Resource: serviceComponentsGVR.Resource,
			Name:     "record-uptime",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := requireAllowed(r.Context(), call, serviceComponentsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Day             string  `json:"day"`
					UptimePct       float64 `json:"uptimePct"`
					DowntimeMinutes int     `json:"downtimeMinutes"`
					IncidentsCount  int     `json:"incidentsCount"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := doRecordUptime(r.Context(), db, call, call.Name, in.Day, in.UptimePct, in.DowntimeMinutes, in.IncidentsCount)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: maintenanceWindowsGVR.Resource,
			Name:     "transition",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := requireAllowed(r.Context(), call, maintenanceWindowsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Status string `json:"status"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				mw, err := doTransitionMaintenance(r.Context(), call, call.Name, in.Status)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"name": mw.Name, "status": mw.Spec.Status})
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("expected POST, got %s", r.Method))
	return false
}

func requireAllowed(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group: gvr.Group, Version: gvr.Version, Resource: gvr.Resource, Name: name, Verb: verb,
	})
	if err != nil {
		return fmt.Errorf("checking authorization for %s %s: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		return fmt.Errorf("you are not allowed to %s %s in this workspace", verb, gvr.Resource)
	}
	return nil
}

func failOp(w http.ResponseWriter, r *http.Request, err error) {
	var badInput badInputError
	var ve *verbcall.Error
	switch {
	case errors.As(err, &badInput):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	case apierrors.IsInvalid(err) || apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "InvalidRequest", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case errors.As(err, &ve):
		status := ve.Status
		if status < 400 || status >= 500 {
			status = http.StatusBadGateway
		}
		addon.Fail(w, status, "UpstreamError", ve.Error())
	default:
		databaseFailed(w, r, err)
	}
}

type badInputError struct{ msg string }

func (e badInputError) Error() string { return e.msg }

func callerName(call addon.Call, fallback string) string {
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback)
	}
	if call.Caller != nil && strings.TrimSpace(call.Caller.GetName()) != "" {
		return call.Caller.GetName()
	}
	return "operator"
}

func doPostIncidentUpdate(ctx context.Context, db *database.DB, call addon.Call, name, nextStatus, message, author string) (map[string]any, error) {
	if strings.TrimSpace(message) == "" {
		return nil, badInputError{"message is required"}
	}
	inc, err := getIncident(ctx, call, name)
	if err != nil {
		return nil, err
	}
	targetStatus := statuspage.EffectiveIncidentStatus(inc.Spec.Status)
	if strings.TrimSpace(nextStatus) != "" {
		targetStatus = strings.TrimSpace(nextStatus)
	}
	if err := statuspage.ValidateIncidentStatus(targetStatus); err != nil {
		return nil, badInputError{err.Error()}
	}

	now := time.Now().UTC()
	update, err := statuspage.InsertUpdate(ctx, db.Workspace(call.Cluster), statuspage.IncidentUpdate{
		IncidentUID:  string(inc.UID),
		IncidentName: inc.Name,
		Status:       targetStatus,
		Message:      message,
		Author:       callerName(call, author),
		CreatedAt:    now,
	})
	if err != nil {
		return nil, err
	}

	specChanged := false
	if inc.Spec.Status != targetStatus {
		inc.Spec.Status = targetStatus
		specChanged = true
	}
	if inc.Spec.StartedAt == nil || inc.Spec.StartedAt.IsZero() {
		t := inc.CreationTimestamp
		if t.IsZero() {
			t = metav1.NewTime(now)
		}
		inc.Spec.StartedAt = &t
		specChanged = true
	}
	if targetStatus == statusv1alpha1.IncidentResolved && (inc.Spec.ResolvedAt == nil || inc.Spec.ResolvedAt.IsZero()) {
		t := metav1.NewTime(now)
		inc.Spec.ResolvedAt = &t
		specChanged = true
	}
	if specChanged {
		if err := updateObject(ctx, call, statusIncidentsGVR, inc); err != nil {
			return nil, err
		}
	}

	count, lastAt, err := statuspage.IncidentUpdateStats(ctx, db.Workspace(call.Cluster), string(inc.UID))
	if err == nil {
		inc.Status.UpdateCount = count
		if lastAt != nil {
			lt := metav1.NewTime(*lastAt)
			inc.Status.LastUpdateAt = &lt
		}
		var startedPtr, resolvedPtr *time.Time
		if inc.Spec.StartedAt != nil {
			t := inc.Spec.StartedAt.UTC()
			startedPtr = &t
		}
		if inc.Spec.ResolvedAt != nil {
			t := inc.Spec.ResolvedAt.UTC()
			resolvedPtr = &t
		}
		inc.Status.DurationMinutes = statuspage.DurationMinutes(startedPtr, resolvedPtr, now)
		_ = updateObjectStatus(ctx, call, statusIncidentsGVR, inc)
	}

	return map[string]any{
		"incident":    inc.Name,
		"status":      targetStatus,
		"update":      update,
		"updateCount": inc.Status.UpdateCount,
	}, nil
}

func doResolveIncident(ctx context.Context, db *database.DB, call addon.Call, name, message, postmortem, author, resolvedAtStr string) (map[string]any, error) {
	inc, err := getIncident(ctx, call, name)
	if err != nil {
		return nil, err
	}
	resolvedAt := time.Now().UTC()
	if strings.TrimSpace(resolvedAtStr) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(resolvedAtStr))
		if err != nil {
			return nil, badInputError{"resolvedAt must be RFC 3339"}
		}
		resolvedAt = parsed.UTC()
	}

	inc.Spec.Status = statusv1alpha1.IncidentResolved
	rt := metav1.NewTime(resolvedAt)
	inc.Spec.ResolvedAt = &rt
	if inc.Spec.StartedAt == nil || inc.Spec.StartedAt.IsZero() {
		st := inc.CreationTimestamp
		if st.IsZero() {
			st = metav1.NewTime(resolvedAt)
		}
		inc.Spec.StartedAt = &st
	}
	if strings.TrimSpace(postmortem) != "" {
		inc.Spec.PostmortemSummary = strings.TrimSpace(postmortem)
	}
	if err := updateObject(ctx, call, statusIncidentsGVR, inc); err != nil {
		return nil, err
	}

	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "Incident has been resolved and systems are operating normally."
	}
	update, err := statuspage.InsertUpdate(ctx, db.Workspace(call.Cluster), statuspage.IncidentUpdate{
		IncidentUID:  string(inc.UID),
		IncidentName: inc.Name,
		Status:       statusv1alpha1.IncidentResolved,
		Message:      msg,
		Author:       callerName(call, author),
		CreatedAt:    resolvedAt,
	})
	if err != nil {
		return nil, err
	}

	count, lastAt, err := statuspage.IncidentUpdateStats(ctx, db.Workspace(call.Cluster), string(inc.UID))
	if err == nil {
		inc.Status.UpdateCount = count
		if lastAt != nil {
			lt := metav1.NewTime(*lastAt)
			inc.Status.LastUpdateAt = &lt
		}
		st := inc.Spec.StartedAt.UTC()
		inc.Status.DurationMinutes = statuspage.DurationMinutes(&st, &resolvedAt, resolvedAt)
		_ = updateObjectStatus(ctx, call, statusIncidentsGVR, inc)
	}

	return map[string]any{
		"incident":          inc.Name,
		"status":            inc.Spec.Status,
		"resolvedAt":        resolvedAt.Format(time.RFC3339),
		"postmortemSummary": inc.Spec.PostmortemSummary,
		"durationMinutes":   inc.Status.DurationMinutes,
		"update":            update,
	}, nil
}

func doSetComponentStatus(ctx context.Context, call addon.Call, name, status string) (*statusv1alpha1.ServiceComponent, error) {
	status = strings.TrimSpace(status)
	if err := statuspage.ValidateComponentStatus(status); err != nil {
		return nil, badInputError{err.Error()}
	}
	comp, err := getComponent(ctx, call, name)
	if err != nil {
		return nil, err
	}
	comp.Spec.Status = status
	if err := updateObject(ctx, call, serviceComponentsGVR, comp); err != nil {
		return nil, err
	}
	return comp, nil
}

func doRecordUptime(ctx context.Context, db *database.DB, call addon.Call, name, day string, pct float64, downtime, incidents int) (map[string]any, error) {
	if strings.TrimSpace(day) == "" {
		day = time.Now().UTC().Format("2006-01-02")
	}
	normDay, err := statuspage.ValidateUptimeSample(day, pct, downtime, incidents)
	if err != nil {
		return nil, badInputError{err.Error()}
	}
	comp, err := getComponent(ctx, call, name)
	if err != nil {
		return nil, err
	}
	wsDB := db.Workspace(call.Cluster)
	sample, err := statuspage.UpsertDailyUptime(ctx, wsDB, statuspage.DailyUptime{
		ComponentUID:    string(comp.UID),
		ComponentName:   comp.Name,
		Day:             normDay,
		UptimePct:       pct,
		DowntimeMinutes: downtime,
		IncidentsCount:  incidents,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	rows, err := statuspage.ListComponentUptime(ctx, wsDB, string(comp.UID), "", 90, now)
	if err != nil {
		return nil, err
	}
	stats := statuspage.ComputeUptimeStats(rows, now)
	comp.Status.Uptime30d = stats.Uptime30d
	comp.Status.Uptime90d = stats.Uptime90d
	_ = updateObjectStatus(ctx, call, serviceComponentsGVR, comp)

	return map[string]any{
		"component": comp.Name,
		"sample":    sample,
		"uptime30d": stats.Uptime30d,
		"uptime90d": stats.Uptime90d,
	}, nil
}

func doTransitionMaintenance(ctx context.Context, call addon.Call, name, status string) (*statusv1alpha1.MaintenanceWindow, error) {
	status = strings.TrimSpace(status)
	if err := statuspage.ValidateMaintenanceStatus(status); err != nil {
		return nil, badInputError{err.Error()}
	}
	mw, err := getMaintenance(ctx, call, name)
	if err != nil {
		return nil, err
	}
	mw.Spec.Status = status
	if err := updateObject(ctx, call, maintenanceWindowsGVR, mw); err != nil {
		return nil, err
	}
	return mw, nil
}

func getComponent(ctx context.Context, call addon.Call, name string) (*statusv1alpha1.ServiceComponent, error) {
	u, err := call.Workspace.Resource(serviceComponentsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out statusv1alpha1.ServiceComponent
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getIncident(ctx context.Context, call addon.Call, name string) (*statusv1alpha1.StatusIncident, error) {
	u, err := call.Workspace.Resource(statusIncidentsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out statusv1alpha1.StatusIncident
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getMaintenance(ctx context.Context, call addon.Call, name string) (*statusv1alpha1.MaintenanceWindow, error) {
	u, err := call.Workspace.Resource(maintenanceWindowsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out statusv1alpha1.MaintenanceWindow
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateObject(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, obj any) error {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(gvr).Update(ctx, &unstructured.Unstructured{Object: m}, metav1.UpdateOptions{})
	return err
}

func updateObjectStatus(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, obj any) error {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(gvr).UpdateStatus(ctx, &unstructured.Unstructured{Object: m}, metav1.UpdateOptions{})
	return err
}

func createObject(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, obj any) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	return call.Workspace.Resource(gvr).Create(ctx, &unstructured.Unstructured{Object: m}, metav1.CreateOptions{})
}
