/*
Copyright 2026 The Railgrid Contributors.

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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/recruiting/recruiting"
)

type advanceStageInput struct {
	Stage           string `json:"stage"`
	RejectionReason string `json:"rejectionReason,omitempty"`
	Reopen          bool   `json:"reopen,omitempty"`
	OverrideReason  string `json:"overrideReason,omitempty"`
	Notes           string `json:"notes,omitempty"`
}

type submitScorecardInput struct {
	Stage            string           `json:"stage,omitempty"`
	InterviewerName  string           `json:"interviewerName"`
	InterviewerEmail string           `json:"interviewerEmail"`
	Recommendation   string           `json:"recommendation"`
	OverallScore     int32            `json:"overallScore"`
	CriteriaScores   map[string]int32 `json:"criteriaScores,omitempty"`
	Strengths        string           `json:"strengths,omitempty"`
	Concerns         string           `json:"concerns,omitempty"`
	Summary          string           `json:"summary,omitempty"`
}

type updateJobStateInput struct {
	State string `json:"state"`
	Notes string `json:"notes,omitempty"`
}

type publishPacketInput struct {
	LibraryName string `json:"libraryName,omitempty"`
	Title       string `json:"title,omitempty"`
	CustomNotes string `json:"customNotes,omitempty"`
}

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "candidates",
			Name:     "advance-stage",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in advanceStageInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, status, code, err := executeAdvanceStage(r.Context(), db, call, call.Name, in)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "candidates",
			Name:     "submit-scorecard",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in submitScorecardInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, status, code, err := executeSubmitScorecard(r.Context(), db, call, call.Name, in)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "candidates",
			Name:     "publish-packet",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, candidatesRes, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in publishPacketInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, status, code, err := executePublishPacket(r.Context(), db, call, call.Name, in)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "jobopenings",
			Name:     "update-job-state",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, jobOpeningsRes, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in updateJobStateInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				out, status, code, err := executeUpdateJobState(r.Context(), call, call.Name, in)
				if err != nil {
					addon.Fail(w, status, code, err.Error())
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
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only", call.Resource))
	return false
}

func executeAdvanceStage(ctx context.Context, db *database.DB, call addon.Call, candidateName string, in advanceStageInput) (map[string]any, int, string, error) {
	targetStage := strings.TrimSpace(in.Stage)
	if !recruiting.IsValidStage(targetStage) {
		return nil, http.StatusBadRequest, "BadInput", fmt.Errorf("stage %q must be one of: %s", targetStage, strings.Join(recruiting.AllStages, ", "))
	}

	cand, err := getCandidate(ctx, call, candidateName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("candidate %q not found", candidateName)
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	if cand.Spec.JobRef != "" {
		if err := checkAllowed(ctx, call, jobOpeningsRes, cand.Spec.JobRef, "get"); err != nil {
			return nil, http.StatusForbidden, "Forbidden", err
		}
	}

	var updated *recruitingv1alpha1.Candidate
	prevStage := cand.Spec.Stage
	if prevStage == "" {
		prevStage = recruiting.StageApplied
	}

	ws := db.Workspace(call.Cluster)
	lockErr := recruiting.WithStageTransitionLock(ctx, ws, cand.Spec.JobRef, string(cand.UID), func() error {
		latest, err := getCandidate(ctx, call, candidateName)
		if err != nil {
			return err
		}
		prevStage = latest.Spec.Stage
		if prevStage == "" {
			prevStage = recruiting.StageApplied
		}
		headcount := int32(1)
		if job, err := getJobOpening(ctx, call, latest.Spec.JobRef); err == nil && job.Spec.Headcount > 0 {
			headcount = job.Spec.Headcount
		}
		allCands, err := listCandidates(ctx, call)
		if err != nil {
			return err
		}
		var hiredOther int32
		for _, other := range allCands {
			if other.Spec.JobRef == latest.Spec.JobRef && other.Name != latest.Name && other.Spec.Stage == recruiting.StageHired {
				hiredOther++
			}
		}
		if err := recruiting.ValidateStageTransition(prevStage, targetStage, in.Reopen, hiredOther, headcount, in.OverrideReason); err != nil {
			return err
		}

		latest.Spec.Stage = targetStage
		latest.Spec.StageEnteredAt = time.Now().UTC().Format("2006-01-02")
		if targetStage == recruiting.StageRejected || targetStage == recruiting.StageWithdrawn {
			if strings.TrimSpace(in.RejectionReason) != "" {
				latest.Spec.RejectionReason = strings.TrimSpace(in.RejectionReason)
			}
		} else if in.Reopen {
			latest.Spec.RejectionReason = ""
		}
		if strings.TrimSpace(in.Notes) != "" {
			if strings.TrimSpace(latest.Spec.Notes) == "" {
				latest.Spec.Notes = strings.TrimSpace(in.Notes)
			} else {
				latest.Spec.Notes = strings.TrimSpace(latest.Spec.Notes) + "\n" + strings.TrimSpace(in.Notes)
			}
		}
		if strings.TrimSpace(in.OverrideReason) != "" {
			note := fmt.Sprintf("[headcount override] %s", strings.TrimSpace(in.OverrideReason))
			if strings.TrimSpace(latest.Spec.Notes) == "" {
				latest.Spec.Notes = note
			} else {
				latest.Spec.Notes = strings.TrimSpace(latest.Spec.Notes) + "\n" + note
			}
		}

		updated, err = updateCandidate(ctx, call, latest)
		return err
	})
	if lockErr != nil {
		switch {
		case errors.Is(lockErr, recruiting.ErrTerminalStage):
			return nil, http.StatusConflict, "TerminalStage", lockErr
		case errors.Is(lockErr, recruiting.ErrHeadcountFull):
			return nil, http.StatusConflict, "HeadcountFull", lockErr
		case apierrors.IsConflict(lockErr):
			return nil, http.StatusConflict, "Conflict", lockErr
		case apierrors.IsNotFound(lockErr):
			return nil, http.StatusNotFound, "NotFound", lockErr
		case apierrors.IsInvalid(lockErr) || apierrors.IsBadRequest(lockErr):
			return nil, http.StatusBadRequest, "BadInput", lockErr
		default:
			if errors.Is(lockErr, database.ErrNotReady) {
				return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", lockErr
			}
			return nil, http.StatusInternalServerError, "InternalError", lockErr
		}
	}

	return map[string]any{
		"name":            updated.Name,
		"previousStage":   prevStage,
		"stage":           updated.Spec.Stage,
		"stageEnteredAt":  updated.Spec.StageEnteredAt,
		"rejectionReason": updated.Spec.RejectionReason,
		"reopened":        in.Reopen && recruiting.IsTerminalStage(prevStage),
	}, http.StatusOK, "", nil
}

func executeSubmitScorecard(ctx context.Context, db *database.DB, call addon.Call, candidateName string, in submitScorecardInput) (map[string]any, int, string, error) {
	cand, err := getCandidate(ctx, call, candidateName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("candidate %q not found", candidateName)
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	if cand.Spec.JobRef != "" {
		if err := checkAllowed(ctx, call, jobOpeningsRes, cand.Spec.JobRef, "get"); err != nil {
			return nil, http.StatusForbidden, "Forbidden", err
		}
	}
	stage := strings.TrimSpace(in.Stage)
	if stage == "" {
		stage = cand.Spec.Stage
		if stage == "" {
			stage = recruiting.StageApplied
		}
	}
	ws := db.Workspace(call.Cluster)
	sc, err := recruiting.SubmitScorecard(ctx, ws, recruiting.ScorecardInput{
		CandidateUID:     string(cand.UID),
		CandidateName:    cand.Name,
		JobName:          cand.Spec.JobRef,
		Stage:            stage,
		InterviewerName:  in.InterviewerName,
		InterviewerEmail: in.InterviewerEmail,
		Recommendation:   in.Recommendation,
		OverallScore:     in.OverallScore,
		CriteriaScores:   in.CriteriaScores,
		Strengths:        in.Strengths,
		Concerns:         in.Concerns,
		Summary:          in.Summary,
	})
	if err != nil {
		if errors.Is(err, recruiting.ErrDuplicateReviewer) {
			return nil, http.StatusConflict, "DuplicateReviewer", err
		}
		if errors.Is(err, database.ErrNotReady) {
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
		}
		return nil, http.StatusBadRequest, "BadInput", err
	}

	stats, _ := recruiting.StatsForCandidate(ctx, ws, string(cand.UID))
	avg := recruiting.AvgScoreHundredths(stats.ScoreSum, stats.Count)
	// Best-effort immediate status refresh so UI reflects new scorecard without waiting.
	cand.Status.ScorecardCount = stats.Count
	cand.Status.AvgScoreHundredths = avg
	cand.Status.StrongYesCount = stats.StrongYesCount
	cand.Status.NoHireCount = stats.NoHireCount
	_ = updateCandidateStatus(ctx, call, cand)

	return map[string]any{
		"scorecard": sc,
		"stats": map[string]any{
			"scorecardCount":     stats.Count,
			"avgScoreHundredths": avg,
			"strongYesCount":     stats.StrongYesCount,
			"noHireCount":        stats.NoHireCount,
		},
	}, http.StatusOK, "", nil
}

func executeUpdateJobState(ctx context.Context, call addon.Call, jobName string, in updateJobStateInput) (map[string]any, int, string, error) {
	state := strings.TrimSpace(in.State)
	if !recruiting.IsValidJobState(state) {
		return nil, http.StatusBadRequest, "BadInput", fmt.Errorf("state %q must be one of: %s", state, strings.Join(recruiting.AllJobStates, ", "))
	}
	job, err := getJobOpening(ctx, call, jobName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("job opening %q not found", jobName)
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	prevState := job.Spec.State
	if prevState == "" {
		prevState = recruiting.JobStateOpen
	}
	job.Spec.State = state
	if state == recruiting.JobStateOpen && strings.TrimSpace(job.Spec.OpenedAt) == "" {
		job.Spec.OpenedAt = time.Now().UTC().Format("2006-01-02")
	}
	if strings.TrimSpace(in.Notes) != "" {
		if strings.TrimSpace(job.Spec.Notes) == "" {
			job.Spec.Notes = strings.TrimSpace(in.Notes)
		} else {
			job.Spec.Notes = strings.TrimSpace(job.Spec.Notes) + "\n" + strings.TrimSpace(in.Notes)
		}
	}
	updated, err := updateJobOpening(ctx, call, job)
	if err != nil {
		if apierrors.IsConflict(err) {
			return nil, http.StatusConflict, "Conflict", err
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}
	return map[string]any{
		"name":          updated.Name,
		"previousState": prevState,
		"state":         updated.Spec.State,
		"openedAt":      updated.Spec.OpenedAt,
	}, http.StatusOK, "", nil
}

func executePublishPacket(ctx context.Context, db *database.DB, call addon.Call, candidateName string, in publishPacketInput) (map[string]any, int, string, error) {
	cand, err := getCandidate(ctx, call, candidateName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("candidate %q not found", candidateName)
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		return nil, http.StatusBadGateway, "UpstreamError", err
	}

	var job *recruitingv1alpha1.JobOpening
	if cand.Spec.JobRef != "" {
		if err := checkAllowed(ctx, call, jobOpeningsRes, cand.Spec.JobRef, "get"); err != nil {
			return nil, http.StatusForbidden, "Forbidden", err
		}
		if j, jErr := getJobOpening(ctx, call, cand.Spec.JobRef); jErr == nil {
			job = j
		}
	}

	ws := db.Workspace(call.Cluster)
	scorecards, err := recruiting.ListByCandidate(ctx, ws, string(cand.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	stats, err := recruiting.StatsForCandidate(ctx, ws, string(cand.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}

	now := time.Now().UTC()
	candView := recruiting.BuildCandidateView(cand, job, stats, now)
	var jobView *recruiting.JobView
	var criteria []string
	if job != nil {
		criteria = job.Spec.RubricCriteria
		jv := recruiting.BuildJobView(job, []*recruitingv1alpha1.Candidate{cand}, stats.Count, now)
		jobView = &jv
	}
	normCriteria := recruiting.NormalizeCriteria(criteria)
	criteriaAvgs := recruiting.ComputeCriterionAverages(scorecards, normCriteria)
	consensus := recruiting.ComputeConsensus(scorecards)

	title := strings.TrimSpace(in.Title)
	if title == "" {
		rolePart := candView.JobTitle
		if rolePart == "" {
			rolePart = candView.JobRef
		}
		if rolePart != "" {
			title = fmt.Sprintf("Interview Packet: %s — %s", candView.FullName, rolePart)
		} else {
			title = fmt.Sprintf("Interview Packet: %s", candView.FullName)
		}
	}
	markdown := buildInterviewPacketMarkdown(candView, jobView, scorecards, criteriaAvgs, consensus, in.CustomNotes)
	libName := discoverWorksuiteLibrary(ctx, call, in.LibraryName)

	if call.Config == nil {
		return map[string]any{
			"available":       false,
			"reason":          "Worksuite is not connected in this workspace.",
			"libraryName":     libName,
			"title":           title,
			"previewMarkdown": markdown,
		}, http.StatusOK, "", nil
	}

	docName := fmt.Sprintf("interview-%s-%s", slugDNSLabel(cand.Name), randomSuffix())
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
				"reason":          "Worksuite is not bound or accessible in this workspace.",
				"libraryName":     libName,
				"title":           title,
				"previewMarkdown": markdown,
			}, http.StatusOK, "", nil
		}
		var ve *verbcall.Error
		if errors.As(err, &ve) {
			if ve.Status == http.StatusBadRequest || ve.Status == http.StatusUnprocessableEntity {
				return nil, http.StatusBadRequest, "WorksuiteInvalid", fmt.Errorf("creating Worksuite document: %w", err)
			}
			return nil, http.StatusBadGateway, "WorksuiteError", fmt.Errorf("creating Worksuite document: %w", err)
		}
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			return nil, http.StatusBadRequest, "WorksuiteInvalid", fmt.Errorf("creating Worksuite document: %w", err)
		}
		return nil, http.StatusBadGateway, "WorksuiteError", fmt.Errorf("creating Worksuite document: %w", err)
	}

	createdRef := strings.TrimSpace(result.Document.Name)
	if createdRef == "" {
		createdRef = docName
	}
	cand.Spec.InterviewPacketDocRef = createdRef
	if updated, uErr := updateCandidate(ctx, call, cand); uErr == nil {
		cand = updated
	}
	return map[string]any{
		"available":       true,
		"documentRef":     createdRef,
		"libraryName":     libName,
		"title":           title,
		"previewMarkdown": markdown,
		"candidate":       recruiting.BuildCandidateView(cand, job, stats, now),
	}, http.StatusOK, "", nil
}

// Dynamic client helpers for verbs, endpoints, and MCP tools.
func getJobOpening(ctx context.Context, call addon.Call, name string) (*recruitingv1alpha1.JobOpening, error) {
	u, err := call.Workspace.Resource(jobOpeningsRes).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out recruitingv1alpha1.JobOpening
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listJobOpenings(ctx context.Context, call addon.Call) ([]*recruitingv1alpha1.JobOpening, error) {
	list, err := call.Workspace.Resource(jobOpeningsRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]*recruitingv1alpha1.JobOpening, 0, len(list.Items))
	for i := range list.Items {
		var item recruitingv1alpha1.JobOpening
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &item); err != nil {
			return nil, err
		}
		out = append(out, &item)
	}
	return out, nil
}

func updateJobOpening(ctx context.Context, call addon.Call, job *recruitingv1alpha1.JobOpening) (*recruitingv1alpha1.JobOpening, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(job)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	res, err := call.Workspace.Resource(jobOpeningsRes).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out recruitingv1alpha1.JobOpening
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getCandidate(ctx context.Context, call addon.Call, name string) (*recruitingv1alpha1.Candidate, error) {
	u, err := call.Workspace.Resource(candidatesRes).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out recruitingv1alpha1.Candidate
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listCandidates(ctx context.Context, call addon.Call) ([]*recruitingv1alpha1.Candidate, error) {
	list, err := call.Workspace.Resource(candidatesRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]*recruitingv1alpha1.Candidate, 0, len(list.Items))
	for i := range list.Items {
		var item recruitingv1alpha1.Candidate
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &item); err != nil {
			return nil, err
		}
		out = append(out, &item)
	}
	return out, nil
}

func updateCandidate(ctx context.Context, call addon.Call, cand *recruitingv1alpha1.Candidate) (*recruitingv1alpha1.Candidate, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(cand)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	res, err := call.Workspace.Resource(candidatesRes).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out recruitingv1alpha1.Candidate
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateCandidateStatus(ctx context.Context, call addon.Call, cand *recruitingv1alpha1.Candidate) error {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(cand)
	if err != nil {
		return err
	}
	u := &unstructured.Unstructured{Object: raw}
	_, err = call.Workspace.Resource(candidatesRes).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}
