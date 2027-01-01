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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/onboarding"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

type startJourneyInput struct {
	Name          string `json:"name"`
	SubjectName   string `json:"subjectName"`
	SubjectEmail  string `json:"subjectEmail"`
	Kind          string `json:"kind"`
	Department    string `json:"department"`
	ManagerEmail  string `json:"managerEmail"`
	BuddyEmail    string `json:"buddyEmail"`
	StartDate     string `json:"startDate"`
	TargetDate    string `json:"targetDate"`
	State         string `json:"state"`
	Notes         string `json:"notes"`
	RepositoryRef string `json:"repositoryRef"`
	CRMAccountRef string `json:"crmAccountRef"`
}

type generateWelcomeDocInput struct {
	LibraryName string `json:"libraryName"`
	Title       string `json:"title"`
	CustomNotes string `json:"customNotes"`
}

type provisionSandboxInput struct {
	Template   string         `json:"template"`
	Values     map[string]any `json:"values"`
	NamePrefix string         `json:"namePrefix"`
}

type updateTaskInput struct {
	TaskKey        string `json:"taskKey"`
	Status         string `json:"status"`
	Note           string `json:"note"`
	OverrideReason string `json:"overrideReason"`
}

type reassignTaskInput struct {
	TaskKey       string `json:"taskKey"`
	AssigneeEmail string `json:"assigneeEmail"`
	DueDate       string `json:"dueDate"`
}

