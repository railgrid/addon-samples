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
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/approvals/approvals"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

type verbInput struct {
	Actor   string `json:"actor,omitempty"`
	Comment string `json:"comment,omitempty"`
}

type actionResult struct {
	Request         approvalsv1alpha1.ApprovalRequest `json:"request"`
	Decision        approvals.Decision                `json:"decision"`
	StageEvaluation *approvals.StageEvaluation        `json:"stageEvaluation,omitempty"`
	Advanced        bool                              `json:"advanced"`
	Completed       bool                              `json:"completed"`
}

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: approvalRequests.Resource,
			Name:     "approve",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				handleDecisionVerb(w, r, call, db, "approve")
			},
		},
		{
			Resource: approvalRequests.Resource,
			Name:     "reject",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				handleDecisionVerb(w, r, call, db, "reject")
			},
		},
		{
			Resource: approvalRequests.Resource,
			Name:     "escalate",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				handleDecisionVerb(w, r, call, db, "escalate")
			},
		},
		{
			Resource: approvalRequests.Resource,
			Name:     "cancel",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				handleDecisionVerb(w, r, call, db, "cancel")
			},
		},
		{
			Resource: approvalRequests.Resource,
			Name:     "publish-audit-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				name := strings.TrimSpace(call.Name)
				if name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "request name is required")
					return
				}
				if err := mayActOnRequest(r.Context(), call, name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in publishAuditDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, status, code, err := doPublishAuditDoc(r.Context(), db, call, name, in)
				if err != nil {
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: approvalRequests.Resource,
			Name:     "create-followup-workitem",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				name := strings.TrimSpace(call.Name)
				if name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "request name is required")
					return
				}
				if err := mayActOnRequest(r.Context(), call, name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in createFollowupWorkItemInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, status, code, err := doCreateFollowupWorkItem(r.Context(), call, name, in)
				if err != nil {
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only: %s is not served", call.Resource, r.Method))
	return false
}

func handleDecisionVerb(w http.ResponseWriter, r *http.Request, call addon.Call, db *database.DB, action string) {
	if !onlyPOST(w, r, call) {
		return
	}
	name := strings.TrimSpace(call.Name)
	if name == "" {
		addon.Fail(w, http.StatusBadRequest, "BadInput", "request name is required")
		return
	}
	if err := mayActOnRequest(r.Context(), call, name); err != nil {
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
		return
	}
	var in verbInput
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
		return
	}
	result, status, code, err := executeDecision(r.Context(), db, call, name, action, in.Actor, in.Comment)
	if err != nil {
		addon.Fail(w, status, code, err.Error())
		return
	}
	addon.Result(w, result)
}

func resolveActor(provided string, call addon.Call) string {
	if s := strings.TrimSpace(provided); s != "" {
		return s
	}
	if call.Caller != nil && strings.TrimSpace(call.Caller.GetName()) != "" {
		return strings.TrimSpace(call.Caller.GetName())
	}
	return "unknown"
}

