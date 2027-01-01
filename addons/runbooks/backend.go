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
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/runbooks/runbooks"
)

var nonDNSChars = regexp.MustCompile(`[^a-z0-9]+`)

// endpoints registers the add-on's read endpoints:
//
//	GET .../overview
//	GET .../execution-detail/<name>[?format=csv]
//	GET .../history?runbook=&state=&environment=&severity=&service=&category=&q=&limit=
//	GET .../export?kind=history|execution&name=&runbook=&state=&environment=
//	GET .../integrations
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{Name: "overview", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			if err := checkAllowed(r.Context(), call, runbooksGVR, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			if err := checkAllowed(r.Context(), call, executionsGVR, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			rbs, err := listRunbooks(r.Context(), call)
			if err != nil {
				handleDomainError(w, r, err)
				return
			}
			execs, err := listExecutions(r.Context(), call)
			if err != nil {
				handleDomainError(w, r, err)
				return
			}
			stepStats, err := runbooks.OverviewStepStats(r.Context(), db.Workspace(call.Cluster))
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, runbooks.BuildOverview(rbs, execs, stepStats, time.Now().UTC()))
		}},
		{Name: "execution-detail", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			if call.Name == "" {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "execution name is required: GET .../execution-detail/<name>")
				return
			}
			if err := checkAllowed(r.Context(), call, executionsGVR, call.Name, "get"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			detail, err := loadExecutionDetail(r.Context(), db.Workspace(call.Cluster), call, call.Name)
			if err != nil {
				handleDomainError(w, r, err)
				return
			}
			if r.URL.Query().Get("format") == "csv" {
				data, err := runbooks.ExportExecutionStepsCSV(detail.Execution.Name, detail.Steps)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "ExportFailed", "could not generate CSV export")
					return
				}
				writeCSV(w, safeFilename(detail.Execution.Name)+"-steps.csv", data)
				return
			}
			addon.Result(w, detail)
		}},
		{Name: "history", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			if err := checkAllowed(r.Context(), call, runbooksGVR, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			if err := checkAllowed(r.Context(), call, executionsGVR, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			filter := parseHistoryFilter(r.URL.Query().Get)
			resp, err := loadHistory(r.Context(), db.Workspace(call.Cluster), call, filter)
			if err != nil {
				handleDomainError(w, r, err)
				return
			}
			addon.Result(w, resp)
		}},
		{Name: "export", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			q := r.URL.Query()
			kind := q.Get("kind")
			if kind == "" {
				kind = "history"
			}
			if kind == "execution" {
				name := strings.TrimSpace(q.Get("name"))
				if name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "query parameter name is required when kind=execution")
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				detail, err := loadExecutionDetail(r.Context(), db.Workspace(call.Cluster), call, name)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				data, err := runbooks.ExportExecutionStepsCSV(detail.Execution.Name, detail.Steps)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "ExportFailed", "could not generate CSV export")
					return
				}
				writeCSV(w, safeFilename(detail.Execution.Name)+"-steps.csv", data)
				return
			}

			if err := checkAllowed(r.Context(), call, runbooksGVR, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			if err := checkAllowed(r.Context(), call, executionsGVR, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			filter := parseHistoryFilter(q.Get)
			filter.Limit = 500
			resp, err := loadHistory(r.Context(), db.Workspace(call.Cluster), call, filter)
			if err != nil {
				handleDomainError(w, r, err)
				return
			}
			data, err := runbooks.ExportHistoryCSV(resp.Executions)
			if err != nil {
				addon.Fail(w, http.StatusInternalServerError, "ExportFailed", "could not generate CSV export")
				return
			}
			writeCSV(w, "runbook-executions.csv", data)
		}},
		{Name: "integrations", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			if err := checkAllowed(r.Context(), call, runbooksGVR, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			addon.Result(w, gatherIntegrations(r.Context(), call))
		}},
	}
}

