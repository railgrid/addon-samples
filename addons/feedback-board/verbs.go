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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/feedback-board/feedback"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "featurerequests",
			Name:     "vote",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in struct {
					VoterID     string `json:"voterId"`
					VoterEmail  string `json:"voterEmail"`
					AccountName string `json:"accountName"`
					ARRCents    int64  `json:"arrCents"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				voterID := resolveVoterID(in.VoterID, in.VoterEmail, call)
				fr, err := getFeatureRequest(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				vote := feedback.Vote{
					RequestUID:  string(fr.UID),
					RequestName: fr.Name,
					VoterID:     voterID,
					VoterEmail:  strings.TrimSpace(in.VoterEmail),
					AccountName: strings.TrimSpace(in.AccountName),
					ARRCents:    in.ARRCents,
				}
				if err := feedback.ValidateVoteInput(vote); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				ws := db.Workspace(call.Cluster)
				if err := feedback.UpsertVote(r.Context(), ws, vote); err != nil {
					databaseFailed(w, r, err)
					return
				}
				st, err := syncRequestStatus(r.Context(), call, ws, fr)
				if err != nil {
					klog.FromContext(r.Context()).Error(err, "updating request status after vote", "request", fr.Name)
				}
				addon.Result(w, map[string]any{
					"request": fr.Name,
					"vote":    vote,
					"stats":   st,
					"score":   feedback.FormatPriorityScore(st.VoteCount, st.ImpactARRCents),
				})
			},
		},
		{
			Resource: "featurerequests",
			Name:     "unvote",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in struct {
					VoterID string `json:"voterId"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				voterID := resolveVoterID(in.VoterID, "", call)
				fr, err := getFeatureRequest(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				ws := db.Workspace(call.Cluster)
				removed, err := feedback.DeleteVote(r.Context(), ws, string(fr.UID), voterID)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				st, err := syncRequestStatus(r.Context(), call, ws, fr)
				if err != nil {
					klog.FromContext(r.Context()).Error(err, "updating request status after unvote", "request", fr.Name)
				}
				addon.Result(w, map[string]any{
					"request": fr.Name,
					"removed": removed,
					"stats":   st,
					"score":   feedback.FormatPriorityScore(st.VoteCount, st.ImpactARRCents),
				})
			},
		},
		{
			Resource: "featurerequests",
			Name:     "comment",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in struct {
					Author     string `json:"author"`
					Body       string `json:"body"`
					IsOfficial bool   `json:"isOfficial"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				fr, err := getFeatureRequest(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				author := strings.TrimSpace(in.Author)
				if author == "" && call.Caller != nil {
					author = call.Caller.GetName()
				}
				if author == "" {
					author = "Workspace member"
				}
				comment := feedback.Comment{
					RequestUID:  string(fr.UID),
					RequestName: fr.Name,
					Author:      author,
					IsOfficial:  in.IsOfficial,
					Body:        strings.TrimSpace(in.Body),
				}
				if err := feedback.ValidateCommentInput(comment); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				ws := db.Workspace(call.Cluster)
				saved, err := feedback.AddComment(r.Context(), ws, comment)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				st, err := syncRequestStatus(r.Context(), call, ws, fr)
				if err != nil {
					klog.FromContext(r.Context()).Error(err, "updating request status after comment", "request", fr.Name)
				}
				addon.Result(w, map[string]any{
					"comment": saved,
					"stats":   st,
				})
			},
		},
		{
			Resource: "featurerequests",
			Name:     "transition",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in struct {
					Status        string `json:"status"`
					TargetQuarter string `json:"targetQuarter"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				status := strings.TrimSpace(in.Status)
				if err := feedback.ValidateStatus(status); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				fr, err := transitionFeatureRequest(r.Context(), call, call.Name, status, in.TargetQuarter)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				addon.Result(w, map[string]any{
					"request":       fr.Name,
					"status":        fr.Spec.Status,
					"targetQuarter": fr.Spec.TargetQuarter,
				})
			},
		},
		{
			Resource: "featurerequests",
			Name:     "create-prd-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in CreatePRDDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				fr, err := getFeatureRequest(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				res, err := createWorksuitePRD(r.Context(), db, call, fr, in)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "featurerequests",
			Name:     "promote-to-factory",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in PromoteFactoryInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := requireResourceAccess(r.Context(), call, featureRequestsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				fr, err := getFeatureRequest(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				res, err := promoteRequestToFactory(r.Context(), db, call, fr, in)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is not allowed; use POST", r.Method))
	return false
}

func resolveVoterID(explicit, email string, call addon.Call) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	if v := strings.TrimSpace(email); v != "" {
		return v
	}
	if call.Caller != nil && strings.TrimSpace(call.Caller.GetName()) != "" {
		return strings.TrimSpace(call.Caller.GetName())
	}
	return ""
}

func getFeatureRequest(ctx context.Context, call addon.Call, name string) (*feedbackv1alpha1.FeatureRequest, error) {
	u, err := call.Workspace.Resource(featureRequestsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var fr feedbackv1alpha1.FeatureRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &fr); err != nil {
		return nil, err
	}
	return &fr, nil
}

func listFeatureRequests(ctx context.Context, call addon.Call) ([]feedbackv1alpha1.FeatureRequest, error) {
	list, err := call.Workspace.Resource(featureRequestsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]feedbackv1alpha1.FeatureRequest, 0, len(list.Items))
	for i := range list.Items {
		var fr feedbackv1alpha1.FeatureRequest
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &fr); err != nil {
			return nil, err
		}
		out = append(out, fr)
	}
	return out, nil
}

