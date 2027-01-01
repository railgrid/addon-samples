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
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/klog/v2"

	formsv1alpha1 "github.com/railgrid/addon-samples/addons/forms/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/forms/forms"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// endpoints exposes read-only workspace backend routes:
//
//	GET .../overview                          KPIs + form cards with submission counts
//	GET .../submissions?formUID=&form=&limit= submissions newest-first
//	GET .../analytics?formUID=&form=          field distributions, rating avg, completion rate
//	GET .../export?formUID=&form=             { filename, csv, count } RFC-4180 CSV export
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{Name: "overview", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			if err := mayAccessForm(r.Context(), call, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			allForms, err := listForms(r.Context(), call.Workspace)
			if err != nil {
				addon.Fail(w, http.StatusInternalServerError, "LookupFailed", err.Error())
				return
			}
			ws := db.Workspace(call.Cluster)
			statsMap, err := forms.AllStats(r.Context(), ws)
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			last7d, err := forms.CountSince(r.Context(), ws, time.Now().UTC().Add(-7*24*time.Hour))
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, buildOverview(allForms, statsMap, last7d))
		}},
		{Name: "submissions", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			q := r.URL.Query()
			formName := strings.TrimSpace(q.Get("form"))
			formUID := strings.TrimSpace(q.Get("formUID"))
			limit, _ := strconv.Atoi(q.Get("limit"))
			if limit <= 0 {
				limit = 100
			}
			if limit > 1000 {
				limit = 1000
			}
			verb := "list"
			if formName != "" {
				verb = "get"
			}
			if err := mayAccessForm(r.Context(), call, formName, verb); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			subs, err := forms.List(r.Context(), db.Workspace(call.Cluster), forms.Filter{
				FormUID:  formUID,
				FormName: formName,
				Limit:    limit,
			})
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, map[string]any{"submissions": subs, "count": len(subs)})
		}},
		{Name: "analytics", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			q := r.URL.Query()
			formName := strings.TrimSpace(q.Get("form"))
			formUID := strings.TrimSpace(q.Get("formUID"))
			if formName == "" && formUID == "" {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "provide form or formUID query parameter")
				return
			}
			verb := "list"
			if formName != "" {
				verb = "get"
			}
			if err := mayAccessForm(r.Context(), call, formName, verb); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			form, err := findForm(r.Context(), call.Workspace, formName, formUID)
			if err != nil {
				handleFormLookupError(w, firstNonEmpty(formName, formUID), err)
				return
			}
			subs, err := forms.List(r.Context(), db.Workspace(call.Cluster), forms.Filter{
				FormUID: string(form.UID),
				Limit:   1000,
			})
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, forms.ComputeAnalytics(form, subs))
		}},
		{Name: "export", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			q := r.URL.Query()
			formName := strings.TrimSpace(q.Get("form"))
			formUID := strings.TrimSpace(q.Get("formUID"))
			if formName == "" && formUID == "" {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "provide form or formUID query parameter")
				return
			}
			verb := "list"
			if formName != "" {
				verb = "get"
			}
			if err := mayAccessForm(r.Context(), call, formName, verb); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			form, err := findForm(r.Context(), call.Workspace, formName, formUID)
			if err != nil {
				handleFormLookupError(w, firstNonEmpty(formName, formUID), err)
				return
			}
			subs, err := forms.List(r.Context(), db.Workspace(call.Cluster), forms.Filter{
				FormUID: string(form.UID),
				Limit:   1000,
			})
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, forms.BuildCSV(form, subs))
		}},
	}
}

func buildOverview(allForms []formsv1alpha1.Form, statsMap map[string]forms.StatsResult, last7d int) forms.Overview {
	sort.Slice(allForms, func(i, j int) bool { return allForms[i].Name < allForms[j].Name })
	ov := forms.Overview{
		TotalForms:        len(allForms),
		SubmissionsLast7d: last7d,
		AvgCompletionRate: "0%",
		Forms:             make([]forms.FormSummary, 0, len(allForms)),
	}
	var rateSum float64
	var rateCount int
	for _, f := range allForms {
		st := forms.EffectiveStatus(f.Spec.Status)
		switch st {
		case formsv1alpha1.FormStatePublished:
			ov.PublishedForms++
		case formsv1alpha1.FormStateClosed:
			ov.ClosedForms++
		default:
			ov.DraftForms++
		}
		stat := statsMap[string(f.UID)]
		ov.TotalSubmissions += stat.SubmissionCount

		condCount := 0
		for _, field := range f.Spec.Fields {
			if field.ShowIfField != "" {
				condCount++
			}
		}

		rate := strings.TrimSpace(f.Status.CompletionRate)
		if rate == "" {
			if stat.SubmissionCount > 0 {
				rate = "100%"
			} else {
				rate = "0%"
			}
		}
		if stat.SubmissionCount > 0 {
			if pct, err := strconv.ParseFloat(strings.TrimSuffix(rate, "%"), 64); err == nil {
				rateSum += pct
				rateCount++
			}
		}

		var createdAt *time.Time
		if !f.CreationTimestamp.IsZero() {
			t := f.CreationTimestamp.UTC()
			createdAt = &t
		}
		ov.Forms = append(ov.Forms, forms.FormSummary{
			Name:                f.Name,
			UID:                 string(f.UID),
			Title:               f.Spec.Title,
			Description:         f.Spec.Description,
			Status:              st,
			Category:            f.Spec.Category,
			FieldCount:          len(f.Spec.Fields),
			AllowAnonymous:      f.Spec.AllowAnonymous,
			Tags:                f.Spec.Tags,
			SubmissionCount:     stat.SubmissionCount,
			LastSubmissionAt:    stat.LastSubmissionAt,
			CompletionRate:      rate,
			CreationTimestamp:   createdAt,
			ConditionalFieldCnt: condCount,
		})
	}
	if rateCount > 0 {
		ov.AvgCompletionRate = fmt.Sprintf("%d%%", int(math.Round(rateSum/float64(rateCount))))
	}
	return ov
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func mayAccessForm(ctx context.Context, call addon.Call, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    formsResource.Group,
		Version:  formsResource.Version,
		Resource: formsResource.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s forms failed: %w", verb, err)
	}
	if !allowed {
		if name == "" {
			return errors.New("you do not have permission to " + verb + " forms in this workspace")
		}
		return fmt.Errorf("you do not have permission to %s form %q in this workspace", verb, name)
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
