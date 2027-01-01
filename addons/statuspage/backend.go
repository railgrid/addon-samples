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
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "summary",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := requireAllowed(r.Context(), call, serviceComponentsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireAllowed(r.Context(), call, statusIncidentsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := requireAllowed(r.Context(), call, maintenanceWindowsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				sum, err := loadSummary(r.Context(), db, call)
				if err != nil {
					failOp(w, r, err)
					return
				}
				addon.Result(w, sum)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				compErr := requireAllowed(r.Context(), call, serviceComponentsGVR, "", "list")
				incErr := requireAllowed(r.Context(), call, statusIncidentsGVR, "", "list")
				if compErr != nil && incErr != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", "you are not allowed to inspect workspace integrations in this workspace")
					return
				}
				addon.Result(w, gatherIntegrations(r.Context(), call))
			},
		},
		{
			Name: "updates",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				q := r.URL.Query()
				incidentUID := strings.TrimSpace(q.Get("incidentUID"))
				incidentName := strings.TrimSpace(q.Get("incident"))
				if incidentName == "" {
					incidentName = call.Name
				}
				if incidentName != "" {
					if err := requireAllowed(r.Context(), call, statusIncidentsGVR, incidentName, "get"); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
					if incidentUID != "" {
						inc, err := getIncident(r.Context(), call, incidentName)
						if err != nil {
							failOp(w, r, err)
							return
						}
						if string(inc.UID) != incidentUID {
							addon.Fail(w, http.StatusBadRequest, "BadInput", "incidentUID does not match incident")
							return
						}
					}
				} else {
					if err := requireAllowed(r.Context(), call, statusIncidentsGVR, "", "list"); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
				}
				rows, err := statuspage.ListUpdates(r.Context(), db.Workspace(call.Cluster), incidentUID, incidentName)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"updates": rows})
			},
		},
		{
			Name: "uptime",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				q := r.URL.Query()
				componentUID := strings.TrimSpace(q.Get("componentUID"))
				componentName := strings.TrimSpace(q.Get("component"))
				if componentName == "" {
					componentName = call.Name
				}
				if componentName != "" {
					if err := requireAllowed(r.Context(), call, serviceComponentsGVR, componentName, "get"); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
					if componentUID != "" {
						comp, err := getComponent(r.Context(), call, componentName)
						if err != nil {
							failOp(w, r, err)
							return
						}
						if string(comp.UID) != componentUID {
							addon.Fail(w, http.StatusBadRequest, "BadInput", "componentUID does not match component")
							return
						}
					}
				} else {
					if err := requireAllowed(r.Context(), call, serviceComponentsGVR, "", "list"); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
				}
				days := 90
				if raw := strings.TrimSpace(q.Get("days")); raw != "" {
					parsed, err := strconv.Atoi(raw)
					if err != nil || parsed <= 0 || parsed > 365 {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "days must be an integer between 1 and 365")
						return
					}
					days = parsed
				}
				now := time.Now().UTC()
				rows, err := statuspage.ListComponentUptime(r.Context(), db.Workspace(call.Cluster), componentUID, componentName, days, now)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				stats := statuspage.ComputeUptimeStats(rows, now)
				addon.Result(w, map[string]any{
					"days":          days,
					"samples":       rows,
					"uptime30d":     stats.Uptime30d,
					"uptime90d":     stats.Uptime90d,
					"averageUptime": statuspage.FormatUptime(statuspage.AverageUptime(rows)),
				})
			},
		},
	}
}

func loadSummary(ctx context.Context, db *database.DB, call addon.Call) (statuspage.Summary, error) {
	comps, err := listComponents(ctx, call)
	if err != nil {
		return statuspage.Summary{}, err
	}
	incs, err := listIncidents(ctx, call)
	if err != nil {
		return statuspage.Summary{}, err
	}
	mws, err := listMaintenances(ctx, call)
	if err != nil {
		return statuspage.Summary{}, err
	}
	now := time.Now().UTC()
	uptimeMap, err := statuspage.ListWorkspaceUptimeMap(ctx, db.Workspace(call.Cluster), 90, now)
	if err != nil {
		return statuspage.Summary{}, err
	}
	return statuspage.BuildSummary(now, comps, incs, mws, uptimeMap), nil
}

func listComponents(ctx context.Context, call addon.Call) ([]statusv1alpha1.ServiceComponent, error) {
	ul, err := call.Workspace.Resource(serviceComponentsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]statusv1alpha1.ServiceComponent, 0, len(ul.Items))
	for _, item := range ul.Items {
		var c statusv1alpha1.ServiceComponent
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func listIncidents(ctx context.Context, call addon.Call) ([]statusv1alpha1.StatusIncident, error) {
	ul, err := call.Workspace.Resource(statusIncidentsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]statusv1alpha1.StatusIncident, 0, len(ul.Items))
	for _, item := range ul.Items {
		var inc statusv1alpha1.StatusIncident
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &inc); err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, nil
}

func listMaintenances(ctx context.Context, call addon.Call) ([]statusv1alpha1.MaintenanceWindow, error) {
	ul, err := call.Workspace.Resource(maintenanceWindowsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]statusv1alpha1.MaintenanceWindow, 0, len(ul.Items))
	for _, item := range ul.Items {
		var mw statusv1alpha1.MaintenanceWindow
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &mw); err != nil {
			return nil, err
		}
		out = append(out, mw)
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

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "Statuspage backend call failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "ServiceUnavailable", "the statuspage backend cannot serve this request right now; try again shortly")
}
