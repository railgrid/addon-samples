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
	"fmt"
	"net/http"
	"strconv"
	"time"

	"k8s.io/klog/v2"

	"github.com/railgrid/addon-samples/addons/uptime/uptime"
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
				if err := mayAccess(r.Context(), call, monitorsGVR, "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				monitors, err := listMonitors(r.Context(), call)
				if err != nil {
					writeMappedError(w, err)
					return
				}
				windows, err := listWindows(r.Context(), call)
				if err != nil {
					writeMappedError(w, err)
					return
				}
				overview, err := uptime.BuildOverview(r.Context(), db.Workspace(call.Cluster), monitors, windows, time.Now().UTC())
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, overview)
			},
		},
		{
			Name: "checks",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, monitorsGVR, "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				limit := uptime.DefaultCheckLimit
				if raw := q.Get("limit"); raw != "" {
					parsed, err := strconv.Atoi(raw)
					if err != nil || parsed <= 0 {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "limit must be a positive integer")
						return
					}
					limit = parsed
				}
				monitorName := q.Get("monitor")
				monitorUID := q.Get("monitorUID")
				if monitorName != "" && monitorUID != "" {
					mon, err := getMonitor(r.Context(), call, monitorName)
					if err != nil {
						writeMappedError(w, err)
						return
					}
					if string(mon.UID) != monitorUID {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "monitorUID does not match monitor name")
						return
					}
				}
				checks, err := uptime.ListChecks(r.Context(), db.Workspace(call.Cluster), uptime.CheckFilter{
					MonitorUID:  monitorUID,
					MonitorName: monitorName,
					Search:      q.Get("search"),
					Limit:       limit,
				})
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"checks": checks})
			},
		},
		{
			Name: "sla",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, monitorsGVR, "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				days := 30
				if raw := r.URL.Query().Get("days"); raw != "" {
					parsed, err := strconv.Atoi(raw)
					if err != nil || parsed <= 0 || parsed > 365 {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "days must be between 1 and 365")
						return
					}
					days = parsed
				}
				report, err := uptime.BuildSLAReport(r.Context(), db.Workspace(call.Cluster), days, time.Now().UTC())
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, report)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, monitorsGVR, "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, gatherIntegrations(r.Context(), call))
			},
		},
	}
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
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
