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
	"strconv"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/expenses/expenses"
)

// endpoints defines the GET-only read endpoints of the expenses add-on:
//
//	GET .../overview                                      KPIs, compliance rollup, spend by category, budget bars, recent reports
//	GET .../items?reportUID=&category=&violationsOnly=&limit=   filterable ledger items
//	GET .../summary[?reportUID=&format=csv]               department/category spend, compliance + audit trail (or CSV export)
//	GET .../export[?reportUID=]                           formula-safe RFC-4180 CSV ledger export
//	GET .../integrations                                  RBAC-gated optional Worksuite & Agents availability
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadReports(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := mayReadPolicies(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				reports, err := listReportsDyn(r.Context(), call)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				policies, err := listPoliciesDyn(r.Context(), call)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				ov, err := expenses.BuildOverview(r.Context(), db.Workspace(call.Cluster), reports, policies)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, ov)
			},
		},
		{
			Name: "items",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadReports(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				limit, _ := strconv.Atoi(q.Get("limit"))
				violsOnly := strings.EqualFold(q.Get("violationsOnly"), "true") || q.Get("violationsOnly") == "1"
				items, err := expenses.ListItems(r.Context(), db.Workspace(call.Cluster), expenses.ItemFilter{
					ReportUID:      q.Get("reportUID"),
					Category:       q.Get("category"),
					ViolationsOnly: violsOnly,
					Limit:          limit,
				})
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"items": items})
			},
		},
		{
			Name: "summary",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadReports(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				reportUID := strings.TrimSpace(q.Get("reportUID"))
				if strings.EqualFold(q.Get("format"), "csv") {
					writeCSVExport(w, r, db, call, reportUID)
					return
				}
				reports, err := listReportsDyn(r.Context(), call)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				sum, err := expenses.BuildSummary(r.Context(), db.Workspace(call.Cluster), reports, reportUID)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, sum)
			},
		},
		{
			Name: "export",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadReports(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				reportUID := strings.TrimSpace(r.URL.Query().Get("reportUID"))
				writeCSVExport(w, r, db, call, reportUID)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadReports(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, probeIntegrations(r.Context(), call))
			},
		},
	}
}

func safeFilenameSegment(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
		if b.Len() >= 80 {
			break
		}
	}
	return b.String()
}

func writeCSVExport(w http.ResponseWriter, r *http.Request, db *database.DB, call addon.Call, reportUID string) {
	items, err := expenses.ListItems(r.Context(), db.Workspace(call.Cluster), expenses.ItemFilter{
		ReportUID: reportUID,
		Limit:     1000,
	})
	if err != nil {
		databaseFailed(w, r, err)
		return
	}
	filename := "expenses-ledger.csv"
	if safe := safeFilenameSegment(reportUID); safe != "" {
		filename = "expense-report-" + safe + ".csv"
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(expenses.ExportItemsCSV(items)))
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func mayReadReports(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    expenseReports.Group,
		Version:  expenseReports.Version,
		Resource: expenseReports.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s expensereports: %w", verb, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " expense reports in this workspace")
	}
	return nil
}

func mayCreateReports(ctx context.Context, call addon.Call) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    expenseReports.Group,
		Version:  expenseReports.Version,
		Resource: expenseReports.Resource,
		Verb:     "create",
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for create expensereports: %w", err)
	}
	if !allowed {
		return errors.New("you may not create expense reports in this workspace")
	}
	return nil
}

func mayReadPolicies(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    expensePolicies.Group,
		Version:  expensePolicies.Version,
		Resource: expensePolicies.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s expensepolicies: %w", verb, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " expense policies in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "Expenses backend request failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