func executeDecision(ctx context.Context, db *database.DB, call addon.Call, name, action, actor, comment string) (*actionResult, int, string, error) {
	action = strings.ToLower(strings.TrimSpace(action))
	comment = strings.TrimSpace(comment)
	actorName := resolveActor(actor, call)

	if action == "reject" && comment == "" {
		return nil, http.StatusBadRequest, "CommentRequired", approvals.ErrCommentRequired
	}

	req, err := getRequestObj(ctx, call, name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("ApprovalRequest %q was not found", name)
		}
		st, code, msg := mapUpstreamError(err)
		return nil, st, code, errors.New(msg)
	}

	state := req.Spec.State
	if state == "" {
		state = approvalsv1alpha1.StatePending
	}
	if state != approvalsv1alpha1.StatePending {
		return nil, http.StatusConflict, "NotPending", fmt.Errorf("request %q is %s and cannot be modified", name, state)
	}

	policy, err := getPolicyObj(ctx, call, req.Spec.PolicyRef)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusConflict, "PolicyNotFound", fmt.Errorf("referenced ApprovalPolicy %q was not found", req.Spec.PolicyRef)
		}
		st, code, msg := mapUpstreamError(err)
		return nil, st, code, errors.New(msg)
	}

	if len(policy.Spec.Stages) == 0 || req.Spec.CurrentStageIndex < 0 || req.Spec.CurrentStageIndex >= len(policy.Spec.Stages) {
		return nil, http.StatusConflict, "InvalidStage", approvals.ErrInvalidStage
	}
	stage := policy.Spec.Stages[req.Spec.CurrentStageIndex]

	ws := db.Workspace(call.Cluster)
	existing, err := approvals.ListDecisionsForRequest(ctx, ws, string(req.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", errors.New("could not read decision history")
	}

	now := time.Now().UTC()
	decision := approvals.Decision{
		ID:          approvals.NewDecisionID(now),
		RequestUID:  string(req.UID),
		RequestName: req.Name,
		StageKey:    stage.Key,
		StageLabel:  stage.Label,
		Actor:       actorName,
		Comment:     comment,
		CreatedAt:   now,
	}

	var (
		evalPtr   *approvals.StageEvaluation
		advanced  bool
		completed bool
	)

	switch action {
	case "approve":
		if approvals.HasActorApprovedStage(existing, stage.Key, actorName) {
			return nil, http.StatusConflict, "DuplicateVote", fmt.Errorf("%s has already approved stage %q", actorName, stage.Label)
		}
		decision.Decision = approvals.DecisionApproved
		if err := approvals.InsertDecision(ctx, ws, decision); err != nil {
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", errors.New("could not record approval decision")
		}
		all := append(existing, decision)
		eval := approvals.EvaluateStage(stage, all, req.Name)
		evalPtr = &eval
		outcome := approvals.ResolveStageTransition(policy.Spec.Stages, req.Spec.CurrentStageIndex, eval)
		req.Spec.CurrentStageIndex = outcome.NextStageIndex
		req.Spec.State = outcome.NextState
		advanced = outcome.Advanced
		completed = outcome.Completed
		if completed {
			req.Spec.ResolvedAt = approvals.FormatTimestamp(now)
		}

	case "reject":
		decision.Decision = approvals.DecisionRejected
		if err := approvals.InsertDecision(ctx, ws, decision); err != nil {
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", errors.New("could not record rejection decision")
		}
		req.Spec.State = approvalsv1alpha1.StateRejected
		req.Spec.ResolvedAt = approvals.FormatTimestamp(now)
		completed = true

	case "escalate":
		decision.Decision = approvals.DecisionEscalated
		if decision.Comment == "" {
			decision.Comment = "Escalated for urgent review"
		}
		if err := approvals.InsertDecision(ctx, ws, decision); err != nil {
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", errors.New("could not record escalation decision")
		}
		req.Spec.Priority = approvalsv1alpha1.PriorityUrgent

	case "cancel":
		decision.Decision = approvals.DecisionCancelled
		if err := approvals.InsertDecision(ctx, ws, decision); err != nil {
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", errors.New("could not record cancellation decision")
		}
		req.Spec.State = approvalsv1alpha1.StateCancelled
		req.Spec.ResolvedAt = approvals.FormatTimestamp(now)
		completed = true

	default:
		return nil, http.StatusBadRequest, "InvalidDecision", approvals.ErrInvalidDecision
	}

	updated, err := updateRequestObj(ctx, call, req)
	if err != nil {
		st, code, msg := mapUpstreamError(err)
		return nil, st, code, errors.New(msg)
	}

	return &actionResult{
		Request:         *updated,
		Decision:        decision,
		StageEvaluation: evalPtr,
		Advanced:        advanced,
		Completed:       completed,
	}, http.StatusOK, "", nil
}

func getRequestObj(ctx context.Context, call addon.Call, name string) (*approvalsv1alpha1.ApprovalRequest, error) {
	u, err := call.Workspace.Resource(approvalRequests).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out approvalsv1alpha1.ApprovalRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listRequestObjs(ctx context.Context, call addon.Call) ([]approvalsv1alpha1.ApprovalRequest, error) {
	list, err := call.Workspace.Resource(approvalRequests).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]approvalsv1alpha1.ApprovalRequest, 0, len(list.Items))
	for _, item := range list.Items {
		var r approvalsv1alpha1.ApprovalRequest
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func updateRequestObj(ctx context.Context, call addon.Call, req *approvalsv1alpha1.ApprovalRequest) (*approvalsv1alpha1.ApprovalRequest, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(req)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(approvalsv1alpha1.SchemeGroupVersion.WithKind("ApprovalRequest"))
	updated, err := call.Workspace.Resource(approvalRequests).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out approvalsv1alpha1.ApprovalRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func createRequestObj(ctx context.Context, call addon.Call, req *approvalsv1alpha1.ApprovalRequest) (*approvalsv1alpha1.ApprovalRequest, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(req)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(approvalsv1alpha1.SchemeGroupVersion.WithKind("ApprovalRequest"))
	created, err := call.Workspace.Resource(approvalRequests).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out approvalsv1alpha1.ApprovalRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getPolicyObj(ctx context.Context, call addon.Call, name string) (*approvalsv1alpha1.ApprovalPolicy, error) {
	if strings.TrimSpace(name) == "" {
		return nil, apierrors.NewNotFound(approvalPolicies.GroupResource(), name)
	}
	u, err := call.Workspace.Resource(approvalPolicies).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out approvalsv1alpha1.ApprovalPolicy
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listPolicyObjs(ctx context.Context, call addon.Call) ([]approvalsv1alpha1.ApprovalPolicy, error) {
	list, err := call.Workspace.Resource(approvalPolicies).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]approvalsv1alpha1.ApprovalPolicy, 0, len(list.Items))
	for _, item := range list.Items {
		var p approvalsv1alpha1.ApprovalPolicy
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
