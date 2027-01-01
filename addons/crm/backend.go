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
	"k8s.io/klog/v2"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// endpoints are the CRM add-on's workspace-scoped read endpoints:
//
//	GET .../pipeline                                         deals grouped by stage + KPI totals + forecast + funnel
//	GET .../activities?entityKind=&entityUID=&type=&limit=50 chronological activity timeline
//	GET .../search?q=                                        unified search across kinds & activities
//	GET .../integrations                                     live status of optional Worksuite, Agents, Code integrations
//
// Every handler asks kcp whether the caller may read the underlying kinds
// before reading workspace objects or database rows.
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{Name: "integrations", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			if err := allowCRMReader(r.Context(), call); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			addon.Result(w, probeIntegrations(r.Context(), call.Workspace))
		}},
		{Name: "pipeline", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			if err := allowResource(r.Context(), call, dealsResource.Resource, "", "list"); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			deals, err := listDeals(r.Context(), call.Workspace)
			if err != nil {
				addon.Fail(w, http.StatusInternalServerError, "ListFailed", "could not list deals")
				return
			}
			accountNames := map[string]string{}
			if canAccts, _ := checkAllowed(r.Context(), call, accountsResource.Resource, "", "list"); canAccts {
				if accounts, err := listAccounts(r.Context(), call.Workspace); err == nil {
					for _, a := range accounts {
						accountNames[a.Name] = a.Spec.DisplayName
					}
				}
			}
			summary := crm.ComputePipelineSummary(deals, accountNames, time.Now().UTC())
			addon.Result(w, summary)
		}},
		{Name: "activities", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			q := r.URL.Query()
			entityKind := strings.TrimSpace(q.Get("entityKind"))
			entityUID := strings.TrimSpace(q.Get("entityUID"))
			actType := strings.TrimSpace(q.Get("type"))
			includeDeals := strings.EqualFold(q.Get("includeDeals"), "true")
			limit := 50
			if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 || n > 200 {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "limit must be an integer between 1 and 200")
					return
				}
				limit = n
			}
			if entityKind != "" && !crm.IsValidEntityKind(entityKind) {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "entityKind must be Account or Deal")
				return
			}
			if actType != "" && !crm.IsValidActivityType(actType) {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "invalid activity type")
				return
			}

			var allowedKinds []string
			canAccts, err := checkAllowed(r.Context(), call, accountsResource.Resource, "", "list")
			if err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			canDeals, err := checkAllowed(r.Context(), call, dealsResource.Resource, "", "list")
			if err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			if entityKind == crm.EntityKindAccount {
				if !canAccts {
					addon.Fail(w, http.StatusForbidden, "Forbidden", "you may not list accounts in this workspace")
					return
				}
				allowedKinds = []string{crm.EntityKindAccount}
			} else if entityKind == crm.EntityKindDeal {
				if !canDeals {
					addon.Fail(w, http.StatusForbidden, "Forbidden", "you may not list deals in this workspace")
					return
				}
				allowedKinds = []string{crm.EntityKindDeal}
			} else {
				if canAccts {
					allowedKinds = append(allowedKinds, crm.EntityKindAccount)
				}
				if canDeals {
					allowedKinds = append(allowedKinds, crm.EntityKindDeal)
				}
				if len(allowedKinds) == 0 {
					addon.Fail(w, http.StatusForbidden, "Forbidden", "you may not list accounts or deals in this workspace")
					return
				}
			}

			filter := crm.ActivityFilter{
				EntityKind:   entityKind,
				EntityUID:    entityUID,
				ActivityType: actType,
				AllowedKinds: allowedKinds,
				Limit:        limit,
			}

			// Account 360 convenience: include activities logged on the Account's Deals too.
			if entityKind == crm.EntityKindAccount && entityUID != "" && includeDeals && canDeals {
				if accts, err := listAccounts(r.Context(), call.Workspace); err == nil {
					var acctName string
					for _, a := range accts {
						if string(a.UID) == entityUID {
							acctName = a.Name
							break
						}
					}
					if acctName != "" {
						if deals, err := listDeals(r.Context(), call.Workspace); err == nil {
							uids := []string{entityUID}
							for _, d := range deals {
								if d.Spec.AccountRef == acctName && d.UID != "" {
									uids = append(uids, string(d.UID))
								}
							}
							filter.EntityKind = ""
							filter.EntityUID = ""
							filter.EntityUIDs = uids
							filter.AllowedKinds = []string{crm.EntityKindAccount, crm.EntityKindDeal}
						}
					}
				}
			}

			items, err := crm.ListActivities(r.Context(), db.Workspace(call.Cluster), filter)
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, map[string]any{"activities": items})
		}},
		{Name: "search", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			query := strings.TrimSpace(r.URL.Query().Get("q"))
			limit := 20
			if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 || n > 100 {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "limit must be an integer between 1 and 100")
					return
				}
				limit = n
			}
			res, err := runUnifiedSearch(r.Context(), call, db.Workspace(call.Cluster), query, limit)
			if err != nil {
				var forbidden forbiddenError
				if errors.As(err, &forbidden) {
					addon.Fail(w, http.StatusForbidden, "Forbidden", forbidden.Error())
					return
				}
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, res)
		}},
	}
}