// verbs registers the add-on's mutating verbs (all accepting {"input": ...}).
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "runbooks",
			Name:     "start-execution",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in startExecutionInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, runbooksGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, "", "create"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := doStartExecution(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "runbooks",
			Name:     "clone-runbook",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in cloneRunbookInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, runbooksGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, runbooksGVR, "", "create"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				rb, err := doCloneRunbook(r.Context(), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"runbook": rb})
			},
		},
		{
			Resource: "runbookexecutions",
			Name:     "update-step",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in updateStepInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := doUpdateStep(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "runbookexecutions",
			Name:     "complete-execution",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in completeExecutionInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := doCompleteExecution(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "runbookexecutions",
			Name:     "publish-audit-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in publishAuditDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, executionsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := doPublishAuditDoc(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "runbooks",
			Name:     "automate-step-workitem",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in automateStepWorkItemInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, runbooksGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, runbooksGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := doAutomateStepWorkItem(r.Context(), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
	}
}

type startExecutionInput struct {
	Title       string `json:"title,omitempty"`
	IncidentRef string `json:"incidentRef,omitempty"`
	Environment string `json:"environment,omitempty"`
	TriggeredBy string `json:"triggeredBy,omitempty"`
	TargetKind  string `json:"targetKind,omitempty"`
	TargetName  string `json:"targetName,omitempty"`
	TargetLabel string `json:"targetLabel,omitempty"`
}

type cloneRunbookInput struct {
	NewName string `json:"newName,omitempty"`
	Title   string `json:"title,omitempty"`
	Owner   string `json:"owner,omitempty"`
}

type updateStepInput struct {
	StepID         string `json:"stepId,omitempty"`
	StepOrder      int32  `json:"stepOrder,omitempty"`
	Status         string `json:"status"`
	Operator       string `json:"operator,omitempty"`
	OutputNote     string `json:"outputNote,omitempty"`
	OverrideReason string `json:"overrideReason,omitempty"`
}

type completeExecutionInput struct {
	State       string `json:"state"`
	Summary     string `json:"summary,omitempty"`
	AbortReason string `json:"abortReason,omitempty"`
}

type badInputError struct{ msg string }

func (e badInputError) Error() string { return e.msg }

func doStartExecution(ctx context.Context, ws database.Workspace, call addon.Call, runbookName string, in startExecutionInput) (map[string]any, error) {
	rb, err := getRunbook(ctx, call, runbookName)
	if err != nil {
		return nil, err
	}
	if len(rb.Spec.Steps) == 0 {
		return nil, badInputError{msg: fmt.Sprintf("runbook %q has no steps to execute", runbookName)}
	}
	env := strings.TrimSpace(in.Environment)
	if env == "" {
		env = runbooksv1alpha1.EnvProd
	}
	switch env {
	case runbooksv1alpha1.EnvProd, runbooksv1alpha1.EnvStaging, runbooksv1alpha1.EnvDev:
	default:
		return nil, badInputError{msg: fmt.Sprintf("invalid environment %q: must be prod, staging, or dev", env)}
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = rb.Spec.Title
		if inc := strings.TrimSpace(in.IncidentRef); inc != "" {
			title = fmt.Sprintf("%s (%s)", rb.Spec.Title, inc)
		}
	}
	if len(title) > 160 {
		title = title[:160]
	}
	triggeredBy := strings.TrimSpace(in.TriggeredBy)
	if triggeredBy == "" {
		triggeredBy = callerName(call)
	}

	now := metav1.NewTime(time.Now().UTC())
	execName := makeExecutionName(runbookName)
	annotations := map[string]string{}
	if tKind := strings.TrimSpace(in.TargetKind); tKind != "" {
		switch tKind {
		case "kubernetescluster", "linuxserver", "macosserver", "windowsserver", "instance":
			annotations[annotationTargetKind] = tKind
		default:
			return nil, badInputError{msg: fmt.Sprintf("invalid targetKind %q: must be kubernetescluster, linuxserver, macosserver, windowsserver, or instance", tKind)}
		}
	}
	if tName := strings.TrimSpace(in.TargetName); tName != "" {
		if len(tName) > 253 {
			tName = tName[:253]
		}
		annotations[annotationTargetName] = tName
	}
	if tLabel := strings.TrimSpace(in.TargetLabel); tLabel != "" {
		if len(tLabel) > 160 {
			tLabel = tLabel[:160]
		}
		annotations[annotationTargetLabel] = tLabel
	}
	var metaAnn map[string]string
	if len(annotations) > 0 {
		metaAnn = annotations
	}
	execObj := &runbooksv1alpha1.RunbookExecution{
		TypeMeta: metav1.TypeMeta{
			APIVersion: runbooksv1alpha1.SchemeGroupVersion.String(),
			Kind:       "RunbookExecution",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        execName,
			Annotations: metaAnn,
		},
		Spec: runbooksv1alpha1.RunbookExecutionSpec{
			RunbookRef:  rb.Name,
			Title:       title,
			IncidentRef: strings.TrimSpace(in.IncidentRef),
			TriggeredBy: triggeredBy,
			Environment: env,
			State:       runbooksv1alpha1.ExecutionStateRunning,
			StartedAt:   &now,
		},
	}

	created, err := createExecution(ctx, call, execObj)
	if err != nil {
		return nil, err
	}

	steps, err := runbooks.MaterializeSteps(ctx, ws, string(created.UID), created.Name, rb.Name, rb.Spec.Steps)
	if err != nil {
		// Clean up the execution CR if step materialization fails so we never leave half-initialized runs.
		_ = call.Workspace.Resource(executionsGVR).Delete(ctx, created.Name, metav1.DeleteOptions{})
		return nil, err
	}

	prog := runbooks.ComputeProgress(steps)
	created.Status.TotalSteps = prog.TotalSteps
	created.Status.CompletedSteps = prog.CompletedSteps
	created.Status.SkippedSteps = prog.SkippedSteps
	created.Status.FailedSteps = prog.FailedSteps
	created.Status.PendingSteps = prog.PendingSteps
	created.Status.ProgressBps = prog.ProgressBps
	created.Status.ObservedGeneration = created.Generation
	meta.SetStatusCondition(&created.Status.Conditions, metav1.Condition{
		Type:               runbooksv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Started",
		Message:            fmt.Sprintf("Materialized %d steps from %s.", len(steps), rb.Name),
		ObservedGeneration: created.Generation,
	})
	if updated, err := updateExecutionStatus(ctx, call, created); err == nil {
		created = updated
	}
	return map[string]any{"execution": created, "steps": steps}, nil
}

func doCloneRunbook(ctx context.Context, call addon.Call, sourceName string, in cloneRunbookInput) (*runbooksv1alpha1.Runbook, error) {
	src, err := getRunbook(ctx, call, sourceName)
	if err != nil {
		return nil, err
	}
	newName := sanitizeDNSName(in.NewName)
	if newName == "" {
		newName = sanitizeDNSName(sourceName+"-copy-"+shortRand())
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = src.Spec.Title + " (Copy)"
	}
	if len(title) > 120 {
		title = title[:120]
	}
	owner := strings.TrimSpace(in.Owner)
	if owner == "" {
		owner = src.Spec.Owner
	}

	spec := *src.Spec.DeepCopy()
	spec.Title = title
	spec.Slug = newName
	spec.Owner = owner
	spec.Active = false
	spec.Version = 1

	cloned := &runbooksv1alpha1.Runbook{
		TypeMeta: metav1.TypeMeta{
			APIVersion: runbooksv1alpha1.SchemeGroupVersion.String(),
			Kind:       "Runbook",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: newName,
		},
		Spec: spec,
	}
	return createRunbook(ctx, call, cloned)
}

func doUpdateStep(ctx context.Context, ws database.Workspace, call addon.Call, execName string, in updateStepInput) (map[string]any, error) {
	if strings.TrimSpace(in.StepID) == "" && in.StepOrder <= 0 {
		return nil, badInputError{msg: "stepId or stepOrder is required"}
	}
	if !runbooks.IsValidStepStatus(in.Status) {
		return nil, badInputError{msg: fmt.Sprintf("invalid status %q: must be in_progress, completed, skipped, or failed", in.Status)}
	}
	exec, err := getExecution(ctx, call, execName)
	if err != nil {
		return nil, err
	}
	if runbooks.IsTerminalExecutionState(exec.Spec.State) {
		return nil, runbooks.ErrExecutionTerminal
	}

	operator := strings.TrimSpace(in.Operator)
	if operator == "" {
		operator = callerName(call)
	}
	step, prog, err := runbooks.TransitionStep(ctx, ws, runbooks.TransitionRequest{
		ExecutionUID:   string(exec.UID),
		ExecutionName:  exec.Name,
		StepID:         strings.TrimSpace(in.StepID),
		StepOrder:      in.StepOrder,
		Status:         in.Status,
		Operator:       operator,
		OutputNote:     in.OutputNote,
		OverrideReason: in.OverrideReason,
		Now:            time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var started *time.Time
	if exec.Spec.StartedAt != nil {
		t := exec.Spec.StartedAt.Time.UTC()
		started = &t
	}
	dur := runbooks.ElapsedSeconds(started, nil, now)
	exec.Status.TotalSteps = prog.TotalSteps
	exec.Status.CompletedSteps = prog.CompletedSteps
	exec.Status.SkippedSteps = prog.SkippedSteps
	exec.Status.FailedSteps = prog.FailedSteps
	exec.Status.PendingSteps = prog.PendingSteps
	exec.Status.ProgressBps = prog.ProgressBps
	exec.Status.DurationSeconds = dur
	exec.Status.ObservedGeneration = exec.Generation
	meta.SetStatusCondition(&exec.Status.Conditions, metav1.Condition{
		Type:               runbooksv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "StepUpdated",
		Message:            fmt.Sprintf("Step %d (%s) marked %s.", step.StepOrder, step.Title, step.Status),
		ObservedGeneration: exec.Generation,
	})
	if updated, err := updateExecutionStatus(ctx, call, exec); err == nil {
		exec = updated
	}
	return map[string]any{"step": step, "progress": prog, "execution": exec}, nil
}

func doCompleteExecution(ctx context.Context, ws database.Workspace, call addon.Call, execName string, in completeExecutionInput) (map[string]any, error) {
	state := strings.TrimSpace(in.State)
	if !runbooks.IsTerminalExecutionState(state) {
		return nil, badInputError{msg: fmt.Sprintf("invalid state %q: must be completed, failed, or aborted", state)}
	}
	exec, err := getExecution(ctx, call, execName)
	if err != nil {
		return nil, err
	}
	if runbooks.IsTerminalExecutionState(exec.Spec.State) {
		return nil, runbooks.ErrExecutionTerminal
	}

	now := metav1.NewTime(time.Now().UTC())
	exec.Spec.State = state
	exec.Spec.FinishedAt = &now
	if s := strings.TrimSpace(in.Summary); s != "" {
		exec.Spec.Summary = s
	}
	if r := strings.TrimSpace(in.AbortReason); r != "" {
		exec.Spec.AbortReason = r
	}
	updated, err := updateExecution(ctx, call, exec)
	if err != nil {
		return nil, err
	}

	steps, err := runbooks.ListStepsByExecutionUID(ctx, ws, string(updated.UID))
	if err != nil {
		return nil, err
	}
	prog := runbooks.ComputeProgress(steps)
	var started *time.Time
	if updated.Spec.StartedAt != nil {
		t := updated.Spec.StartedAt.Time.UTC()
		started = &t
	}
	fin := now.Time.UTC()
	dur := runbooks.ElapsedSeconds(started, &fin, fin)

	updated.Status.TotalSteps = prog.TotalSteps
	updated.Status.CompletedSteps = prog.CompletedSteps
	updated.Status.SkippedSteps = prog.SkippedSteps
	updated.Status.FailedSteps = prog.FailedSteps
	updated.Status.PendingSteps = prog.PendingSteps
	updated.Status.ProgressBps = prog.ProgressBps
	updated.Status.DurationSeconds = dur
	updated.Status.ObservedGeneration = updated.Generation
	meta.SetStatusCondition(&updated.Status.Conditions, metav1.Condition{
		Type:               runbooksv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Completed",
		Message:            fmt.Sprintf("Execution %s in %d seconds.", state, dur),
		ObservedGeneration: updated.Generation,
	})
	if st, err := updateExecutionStatus(ctx, call, updated); err == nil {
		updated = st
	}
	return map[string]any{"execution": updated, "progress": prog}, nil
}

func loadExecutionDetail(ctx context.Context, ws database.Workspace, call addon.Call, name string) (runbooks.ExecutionDetailResponse, error) {
	exec, err := getExecution(ctx, call, name)
	if err != nil {
		return runbooks.ExecutionDetailResponse{}, err
	}
	var rb *runbooksv1alpha1.Runbook
	if exec.Spec.RunbookRef != "" && checkAllowed(ctx, call, runbooksGVR, exec.Spec.RunbookRef, "get") == nil {
		if r, err := getRunbook(ctx, call, exec.Spec.RunbookRef); err == nil {
			rb = r
		}
	}
	steps, err := runbooks.ListStepsByExecutionUID(ctx, ws, string(exec.UID))
	if err != nil {
		return runbooks.ExecutionDetailResponse{}, err
	}
	return runbooks.BuildExecutionDetail(rb, exec, steps, time.Now().UTC()), nil
}

func loadHistory(ctx context.Context, ws database.Workspace, call addon.Call, filter runbooks.HistoryFilter) (runbooks.HistoryResponse, error) {
	rbs, err := listRunbooks(ctx, call)
	if err != nil {
		return runbooks.HistoryResponse{}, err
	}
	execs, err := listExecutions(ctx, call)
	if err != nil {
		return runbooks.HistoryResponse{}, err
	}
	stepStats, err := runbooks.OverviewStepStats(ctx, ws)
	if err != nil {
		return runbooks.HistoryResponse{}, err
	}
	bottlenecks, err := runbooks.StepBottlenecks(ctx, ws, filter.Runbook, 20)
	if err != nil {
		return runbooks.HistoryResponse{}, err
	}
	return runbooks.BuildHistory(rbs, execs, stepStats, bottlenecks, filter, time.Now().UTC()), nil
}

func parseHistoryFilter(get func(string) string) runbooks.HistoryFilter {
	limit, _ := strconv.Atoi(get("limit"))
	return runbooks.HistoryFilter{
		Runbook:     strings.TrimSpace(get("runbook")),
		State:       strings.TrimSpace(get("state")),
		Environment: strings.TrimSpace(get("environment")),
		Severity:    strings.TrimSpace(get("severity")),
		Service:     strings.TrimSpace(get("service")),
		Category:    strings.TrimSpace(get("category")),
		Query:       strings.TrimSpace(get("q")),
		Limit:       limit,
	}
}

func checkAllowed(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		if name != "" {
			return fmt.Errorf("you may not %s %s/%s in this workspace", verb, gvr.Resource, name)
		}
		return fmt.Errorf("you may not %s %s in this workspace", verb, gvr.Resource)
	}
	return nil
}

func callerName(call addon.Call) string {
	if call.Caller != nil && strings.TrimSpace(call.Caller.GetName()) != "" {
		return call.Caller.GetName()
	}
	return "operator"
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func onlyPOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("expected POST, got %s", r.Method))
	return false
}

func writeCSV(w http.ResponseWriter, filename string, data []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func safeFilename(s string) string {
	out := strings.Trim(nonDNSChars.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if out == "" {
		return "export"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func sanitizeDNSName(s string) string {
	out := strings.Trim(nonDNSChars.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(out) > 63 {
		out = strings.TrimRight(out[:63], "-")
	}
	return out
}

func makeExecutionName(runbookName string) string {
	base := sanitizeDNSName(runbookName)
	if len(base) > 48 {
		base = strings.TrimRight(base[:48], "-")
	}
	if base == "" {
		base = "run"
	}
	return base + "-" + shortRand()
}

func shortRand() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func handleDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var bad badInputError
	var ce *callError
	var ve *verbcall.Error
	switch {
	case errors.As(err, &ce):
		addon.Fail(w, ce.Status, ce.Code, ce.Message)
	case errors.As(err, &ve):
		if ve.Status >= 400 && ve.Status < 500 {
			code := ve.Code
			if code == "" {
				code = "UpstreamError"
			}
			addon.Fail(w, ve.Status, code, ve.Error())
		} else {
			addon.Fail(w, http.StatusBadGateway, "UpstreamError", ve.Error())
		}
	case errors.As(err, &bad):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	case errors.Is(err, runbooks.ErrApprovalRequired):
		addon.Fail(w, http.StatusConflict, "ApprovalRequired", err.Error())
	case errors.Is(err, runbooks.ErrInvalidTransition):
		addon.Fail(w, http.StatusConflict, "InvalidTransition", err.Error())
	case errors.Is(err, runbooks.ErrExecutionTerminal):
		addon.Fail(w, http.StatusConflict, "ExecutionTerminal", err.Error())
	case errors.Is(err, runbooks.ErrStepNotFound):
		addon.Fail(w, http.StatusNotFound, "StepNotFound", err.Error())
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsAlreadyExists(err):
		addon.Fail(w, http.StatusConflict, "AlreadyExists", err.Error())
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "Invalid", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	default:
		databaseFailed(w, r, err)
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "Database or backend call failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

// Dynamic client helpers for typed CR conversion.
func listRunbooks(ctx context.Context, call addon.Call) ([]runbooksv1alpha1.Runbook, error) {
	list, err := call.Workspace.Resource(runbooksGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]runbooksv1alpha1.Runbook, 0, len(list.Items))
	for i := range list.Items {
		var rb runbooksv1alpha1.Runbook
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &rb); err != nil {
			return nil, err
		}
		out = append(out, rb)
	}
	return out, nil
}

func getRunbook(ctx context.Context, call addon.Call, name string) (*runbooksv1alpha1.Runbook, error) {
	u, err := call.Workspace.Resource(runbooksGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var rb runbooksv1alpha1.Runbook
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &rb); err != nil {
		return nil, err
	}
	return &rb, nil
}

func createRunbook(ctx context.Context, call addon.Call, rb *runbooksv1alpha1.Runbook) (*runbooksv1alpha1.Runbook, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(rb)
	if err != nil {
		return nil, err
	}
	u, err := call.Workspace.Resource(runbooksGVR).Create(ctx, &unstructured.Unstructured{Object: m}, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out runbooksv1alpha1.Runbook
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateRunbook(ctx context.Context, call addon.Call, rb *runbooksv1alpha1.Runbook) (*runbooksv1alpha1.Runbook, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(rb)
	if err != nil {
		return nil, err
	}
	u, err := call.Workspace.Resource(runbooksGVR).Update(ctx, &unstructured.Unstructured{Object: m}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out runbooksv1alpha1.Runbook
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listExecutions(ctx context.Context, call addon.Call) ([]runbooksv1alpha1.RunbookExecution, error) {
	list, err := call.Workspace.Resource(executionsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]runbooksv1alpha1.RunbookExecution, 0, len(list.Items))
	for i := range list.Items {
		var ex runbooksv1alpha1.RunbookExecution
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &ex); err != nil {
			return nil, err
		}
		out = append(out, ex)
	}
	return out, nil
}

func getExecution(ctx context.Context, call addon.Call, name string) (*runbooksv1alpha1.RunbookExecution, error) {
	u, err := call.Workspace.Resource(executionsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var ex runbooksv1alpha1.RunbookExecution
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &ex); err != nil {
		return nil, err
	}
	return &ex, nil
}

func createExecution(ctx context.Context, call addon.Call, exec *runbooksv1alpha1.RunbookExecution) (*runbooksv1alpha1.RunbookExecution, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(exec)
	if err != nil {
		return nil, err
	}
	u, err := call.Workspace.Resource(executionsGVR).Create(ctx, &unstructured.Unstructured{Object: m}, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out runbooksv1alpha1.RunbookExecution
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateExecution(ctx context.Context, call addon.Call, exec *runbooksv1alpha1.RunbookExecution) (*runbooksv1alpha1.RunbookExecution, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(exec)
	if err != nil {
		return nil, err
	}
	u, err := call.Workspace.Resource(executionsGVR).Update(ctx, &unstructured.Unstructured{Object: m}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out runbooksv1alpha1.RunbookExecution
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateExecutionStatus(ctx context.Context, call addon.Call, exec *runbooksv1alpha1.RunbookExecution) (*runbooksv1alpha1.RunbookExecution, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(exec)
	if err != nil {
		return nil, err
	}
	u, err := call.Workspace.Resource(executionsGVR).UpdateStatus(ctx, &unstructured.Unstructured{Object: m}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out runbooksv1alpha1.RunbookExecution
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