type setJourneyStateInput struct {
	State          string `json:"state"`
	OverrideReason string `json:"overrideReason"`
	Notes          string `json:"notes"`
}

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "onboardingplans",
			Name:     "start-journey",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, plansGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, "", "create"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in startJourneyInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, statusCode, code, err := executeStartJourney(r.Context(), db, call, call.Name, in)
				if err != nil {
					if statusCode == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, statusCode, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "onboardingjourneys",
			Name:     "update-task",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in updateTaskInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, statusCode, code, err := executeUpdateTask(r.Context(), db, call, call.Name, in)
				if err != nil {
					if statusCode == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, statusCode, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "onboardingjourneys",
			Name:     "reassign-task",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in reassignTaskInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, statusCode, code, err := executeReassignTask(r.Context(), db, call, call.Name, in)
				if err != nil {
					if statusCode == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, statusCode, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "onboardingjourneys",
			Name:     "set-journey-state",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in setJourneyStateInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, statusCode, code, err := executeSetJourneyState(r.Context(), db, call, call.Name, in)
				if err != nil {
					if statusCode == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, statusCode, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "onboardingjourneys",
			Name:     "generate-welcome-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in generateWelcomeDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, statusCode, code, err := executeGenerateWelcomeDoc(r.Context(), db, call, call.Name, in)
				if err != nil {
					if statusCode == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, statusCode, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "onboardingjourneys",
			Name:     "provision-sandbox",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, journeysGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in provisionSandboxInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, statusCode, code, err := executeProvisionSandbox(r.Context(), db, call, call.Name, in)
				if err != nil {
					if statusCode == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, statusCode, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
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

func executeStartJourney(ctx context.Context, db *database.DB, call addon.Call, planName string, in startJourneyInput) (map[string]any, int, string, error) {
	subjectName := strings.TrimSpace(in.SubjectName)
	if subjectName == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("subjectName is required")
	}
	plan, err := getPlan(ctx, call, planName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("onboarding plan %q not found", planName)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	now := time.Now().UTC()
	today := onboarding.TodayUTC(now)
	startDate := strings.TrimSpace(in.StartDate)
	if startDate == "" {
		startDate = onboarding.FormatDate(today)
	}
	if _, err := onboarding.ParseDate(startDate); err != nil {
		return nil, http.StatusBadRequest, "BadInput", err
	}
	targetDate := strings.TrimSpace(in.TargetDate)
	if targetDate == "" {
		td, err := onboarding.TargetDateForPlan(startDate, plan.Spec.DurationDays)
		if err != nil {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		targetDate = td
	} else if _, err := onboarding.ParseDate(targetDate); err != nil {
		return nil, http.StatusBadRequest, "BadInput", err
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = plan.Spec.Kind
		if kind == "" {
			kind = "employee"
		}
	}
	if !onboarding.ValidKinds[kind] {
		return nil, http.StatusBadRequest, "BadInput", fmt.Errorf("invalid kind %q", kind)
	}
	state := strings.TrimSpace(in.State)
	if state == "" {
		state = "active"
	}
	if !onboarding.ValidJourneyStates[state] {
		return nil, http.StatusBadRequest, "BadInput", fmt.Errorf("invalid state %q", state)
	}
	department := strings.TrimSpace(in.Department)
	if department == "" {
		department = plan.Spec.Department
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		suffix := randomSuffix()
		slug := onboarding.Slugify(subjectName)
		if len(slug) > 40 {
			slug = strings.TrimRight(slug[:40], "-")
		}
		name = fmt.Sprintf("%s-%s", slug, suffix)
	}
	if !onboarding.IsValidDNSLabel(name) {
		return nil, http.StatusBadRequest, "BadInput", fmt.Errorf("invalid journey name %q: must be a lowercase DNS label", name)
	}

	journey := &onboardingv1alpha1.OnboardingJourney{
		TypeMeta: metav1.TypeMeta{
			APIVersion: onboardingv1alpha1.SchemeGroupVersion.String(),
			Kind:       "OnboardingJourney",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
		},
		Spec: onboardingv1alpha1.OnboardingJourneySpec{
			PlanRef:      plan.Name,
			SubjectName:  subjectName,
			SubjectEmail: strings.TrimSpace(in.SubjectEmail),
			Kind:         kind,
			Department:   department,
			ManagerEmail: strings.TrimSpace(in.ManagerEmail),
			BuddyEmail:   strings.TrimSpace(in.BuddyEmail),
			StartDate:     startDate,
			TargetDate:    targetDate,
			State:         state,
			Notes:         strings.TrimSpace(in.Notes),
			RepositoryRef: strings.TrimSpace(in.RepositoryRef),
			CRMAccountRef: strings.TrimSpace(in.CRMAccountRef),
		},
	}

	// Validate task materialization before creating the CR so bad links fail cleanly.
	if _, err := onboarding.MaterializeTasks(journey, plan); err != nil {
		return nil, http.StatusBadRequest, "BadInput", err
	}

	created, err := createJourney(ctx, call, journey)
	if err != nil {
		if apierrors.IsAlreadyExists(err) {
			return nil, http.StatusConflict, "AlreadyExists", fmt.Errorf("onboarding journey %q already exists", name)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}

	materialized, err := onboarding.MaterializeTasks(created, plan)
	if err != nil {
		return nil, http.StatusBadRequest, "BadInput", err
	}
	tasks, err := onboarding.Materialize(ctx, db.Workspace(call.Cluster), string(created.UID), created.Name, plan.Name, materialized, today)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	metrics := onboarding.SummarizeTasks(tasks, today)
	_ = syncJourneyStatus(ctx, call, created, metrics)
	return map[string]any{
		"journey": created,
		"tasks":   tasks,
		"metrics": metrics,
	}, http.StatusOK, "", nil
}

func executeUpdateTask(ctx context.Context, db *database.DB, call addon.Call, journeyName string, in updateTaskInput) (map[string]any, int, string, error) {
	taskKey := strings.TrimSpace(in.TaskKey)
	if taskKey == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("taskKey is required")
	}
	journey, err := getJourney(ctx, call, journeyName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("onboarding journey %q not found", journeyName)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	now := time.Now().UTC()
	today := onboarding.TodayUTC(now)
	caller := ""
	if call.Caller != nil {
		caller = call.Caller.GetName()
	}
	updated, err := onboarding.UpdateTask(ctx, db.Workspace(call.Cluster), string(journey.UID), taskKey, in.Status, caller, in.Note, in.OverrideReason, now)
	if err != nil {
		switch {
		case errors.Is(err, onboarding.ErrNotFound):
			return nil, http.StatusNotFound, "NotFound", err
		case errors.Is(err, onboarding.ErrOverrideRequired):
			return nil, http.StatusConflict, "OverrideRequired", err
		case errors.Is(err, onboarding.ErrBadInput):
			return nil, http.StatusBadRequest, "BadInput", err
		default:
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
		}
	}
	tasks, err := onboarding.ListByJourney(ctx, db.Workspace(call.Cluster), string(journey.UID), today)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	metrics := onboarding.SummarizeTasks(tasks, today)
	_ = syncJourneyStatus(ctx, call, journey, metrics)
	return map[string]any{
		"task":    updated,
		"metrics": metrics,
	}, http.StatusOK, "", nil
}

func executeReassignTask(ctx context.Context, db *database.DB, call addon.Call, journeyName string, in reassignTaskInput) (map[string]any, int, string, error) {
	taskKey := strings.TrimSpace(in.TaskKey)
	if taskKey == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("taskKey is required")
	}
	journey, err := getJourney(ctx, call, journeyName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("onboarding journey %q not found", journeyName)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	today := onboarding.TodayUTC(time.Now())
	updated, err := onboarding.ReassignTask(ctx, db.Workspace(call.Cluster), string(journey.UID), taskKey, in.AssigneeEmail, in.DueDate, today)
	if err != nil {
		switch {
		case errors.Is(err, onboarding.ErrNotFound):
			return nil, http.StatusNotFound, "NotFound", err
		case errors.Is(err, onboarding.ErrBadInput):
			return nil, http.StatusBadRequest, "BadInput", err
		default:
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
		}
	}
	tasks, err := onboarding.ListByJourney(ctx, db.Workspace(call.Cluster), string(journey.UID), today)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	metrics := onboarding.SummarizeTasks(tasks, today)
	_ = syncJourneyStatus(ctx, call, journey, metrics)
	return map[string]any{
		"task":    updated,
		"metrics": metrics,
	}, http.StatusOK, "", nil
}

func executeSetJourneyState(ctx context.Context, db *database.DB, call addon.Call, journeyName string, in setJourneyStateInput) (map[string]any, int, string, error) {
	state := strings.TrimSpace(in.State)
	if !onboarding.ValidJourneyStates[state] {
		return nil, http.StatusBadRequest, "BadInput", errors.New("state must be planned, active, completed, paused, or cancelled")
	}
	journey, err := getJourney(ctx, call, journeyName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("onboarding journey %q not found", journeyName)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	today := onboarding.TodayUTC(time.Now())
	tasks, err := onboarding.ListByJourney(ctx, db.Workspace(call.Cluster), string(journey.UID), today)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	metrics := onboarding.SummarizeTasks(tasks, today)
	overrideReason := strings.TrimSpace(in.OverrideReason)
	if state == "completed" && metrics.RequiredRemaining > 0 && overrideReason == "" {
		return nil, http.StatusConflict, "OverrideRequired", fmt.Errorf("cannot complete journey with %d required tasks remaining without overrideReason", metrics.RequiredRemaining)
	}
	journey.Spec.State = state
	notes := strings.TrimSpace(in.Notes)
	if state == "completed" && overrideReason != "" {
		entry := fmt.Sprintf("Completed with override: %s", overrideReason)
		if notes != "" {
			notes = notes + "\n" + entry
		} else if journey.Spec.Notes != "" {
			notes = journey.Spec.Notes + "\n" + entry
		} else {
			notes = entry
		}
	}
	if notes != "" {
		journey.Spec.Notes = notes
	}
	updated, err := updateJourney(ctx, call, journey)
	if err != nil {
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	_ = syncJourneyStatus(ctx, call, updated, metrics)
	return map[string]any{
		"journey": updated,
		"metrics": metrics,
	}, http.StatusOK, "", nil
}

func executeGenerateWelcomeDoc(ctx context.Context, db *database.DB, call addon.Call, journeyName string, in generateWelcomeDocInput) (map[string]any, int, string, error) {
	journey, err := getJourney(ctx, call, journeyName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("onboarding journey %q not found", journeyName)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	today := onboarding.TodayUTC(time.Now().UTC())
	tasks, err := onboarding.ListByJourney(ctx, db.Workspace(call.Cluster), string(journey.UID), today)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	metrics := onboarding.SummarizeTasks(tasks, today)
	health := onboarding.JourneyHealth(metrics, journey.Spec.State)

	grouped := make(map[string][]onboarding.Task)
	for _, t := range tasks {
		grouped[t.Phase] = append(grouped[t.Phase], t)
	}
	phases := make([]phaseGroup, 0, len(onboarding.Phases))
	for _, p := range onboarding.Phases {
		pts := grouped[p]
		pm := onboarding.SummarizeTasks(pts, today)
		if pts == nil {
			pts = []onboarding.Task{}
		}
		phases = append(phases, phaseGroup{
			Phase:          p,
			Label:          phaseLabel(p),
			TotalTasks:     pm.TotalTasks,
			CompletedTasks: pm.CompletedTasks,
			SkippedTasks:   pm.SkippedTasks,
			OverdueTasks:   pm.OverdueTasks,
			ProgressBps:    pm.ProgressBps,
			Tasks:          pts,
		})
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("30-60-90 Day Plan: %s", journey.Spec.SubjectName)
	}
	markdown := buildWelcomeMarkdown(
		journey.Name,
		journey.Spec.SubjectName,
		journey.Spec.Kind,
		journey.Spec.Department,
		journey.Spec.PlanRef,
		journey.Spec.StartDate,
		journey.Spec.TargetDate,
		journey.Spec.ManagerEmail,
		journey.Spec.BuddyEmail,
		health,
		metrics.ProgressBps,
		phases,
		in.CustomNotes,
	)

	if call.Config == nil {
		return map[string]any{
			"available":       false,
			"message":         "Worksuite is not connected in this workspace.",
			"title":           title,
			"previewMarkdown": markdown,
		}, http.StatusOK, "", nil
	}

	libName := discoverWorksuiteLibrary(ctx, call, in.LibraryName)
	docName := fmt.Sprintf("welcome-%s-%s", onboarding.Slugify(journey.Name), randomSuffix())
	if len(docName) > 63 {
		docName = strings.TrimRight(docName[:63], "-")
	}
	payload := map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}
	var result struct {
		Document struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"document"`
	}
	if err := verbcall.Call(ctx, call.Config, worksuiteLibrariesGVR, libName, "create-document", payload, &result); err != nil {
		if isIntegrationUnavailable(err) {
			return map[string]any{
				"available":       false,
				"message":         "Worksuite is not bound or accessible in this workspace.",
				"libraryName":     libName,
				"title":           title,
				"previewMarkdown": markdown,
			}, http.StatusOK, "", nil
		}
		return nil, http.StatusBadGateway, "WorksuiteError", fmt.Errorf("creating Worksuite document: %w", err)
	}

	createdRef := strings.TrimSpace(result.Document.Name)
	if createdRef == "" {
		createdRef = docName
	}
	journey.Spec.WelcomeDocRef = createdRef
	updated, err := updateJourney(ctx, call, journey)
	if err == nil {
		journey = updated
	}
	_ = syncJourneyStatus(ctx, call, journey, metrics)
	return map[string]any{
		"available":   true,
		"documentRef": createdRef,
		"libraryName": libName,
		"title":       title,
		"journey":     journey,
	}, http.StatusOK, "", nil
}

func executeProvisionSandbox(ctx context.Context, db *database.DB, call addon.Call, journeyName string, in provisionSandboxInput) (map[string]any, int, string, error) {
	templateName := strings.TrimSpace(in.Template)
	if templateName == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("template is required")
	}
	if !onboarding.IsValidDNSLabel(templateName) {
		return nil, http.StatusBadRequest, "BadInput", fmt.Errorf("invalid template name %q", templateName)
	}
	journey, err := getJourney(ctx, call, journeyName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("onboarding journey %q not found", journeyName)
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	if call.Workspace == nil {
		return map[string]any{
			"available": false,
			"message":   "Infrastructure add-on is not bound in this workspace.",
		}, http.StatusOK, "", nil
	}

	// Verify the template exists in the workspace before creating the instance.
	tplList, tplOK, tplErr := listOptional(ctx, call, infraTemplatesGVR)
	if !tplOK {
		msg := "Infrastructure add-on is not bound in this workspace."
		if tplErr != nil {
			msg = tplErr.Error()
		}
		return map[string]any{
			"available": false,
			"message":   msg,
		}, http.StatusOK, "", nil
	}
	foundTemplate := false
	if tplList != nil {
		for _, item := range tplList.Items {
			if item.GetName() == templateName {
				foundTemplate = true
				break
			}
		}
	}
	if !foundTemplate {
		return nil, http.StatusNotFound, "NotFound", fmt.Errorf("infrastructure template %q not found in workspace", templateName)
	}

	prefix := strings.TrimSpace(in.NamePrefix)
	if prefix == "" {
		prefix = fmt.Sprintf("ob-%s", onboarding.Slugify(journey.Name))
	} else {
		prefix = onboarding.Slugify(prefix)
	}
	if len(prefix) > 48 {
		prefix = strings.TrimRight(prefix[:48], "-")
	}
	generateName := prefix + "-sbx-"

	spec := map[string]any{
		"template": templateName,
	}
	if len(in.Values) > 0 {
		spec["values"] = in.Values
	}
	instObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "infrastructure.railgrid.ai/v1alpha1",
			"kind":       "Instance",
			"metadata": map[string]any{
				"generateName": generateName,
				"labels": map[string]any{
					"onboarding.samples.railgrid.ai/journey": journey.Name,
				},
			},
			"spec": spec,
		},
	}

	created, err := call.Workspace.Resource(infraInstancesGVR).Create(ctx, instObj, metav1.CreateOptions{})
	if err != nil {
		if isIntegrationUnavailable(err) {
			return map[string]any{
				"available": false,
				"message":   "Infrastructure add-on cannot create instances in this workspace.",
			}, http.StatusOK, "", nil
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "InvalidInstance", err
		}
		return nil, http.StatusBadGateway, "InfrastructureError", fmt.Errorf("provisioning sandbox instance: %w", err)
	}

	instanceRef := created.GetName()
	journey.Spec.SandboxInstanceRef = instanceRef
	journey.Spec.SandboxTemplateRef = templateName
	if updated, uErr := updateJourney(ctx, call, journey); uErr == nil {
		journey = updated
	}
	today := onboarding.TodayUTC(time.Now().UTC())
	if tasks, tErr := onboarding.ListByJourney(ctx, db.Workspace(call.Cluster), string(journey.UID), today); tErr == nil {
		_ = syncJourneyStatus(ctx, call, journey, onboarding.SummarizeTasks(tasks, today))
	}

	return map[string]any{
		"available":   true,
		"instanceRef": instanceRef,
		"template":    templateName,
		"journey":     journey,
	}, http.StatusOK, "", nil
}

func randomSuffix() string {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().Unix()%100000)
	}
	return hex.EncodeToString(b[:])
}

func toUnstructured(obj runtime.Object) (*unstructured.Unstructured, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}

func fromUnstructured[T any](u *unstructured.Unstructured) (*T, error) {
	raw, err := json.Marshal(u.Object)
	if err != nil {
		return nil, err
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getPlan(ctx context.Context, call addon.Call, name string) (*onboardingv1alpha1.OnboardingPlan, error) {
	u, err := call.Workspace.Resource(plansGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[onboardingv1alpha1.OnboardingPlan](u)
}

func listPlans(ctx context.Context, call addon.Call) ([]onboardingv1alpha1.OnboardingPlan, error) {
	list, err := call.Workspace.Resource(plansGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]onboardingv1alpha1.OnboardingPlan, 0, len(list.Items))
	for i := range list.Items {
		p, err := fromUnstructured[onboardingv1alpha1.OnboardingPlan](&list.Items[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, nil
}

func getJourney(ctx context.Context, call addon.Call, name string) (*onboardingv1alpha1.OnboardingJourney, error) {
	u, err := call.Workspace.Resource(journeysGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[onboardingv1alpha1.OnboardingJourney](u)
}

func listJourneys(ctx context.Context, call addon.Call) ([]onboardingv1alpha1.OnboardingJourney, error) {
	list, err := call.Workspace.Resource(journeysGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]onboardingv1alpha1.OnboardingJourney, 0, len(list.Items))
	for i := range list.Items {
		j, err := fromUnstructured[onboardingv1alpha1.OnboardingJourney](&list.Items[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, nil
}

func createJourney(ctx context.Context, call addon.Call, journey *onboardingv1alpha1.OnboardingJourney) (*onboardingv1alpha1.OnboardingJourney, error) {
	u, err := toUnstructured(journey)
	if err != nil {
		return nil, err
	}
	created, err := call.Workspace.Resource(journeysGVR).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[onboardingv1alpha1.OnboardingJourney](created)
}

func updateJourney(ctx context.Context, call addon.Call, journey *onboardingv1alpha1.OnboardingJourney) (*onboardingv1alpha1.OnboardingJourney, error) {
	u, err := toUnstructured(journey)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(journeysGVR).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	return fromUnstructured[onboardingv1alpha1.OnboardingJourney](updated)
}

func syncJourneyStatus(ctx context.Context, call addon.Call, journey *onboardingv1alpha1.OnboardingJourney, metrics onboarding.JourneyMetrics) error {
	journey.Status.ObservedGeneration = journey.Generation
	journey.Status.TotalTasks = metrics.TotalTasks
	journey.Status.CompletedTasks = metrics.CompletedTasks
	journey.Status.SkippedTasks = metrics.SkippedTasks
	journey.Status.PendingTasks = metrics.PendingTasks
	journey.Status.OverdueTasks = metrics.OverdueTasks
	journey.Status.RequiredRemaining = metrics.RequiredRemaining
	journey.Status.ProgressBps = metrics.ProgressBps
	journey.Status.Health = onboarding.JourneyHealth(metrics, journey.Spec.State)
	journey.Status.WelcomeDocRef = journey.Spec.WelcomeDocRef
	journey.Status.SandboxInstanceRef = journey.Spec.SandboxInstanceRef
	meta.SetStatusCondition(&journey.Status.Conditions, metav1.Condition{
		Type:               onboardingv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            fmt.Sprintf("%d/%d tasks done (%d overdue).", metrics.CompletedTasks+metrics.SkippedTasks, metrics.TotalTasks, metrics.OverdueTasks),
		ObservedGeneration: journey.Generation,
	})
	u, err := toUnstructured(journey)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(journeysGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}

// Keep unused import check satisfied cleanly if gvr helper moves.
var _ schema.GroupVersionResource = plansGVR
