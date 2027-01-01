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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/klog/v2"

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/approvals/approvals"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadRequests(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := mayReadPolicies(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				ov, err := buildOverview(r.Context(), db, call)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, ov)
			},
		},
		{
			Name: "inbox",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadRequests(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				items, err := queryInbox(r.Context(), db, call, inboxFilter{
					Actor:    strings.TrimSpace(q.Get("actor")),
					State:    strings.TrimSpace(q.Get("state")),
					Category: strings.TrimSpace(q.Get("category")),
					Priority: strings.TrimSpace(q.Get("priority")),
					Search:   strings.TrimSpace(q.Get("q")),
				})
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"items": items, "total": len(items)})
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayReadRequests(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, gatherIntegrations(r.Context(), call))
			},
		},
		{
			Name: "audit",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				reqName := strings.TrimSpace(r.URL.Query().Get("request"))
				queryStr := strings.TrimSpace(r.URL.Query().Get("q"))
				if err := mayReadRequests(r.Context(), call, reqName); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
				if limit <= 0 {
					limit = 100
				}
				decisions, err := approvals.SearchDecisions(r.Context(), db.Workspace(call.Cluster), reqName, queryStr, limit)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"decisions": decisions, "total": len(decisions)})
			},
		},
	}
}

type inboxFilter struct {
	Actor    string
	State    string
	Category string
	Priority string
	Search   string
}

func buildOverview(ctx context.Context, db *database.DB, call addon.Call) (*approvals.Overview, error) {
	policies, err := listPolicyObjs(ctx, call)
	if err != nil {
		return nil, err
	}
	requests, err := listRequestObjs(ctx, call)
	if err != nil {
		return nil, err
	}
	allDecisions, err := approvals.ListAllDecisions(ctx, db.Workspace(call.Cluster))
	if err != nil {
		return nil, err
	}
	ov := approvals.BuildOverview(policies, requests, approvals.SummarizeDecisions(allDecisions), time.Now().UTC())
	return &ov, nil
}

func queryInbox(ctx context.Context, db *database.DB, call addon.Call, f inboxFilter) ([]approvals.InboxItem, error) {
	var policies []approvalsv1alpha1.ApprovalPolicy
	if mayReadPolicies(ctx, call, "") == nil {
		if list, err := listPolicyObjs(ctx, call); err == nil {
			policies = list
		}
	}
	requests, err := listRequestObjs(ctx, call)
	if err != nil {
		return nil, err
	}
	allDecisions, err := approvals.ListAllDecisions(ctx, db.Workspace(call.Cluster))
	if err != nil {
		return nil, err
	}
	policyMap := make(map[string]*approvalsv1alpha1.ApprovalPolicy, len(policies))
	for i := range policies {
		policyMap[policies[i].Name] = &policies[i]
	}
	byUID := approvals.SummarizeDecisions(allDecisions)
	now := time.Now().UTC()
	searchLower := strings.ToLower(f.Search)

	items := make([]approvals.InboxItem, 0, len(requests))
	for _, req := range requests {
		state := req.Spec.State
		if state == "" {
			state = approvalsv1alpha1.StatePending
		}
		if f.State != "" && f.State != "all" && state != f.State {
			continue
		}
		if f.Category != "" && f.Category != "all" && req.Spec.Category != f.Category {
			continue
		}
		priority := req.Spec.Priority
		if priority == "" {
			priority = approvalsv1alpha1.PriorityNormal
		}
		if f.Priority != "" && f.Priority != "all" && priority != f.Priority {
			continue
		}
		item := approvals.EnrichRequest(req, policyMap[req.Spec.PolicyRef], byUID[string(req.UID)].Decisions, now)
		if f.Actor != "" && !approvals.ActorInList(f.Actor, item.StageApprovers) {
			continue
		}
		if searchLower != "" {
			haystack := strings.ToLower(strings.Join([]string{
				item.Name,
				item.Title,
				item.Description,
				item.Requester,
				item.Team,
				item.PolicyRef,
				item.PolicyDisplayName,
			}, " "))
			if !strings.Contains(haystack, searchLower) {
				continue
			}
		}
		items = append(items, item)
	}
	approvals.SortBySLAUrgency(items)
	return items, nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

// checkAllowed delegates to call.Allowed in production and can be stubbed in unit tests.
var checkAllowed = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func checkPermission(ctx context.Context, call addon.Call, group, version, resource, name, verb string) error {
	res, sub, _ := strings.Cut(resource, "/")
	allowed, err := checkAllowed(ctx, call, authorizationv1.ResourceAttributes{
		Group:       group,
		Version:     version,
		Resource:    res,
		Subresource: sub,
		Name:        name,
		Verb:        verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s %s failed: %w", verb, resource, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " " + resource + " in this workspace")
	}
	return nil
}

func mayReadRequests(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	return checkPermission(ctx, call, approvalRequests.Group, approvalRequests.Version, approvalRequests.Resource, name, verb)
}

func mayCreateRequests(ctx context.Context, call addon.Call) error {
	return checkPermission(ctx, call, approvalRequests.Group, approvalRequests.Version, approvalRequests.Resource, "", "create")
}

func mayActOnRequest(ctx context.Context, call addon.Call, name string) error {
	return checkPermission(ctx, call, approvalRequests.Group, approvalRequests.Version, approvalRequests.Resource, name, "update")
}

func mayReadPolicies(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	return checkPermission(ctx, call, approvalPolicies.Group, approvalPolicies.Version, approvalPolicies.Resource, name, verb)
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	var ve *verbcall.Error
	if errors.As(err, &ve) ||
		apierrors.IsInvalid(err) ||
		apierrors.IsBadRequest(err) ||
		apierrors.IsNotFound(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsUnauthorized(err) ||
		apierrors.IsConflict(err) ||
		meta.IsNoMatchError(err) {
		st, code, msg := mapUpstreamError(err)
		if code == "" {
			code = "UpstreamError"
		}
		addon.Fail(w, st, code, msg)
		return
	}
	klog.FromContext(r.Context()).Error(err, "The approvals database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
