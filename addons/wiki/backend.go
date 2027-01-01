/*
Copyright 2026 The Railgrid Contrib Authors.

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
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	wikiv1alpha1 "github.com/railgrid/addon-samples/addons/wiki/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/wiki/wiki"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, probeIntegrations(r.Context(), call))
			},
		},
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := mayAccessSpaces(r.Context(), call, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				pages, err := listDocPages(r.Context(), call)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				spaces, err := listSpaces(r.Context(), call)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				wsStats, err := wiki.GetWorkspaceStats(r.Context(), db.Workspace(call.Cluster), 12)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}

				var publishedCount, draftCount, archivedCount int
				pinned := make([]map[string]any, 0)
				spaceCounts := map[string]struct {
					pages     int
					published int
					views     int64
				}{}
				for _, p := range pages {
					state := p.Spec.State
					if state == "" {
						state = wikiv1alpha1.PageStateDraft
					}
					sc := spaceCounts[p.Spec.SpaceRef]
					sc.pages++
					sc.views += wsStats.ViewsByPageUID[string(p.UID)]
					switch state {
					case wikiv1alpha1.PageStatePublished:
						publishedCount++
						sc.published++
					case wikiv1alpha1.PageStateArchived:
						archivedCount++
					default:
						draftCount++
					}
					spaceCounts[p.Spec.SpaceRef] = sc
					if p.Spec.Pinned {
						pinned = append(pinned, map[string]any{
							"name":           p.Name,
							"title":          p.Spec.Title,
							"spaceRef":       p.Spec.SpaceRef,
							"summary":        p.Spec.Summary,
							"state":          state,
							"viewCount":      wsStats.ViewsByPageUID[string(p.UID)],
							"currentVersion": p.Status.CurrentVersion,
							"readingMinutes": wiki.EstimateReadingMinutes(p.Spec.BodyMarkdown),
						})
					}
				}
				sort.Slice(pinned, func(i, j int) bool {
					return pinned[i]["title"].(string) < pinned[j]["title"].(string)
				})

				spacesSummary := make([]map[string]any, 0, len(spaces))
				for _, s := range spaces {
					sc := spaceCounts[s.Name]
					spacesSummary = append(spacesSummary, map[string]any{
						"name":           s.Name,
						"displayName":    s.Spec.DisplayName,
						"description":    s.Spec.Description,
						"owner":          s.Spec.Owner,
						"visibility":     s.Spec.Visibility,
						"tags":           s.Spec.Tags,
						"pageCount":      sc.pages,
						"publishedCount": sc.published,
						"totalViews":     sc.views,
					})
				}
				sort.Slice(spacesSummary, func(i, j int) bool {
					return spacesSummary[i]["displayName"].(string) < spacesSummary[j]["displayName"].(string)
				})

				addon.Result(w, map[string]any{
					"totalPages":     len(pages),
					"publishedPages": publishedCount,
					"draftPages":     draftCount,
					"archivedPages":  archivedCount,
					"totalSpaces":    len(spaces),
					"totalRevisions": wsStats.TotalRevisions,
					"totalViews":     wsStats.TotalViews,
					"spaces":         spacesSummary,
					"recentEdits":    wsStats.RecentRevisions,
					"pinnedPages":    pinned,
				})
			},
		},
		{
			Name: "search",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				query := q.Get("q")
				space := q.Get("space")
				limit, _ := strconv.Atoi(q.Get("limit"))
				if limit <= 0 || limit > 100 {
					limit = 25
				}
				hits, err := wiki.SearchPages(r.Context(), db.Workspace(call.Cluster), query, space, limit)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{
					"query": query,
					"space": space,
					"count": len(hits),
					"hits":  hits,
				})
			},
		},
		{
			Name: "revisions",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				q := r.URL.Query()
				pageName := q.Get("page")
				if pageName == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "page query parameter is required")
					return
				}
				if err := mayAccessDocPages(r.Context(), call, pageName, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				page, err := getDocPage(r.Context(), call, pageName)
				if err != nil {
					if apierrors.IsNotFound(err) {
						addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("page %q not found", pageName))
						return
					}
					handleDomainError(w, r, err)
					return
				}
				limit, _ := strconv.Atoi(q.Get("limit"))
				ws := db.Workspace(call.Cluster)
				revs, err := wiki.ListRevisions(r.Context(), ws, string(page.UID), limit)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				resp := map[string]any{
					"page":      page.Name,
					"pageUID":   string(page.UID),
					"revisions": revs,
				}
				if vAStr, vBStr := q.Get("versionA"), q.Get("versionB"); vAStr != "" && vBStr != "" {
					vA, errA := strconv.Atoi(vAStr)
					vB, errB := strconv.Atoi(vBStr)
					if errA != nil || errB != nil || vA <= 0 || vB <= 0 {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "versionA and versionB must be positive integers")
						return
					}
					revA, err := wiki.GetRevision(r.Context(), ws, string(page.UID), vA)
					if errors.Is(err, wiki.ErrNotFound) {
						addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
						return
					}
					if err != nil {
						databaseFailed(w, r, err)
						return
					}
					revB, err := wiki.GetRevision(r.Context(), ws, string(page.UID), vB)
					if errors.Is(err, wiki.ErrNotFound) {
						addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
						return
					}
					if err != nil {
						databaseFailed(w, r, err)
						return
					}
					resp["diff"] = wiki.DiffLines(vA, vB, revA.BodyMarkdown, revB.BodyMarkdown)
				}
				addon.Result(w, resp)
			},
		},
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

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The wiki database failed a request")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

func handleDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		status := vcErr.Status
		if status >= 400 && status < 500 {
			code := vcErr.Code
			if code == "" {
				code = http.StatusText(status)
			}
			addon.Fail(w, status, code, vcErr.Message)
			return
		}
		addon.Fail(w, http.StatusBadGateway, "UpstreamError", vcErr.Error())
		return
	}
	switch {
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	default:
		klog.FromContext(r.Context()).Error(err, "Wiki request failed")
		addon.Fail(w, http.StatusBadGateway, "UpstreamError", err.Error())
	}
}
