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
	"encoding/json"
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

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/surveys/surveys"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "surveys",
			Name:     "launch",
			Handle:   handleLaunchSurvey(db),
		},
		{
			Resource: "surveys",
			Name:     "close",
			Handle:   handleCloseSurvey(db),
		},
		{
			Resource: "surveys",
			Name:     "record-response",
			Handle:   handleRecordResponse(db),
		},
		{
			Resource: "surveys",
			Name:     "tag-response",
			Handle:   handleTagResponse(db),
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only, not %s", call.Resource, r.Method))
	return false
}

func mayUpdateSurvey(ctx context.Context, call addon.Call, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    surveysResource.Group,
		Version:  surveysResource.Version,
		Resource: surveysResource.Resource,
		Name:     name,
		Verb:     "update",
	})
	if err != nil {
		return fmt.Errorf("checking authorization to update survey %q failed: %w", name, err)
	}
	if !allowed {
		return fmt.Errorf("you may not update survey %q in this workspace", name)
	}
	return nil
}

func getSurvey(ctx context.Context, call addon.Call, name string) (*surveysv1alpha1.Survey, error) {
	u, err := call.Workspace.Resource(surveysResource).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var survey surveysv1alpha1.Survey
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &survey); err != nil {
		return nil, err
	}
	return &survey, nil
}

