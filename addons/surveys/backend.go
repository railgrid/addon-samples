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
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/surveys/surveys"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// endpoints serve read-only workspace analytics across Surveys, Campaigns, and
// survey_responses:
//
//	GET .../overview
//	GET .../nps?survey=<name>
//	GET .../responses?survey=<name>&sentiment=<>&segment=<>&tag=<>&q=<>&limit=100[&format=csv]
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{Name: "overview", Handle: handleOverview(db)},
		{Name: "nps", Handle: handleNPS(db)},
		{Name: "responses", Handle: handleResponses(db)},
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

func mayReadSurveys(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    surveysResource.Group,
		Version:  surveysResource.Version,
		Resource: surveysResource.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking whether you may %s surveys failed: %w", verb, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " surveys in this workspace")
	}
	return nil
}

func mayReadCampaigns(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    campaignsResource.Group,
		Version:  campaignsResource.Version,
		Resource: campaignsResource.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking whether you may %s campaigns failed: %w", verb, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " campaigns in this workspace")
	}
	return nil
}

func listSurveys(ctx context.Context, call addon.Call) ([]surveysv1alpha1.Survey, error) {
	list, err := call.Workspace.Resource(surveysResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]surveysv1alpha1.Survey, 0, len(list.Items))
	for _, item := range list.Items {
		var s surveysv1alpha1.Survey
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func listCampaigns(ctx context.Context, call addon.Call) ([]surveysv1alpha1.Campaign, error) {
	list, err := call.Workspace.Resource(campaignsResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]surveysv1alpha1.Campaign, 0, len(list.Items))
	for _, item := range list.Items {
		var c surveysv1alpha1.Campaign
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func handleOverview(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		if err := mayReadSurveys(r.Context(), call, ""); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		if err := mayReadCampaigns(r.Context(), call, ""); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		allSurveys, err := listSurveys(r.Context(), call)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		allCampaigns, err := listCampaigns(r.Context(), call)
		if err != nil {
			handleKubeError(w, err)
			return
		}

		ws := db.Workspace(call.Cluster)
		var (
			liveSurveys     int
			totalResponses  int64
			npsProm         int64
			npsPass         int64
			npsDet          int64
			csatPos         int64
			csatNeu         int64
			csatNeg         int64
			allPromoters    int64
			allPassives     int64
			allDetractors   int64
			activeCampaigns int
		)
		surveyItems := make([]map[string]any, 0, len(allSurveys))
		for _, s := range allSurveys {
			if s.Spec.State == surveysv1alpha1.SurveyStateLive {
				liveSurveys++
			}
			surveyType := s.Spec.Type
			if surveyType == "" {
				surveyType = surveysv1alpha1.SurveyTypeNPS
			}
			rollup, rerr := surveys.SummarizeSurvey(r.Context(), ws, string(s.UID), surveyType)
			if rerr != nil {
				databaseFailed(w, r, rerr)
				return
			}
			totalResponses += rollup.ResponseCount
			allPromoters += rollup.PromotersCount
			allPassives += rollup.PassivesCount
			allDetractors += rollup.DetractorsCount
			switch surveyType {
			case surveysv1alpha1.SurveyTypeNPS:
				npsProm += rollup.PromotersCount
				npsPass += rollup.PassivesCount
				npsDet += rollup.DetractorsCount
			case surveysv1alpha1.SurveyTypeCSAT:
				csatPos += rollup.PromotersCount
				csatNeu += rollup.PassivesCount
				csatNeg += rollup.DetractorsCount
			}
			surveyItems = append(surveyItems, map[string]any{
				"name":            s.Name,
				"title":           s.Spec.Title,
				"type":            surveyType,
				"state":           s.Spec.State,
				"score":           rollup.Score,
				"responseCount":   rollup.ResponseCount,
				"promotersCount":  rollup.PromotersCount,
				"passivesCount":   rollup.PassivesCount,
				"detractorsCount": rollup.DetractorsCount,
				"lastResponseAt":  rollup.LastResponseAt,
			})
		}

		campaignItems := make([]map[string]any, 0, len(allCampaigns))
		for _, c := range allCampaigns {
			if c.Spec.State == surveysv1alpha1.CampaignStateActive {
				activeCampaigns++
			}
			campaignItems = append(campaignItems, map[string]any{
				"name":            c.Name,
				"displayName":     c.Spec.DisplayName,
				"surveyRef":       c.Spec.SurveyRef,
				"channel":         c.Spec.Channel,
				"state":           c.Spec.State,
				"targetResponses": c.Spec.TargetResponses,
				"responseCount":   c.Status.ResponseCount,
				"completionPct":   c.Status.CompletionPct,
				"score":           c.Status.Score,
			})
		}

		headlineNPS := surveys.ComputeScore(surveysv1alpha1.SurveyTypeNPS, npsProm, npsPass, npsDet)
		avgCSAT := surveys.ComputeScore(surveysv1alpha1.SurveyTypeCSAT, csatPos, csatNeu, csatNeg)
		addon.Result(w, map[string]any{
			"liveSurveys":     liveSurveys,
			"totalSurveys":    len(allSurveys),
			"activeCampaigns": activeCampaigns,
			"totalCampaigns":  len(allCampaigns),
			"totalResponses":  totalResponses,
			"headlineNps":     headlineNPS,
			"avgCsat":         avgCSAT,
			"hasNps":          (npsProm + npsPass + npsDet) > 0,
			"hasCsat":         (csatPos + csatNeu + csatNeg) > 0,
			"promotersCount":  allPromoters,
			"passivesCount":   allPassives,
			"detractorsCount": allDetractors,
			"surveys":         surveyItems,
			"campaigns":       campaignItems,
		})
	}
}

func handleNPS(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		surveyName := strings.TrimSpace(r.URL.Query().Get("survey"))
		if surveyName == "" {
			surveyName = strings.TrimSpace(call.Name)
		}
		if surveyName == "" {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "survey query parameter is required")
			return
		}
		if err := mayReadSurveys(r.Context(), call, surveyName); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		survey, err := getSurvey(r.Context(), call, surveyName)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		rows, err := surveys.ListResponses(r.Context(), db.Workspace(call.Cluster), surveys.Filter{
			SurveyUID: string(survey.UID),
			Limit:     1000,
		})
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		surveyType := survey.Spec.Type
		if surveyType == "" {
			surveyType = surveysv1alpha1.SurveyTypeNPS
		}
		summary := surveys.ComputeSummary(surveyType, rows, time.Now().UTC())
		addon.Result(w, map[string]any{
			"survey":  survey.Name,
			"title":   survey.Spec.Title,
			"state":   survey.Spec.State,
			"summary": summary,
		})
	}
}