type forbiddenError struct{ msg string }

func (e forbiddenError) Error() string { return e.msg }

func runUnifiedSearch(ctx context.Context, call addon.Call, ws database.Workspace, query string, limit int) (crm.SearchResponse, error) {
	canAccts, err := checkAllowed(ctx, call, accountsResource.Resource, "", "list")
	if err != nil {
		return crm.SearchResponse{}, err
	}
	canContacts, err := checkAllowed(ctx, call, contactsResource.Resource, "", "list")
	if err != nil {
		return crm.SearchResponse{}, err
	}
	canDeals, err := checkAllowed(ctx, call, dealsResource.Resource, "", "list")
	if err != nil {
		return crm.SearchResponse{}, err
	}
	if !canAccts && !canContacts && !canDeals {
		return crm.SearchResponse{}, forbiddenError{"you may not read CRM records in this workspace"}
	}

	var accounts []crmv1alpha1.Account
	var contacts []crmv1alpha1.Contact
	var deals []crmv1alpha1.Deal
	var allowedKinds []string

	if canAccts {
		allowedKinds = append(allowedKinds, crm.EntityKindAccount)
		if accounts, err = listAccounts(ctx, call.Workspace); err != nil {
			return crm.SearchResponse{}, err
		}
	}
	if canContacts {
		if contacts, err = listContacts(ctx, call.Workspace); err != nil {
			return crm.SearchResponse{}, err
		}
	}
	if canDeals {
		allowedKinds = append(allowedKinds, crm.EntityKindDeal)
		if deals, err = listDeals(ctx, call.Workspace); err != nil {
			return crm.SearchResponse{}, err
		}
	}

	res := crm.FilterSearchMatches(query, accounts, contacts, deals, limit)
	if len(allowedKinds) > 0 {
		acts, err := crm.SearchActivities(ctx, ws, query, allowedKinds, limit)
		if err != nil {
			return crm.SearchResponse{}, err
		}
		res.Activities = acts
	}
	return res, nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func checkAllowed(ctx context.Context, call addon.Call, resource, name, verb string) (bool, error) {
	return call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    crmv1alpha1.GroupName,
		Version:  crmv1alpha1.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
}

func allowCRMReader(ctx context.Context, call addon.Call) error {
	canDeals, err := checkAllowed(ctx, call, dealsResource.Resource, "", "list")
	if err != nil {
		return fmt.Errorf("checking whether you may list deals failed: %w", err)
	}
	if canDeals {
		return nil
	}
	canAccts, err := checkAllowed(ctx, call, accountsResource.Resource, "", "list")
	if err != nil {
		return fmt.Errorf("checking whether you may list accounts failed: %w", err)
	}
	if canAccts {
		return nil
	}
	return errors.New("you may not list deals or accounts in this workspace")
}

func allowResource(ctx context.Context, call addon.Call, resource, name, verb string) error {
	allowed, err := checkAllowed(ctx, call, resource, name, verb)
	if err != nil {
		return fmt.Errorf("checking whether you may %s %s failed: %w", verb, resource, err)
	}
	if !allowed {
		if name != "" {
			return fmt.Errorf("you may not %s %s %q in this workspace", verb, resource, name)
		}
		return fmt.Errorf("you may not %s %s in this workspace", verb, resource)
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "CRM backend call failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