func updateSurvey(ctx context.Context, call addon.Call, survey *surveysv1alpha1.Survey) (*surveysv1alpha1.Survey, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(survey)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	updated, err := call.Workspace.Resource(surveysResource).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out surveysv1alpha1.Survey
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateSurveyStatus(ctx context.Context, call addon.Call, survey *surveysv1alpha1.Survey, rollup surveys.Rollup) (*surveysv1alpha1.Survey, error) {
	survey.Status.ResponseCount = rollup.ResponseCount
	survey.Status.Score = rollup.Score
	survey.Status.PromotersCount = rollup.PromotersCount
	survey.Status.PassivesCount = rollup.PassivesCount
	survey.Status.DetractorsCount = rollup.DetractorsCount
	if rollup.LastResponseAt != nil {
		ts := metav1.NewTime(*rollup.LastResponseAt)
		survey.Status.LastResponseAt = &ts
	}
	survey.Status.ObservedGeneration = survey.Generation
	meta.SetStatusCondition(&survey.Status.Conditions, metav1.Condition{
		Type:               surveysv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synchronized",
		Message:            fmt.Sprintf("%d responses recorded; score %d.", rollup.ResponseCount, rollup.Score),
		ObservedGeneration: survey.Generation,
	})
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(survey)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(surveysResource).UpdateStatus(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out surveysv1alpha1.Survey
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func handleLaunchSurvey(_ *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayUpdateSurvey(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in struct{}
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		survey, err := getSurvey(r.Context(), call, call.Name)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		state := survey.Spec.State
		if state == "" {
			state = surveysv1alpha1.SurveyStateDraft
		}
		if state != surveysv1alpha1.SurveyStateDraft {
			addon.Fail(w, http.StatusConflict, "InvalidState", fmt.Sprintf("only draft surveys can be launched (current state: %s)", state))
			return
		}
		now := metav1.NewTime(time.Now().UTC())
		survey.Spec.State = surveysv1alpha1.SurveyStateLive
		survey.Spec.LaunchedAt = &now
		updated, err := updateSurvey(r.Context(), call, survey)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		addon.Result(w, map[string]any{
			"name":       updated.Name,
			"state":      updated.Spec.State,
			"launchedAt": now.UTC().Format(time.RFC3339),
		})
	}
}

func handleCloseSurvey(_ *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayUpdateSurvey(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in struct{}
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		survey, err := getSurvey(r.Context(), call, call.Name)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		state := survey.Spec.State
		if state == "" {
			state = surveysv1alpha1.SurveyStateDraft
		}
		if state != surveysv1alpha1.SurveyStateLive {
			addon.Fail(w, http.StatusConflict, "InvalidState", fmt.Sprintf("only live surveys can be closed (current state: %s)", state))
			return
		}
		now := metav1.NewTime(time.Now().UTC())
		survey.Spec.State = surveysv1alpha1.SurveyStateClosed
		survey.Spec.ClosedAt = &now
		updated, err := updateSurvey(r.Context(), call, survey)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		addon.Result(w, map[string]any{
			"name":     updated.Name,
			"state":    updated.Spec.State,
			"closedAt": now.UTC().Format(time.RFC3339),
		})
	}
}

type recordResponseInput struct {
	Score       *int     `json:"score"`
	Segment     string   `json:"segment"`
	Respondent  string   `json:"respondent"`
	CampaignRef string   `json:"campaignRef"`
	Comment     string   `json:"comment"`
	Tags        []string `json:"tags"`
	Source      string   `json:"source"`
	RespondedAt string   `json:"respondedAt"`
}

func handleRecordResponse(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayReadSurveys(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in recordResponseInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		if in.Score == nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "score is required")
			return
		}
		survey, err := getSurvey(r.Context(), call, call.Name)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		if survey.Spec.State != surveysv1alpha1.SurveyStateLive {
			addon.Fail(w, http.StatusConflict, "SurveyNotLive", fmt.Sprintf("survey %q must be live to record responses (current state: %s)", survey.Name, survey.Spec.State))
			return
		}
		var respondedAt time.Time
		if strings.TrimSpace(in.RespondedAt) != "" {
			parsed, perr := time.Parse(time.RFC3339, strings.TrimSpace(in.RespondedAt))
			if perr != nil {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "respondedAt must be RFC 3339")
				return
			}
			respondedAt = parsed.UTC()
		}
		source := in.Source
		if source == "" {
			source = surveys.SourceConsole
		}
		ws := db.Workspace(call.Cluster)
		inserted, err := surveys.InsertResponse(r.Context(), ws, survey.Spec.Type, surveys.Response{
			SurveyUID:   string(survey.UID),
			SurveyName:  survey.Name,
			CampaignRef: in.CampaignRef,
			Respondent:  in.Respondent,
			Segment:     in.Segment,
			Score:       *in.Score,
			Comment:     in.Comment,
			Tags:        in.Tags,
			Source:      source,
			RespondedAt: respondedAt,
		})
		if err != nil {
			if strings.Contains(err.Error(), "out of range") || strings.Contains(err.Error(), "unsupported survey type") {
				addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
				return
			}
			databaseFailed(w, r, err)
			return
		}
		rollup, rerr := surveys.SummarizeSurvey(r.Context(), ws, string(survey.UID), survey.Spec.Type)
		if rerr == nil {
			_, _ = updateSurveyStatus(r.Context(), call, survey, rollup)
		}
		addon.Result(w, map[string]any{
			"response": inserted,
			"score":    rollup.Score,
			"total":    rollup.ResponseCount,
		})
	}
}

type tagResponseInput struct {
	ID   string   `json:"id"`
	Tags []string `json:"tags"`
}

func handleTagResponse(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayUpdateSurvey(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in tagResponseInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		if strings.TrimSpace(in.ID) == "" {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "id is required")
			return
		}
		survey, err := getSurvey(r.Context(), call, call.Name)
		if err != nil {
			handleKubeError(w, err)
			return
		}
		updated, err := surveys.UpdateResponseTags(r.Context(), db.Workspace(call.Cluster), string(survey.UID), in.ID, in.Tags)
		if err != nil {
			if errors.Is(err, surveys.ErrNotFound) {
				addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("response %q was not found on survey %q", in.ID, survey.Name))
				return
			}
			databaseFailed(w, r, err)
			return
		}
		addon.Result(w, map[string]any{"response": updated})
	}
}

func handleKubeError(w http.ResponseWriter, err error) {
	switch {
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	default:
		addon.Fail(w, http.StatusInternalServerError, "Internal", err.Error())
	}
}

// parseJSONStrict is used by MCP tools to decode object arguments safely.
func parseJSONStrict(raw json.RawMessage, dst any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}