func handleResponses(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		q := r.URL.Query()
		surveyName := strings.TrimSpace(q.Get("survey"))
		if err := mayReadSurveys(r.Context(), call, surveyName); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var surveyUID string
		if surveyName != "" {
			s, err := getSurvey(r.Context(), call, surveyName)
			if err != nil {
				handleKubeError(w, err)
				return
			}
			surveyUID = string(s.UID)
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit <= 0 || limit > 1000 {
			limit = 100
		}
		rows, err := surveys.ListResponses(r.Context(), db.Workspace(call.Cluster), surveys.Filter{
			SurveyUID:  surveyUID,
			SurveyName: surveyName,
			Campaign:   q.Get("campaign"),
			Sentiment:  q.Get("sentiment"),
			Segment:    q.Get("segment"),
			Tag:        q.Get("tag"),
			Query:      q.Get("q"),
			Limit:      limit,
		})
		if err != nil {
			if strings.Contains(err.Error(), "invalid sentiment filter") {
				addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
				return
			}
			databaseFailed(w, r, err)
			return
		}

		if strings.EqualFold(q.Get("format"), "csv") {
			data, err := surveys.ExportCSV(rows)
			if err != nil {
				addon.Fail(w, http.StatusInternalServerError, "ExportFailed", err.Error())
				return
			}
			filename := "survey-responses.csv"
			if surveyName != "" {
				filename = surveyName + "-responses.csv"
			}
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}

		addon.Result(w, map[string]any{
			"responses": rows,
			"count":     len(rows),
		})
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The surveys database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