func listChangelogEntries(ctx context.Context, call addon.Call) ([]feedbackv1alpha1.ChangelogEntry, error) {
	list, err := call.Workspace.Resource(changelogGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]feedbackv1alpha1.ChangelogEntry, 0, len(list.Items))
	for i := range list.Items {
		var e feedbackv1alpha1.ChangelogEntry
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func transitionFeatureRequest(ctx context.Context, call addon.Call, name, status, targetQuarter string) (*feedbackv1alpha1.FeatureRequest, error) {
	u, err := call.Workspace.Resource(featureRequestsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	if err := unstructured.SetNestedField(u.Object, status, "spec", "status"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(targetQuarter) != "" {
		if err := unstructured.SetNestedField(u.Object, strings.TrimSpace(targetQuarter), "spec", "targetQuarter"); err != nil {
			return nil, err
		}
	}
	updated, err := call.Workspace.Resource(featureRequestsGVR).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var fr feedbackv1alpha1.FeatureRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &fr); err != nil {
		return nil, err
	}
	return &fr, nil
}

func syncRequestStatus(ctx context.Context, call addon.Call, ws database.Workspace, fr *feedbackv1alpha1.FeatureRequest) (feedback.RequestStats, error) {
	st, err := feedback.StatsForRequest(ctx, ws, string(fr.UID))
	if err != nil {
		return feedback.RequestStats{}, err
	}
	u, err := call.Workspace.Resource(featureRequestsGVR).Get(ctx, fr.Name, metav1.GetOptions{})
	if err != nil {
		return st, err
	}
	var latest feedbackv1alpha1.FeatureRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &latest); err != nil {
		return st, err
	}
	score := feedback.FormatPriorityScore(st.VoteCount, st.ImpactARRCents)
	latest.Status.VoteCount = st.VoteCount
	latest.Status.CommentCount = st.CommentCount
	latest.Status.ImpactARRCents = st.ImpactARRCents
	latest.Status.PriorityScore = score
	latest.Status.ObservedGeneration = latest.Generation
	meta.SetStatusCondition(&latest.Status.Conditions, metav1.Condition{
		Type:               feedbackv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d votes, %d comments, priority %s.", st.VoteCount, st.CommentCount, score),
		ObservedGeneration: latest.Generation,
	})
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&latest)
	if err != nil {
		return st, err
	}
	if _, err := call.Workspace.Resource(featureRequestsGVR).UpdateStatus(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{}); err != nil {
		return st, err
	}
	return st, nil
}

func handleKubeError(w http.ResponseWriter, err error) {
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		status := vcErr.Status
		if status < 400 || status >= 600 {
			status = http.StatusBadGateway
		}
		code := vcErr.Code
		if code == "" {
			code = "UpstreamError"
		}
		addon.Fail(w, status, code, vcErr.Error())
		return
	}
	switch {
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "Invalid", err.Error())
	default:
		addon.Fail(w, http.StatusInternalServerError, "InternalError", err.Error())
	}
}
