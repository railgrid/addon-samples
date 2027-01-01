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
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/go-links/golinks"
)

// endpoints are the read-only GET backend routes of the go-links add-on:
//
//	GET .../overview                   KPIs, pinned shortcuts, top links, collections, 14d trend
//	GET .../resolve?slug=<slug>        instant lookup (404 missing, 410 archived/expired)
//	GET .../analytics?link=&days=14    per-link or workspace-wide click analytics
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyMethod(w, r, call, http.MethodGet) {
					return
				}
				if err := mayReadShortLinks(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := mayReadCollections(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				links, err := listShortLinks(r.Context(), call)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				collections, err := listLinkCollections(r.Context(), call)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				ws := db.Workspace(call.Cluster)
				now := time.Now().UTC()
				totalClicks, clicks7d, uniqueActors, err := golinks.GetWorkspaceTotals(r.Context(), ws, now)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				statsByLink, err := golinks.GetWorkspaceStatsByLink(r.Context(), ws)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				analytics, err := golinks.GetAnalytics(r.Context(), ws, "", "", golinks.DefaultAnalyticsDays, now)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}

				type linkSummary struct {
					Name          string     `json:"name"`
					Slug          string     `json:"slug"`
					Title         string     `json:"title,omitempty"`
					TargetURL     string     `json:"targetURL"`
					CollectionRef string     `json:"collectionRef,omitempty"`
					Owner         string     `json:"owner,omitempty"`
					Pinned        bool       `json:"pinned"`
					Archived      bool       `json:"archived"`
					Expired       bool       `json:"expired"`
					Status        string     `json:"status"`
					ClickCount    int64      `json:"clickCount"`
					UniqueActors  int64      `json:"uniqueActors"`
					LastClickedAt *time.Time `json:"lastClickedAt,omitempty"`
				}
				type collectionSummary struct {
					Name        string   `json:"name"`
					DisplayName string   `json:"displayName"`
					Description string   `json:"description,omitempty"`
					Owner       string   `json:"owner,omitempty"`
					Icon        string   `json:"icon,omitempty"`
					Tags        []string `json:"tags,omitempty"`
					LinkCount   int      `json:"linkCount"`
					ActiveCount int      `json:"activeCount"`
					TotalClicks int64    `json:"totalClicks"`
				}

				colStats := map[string]*collectionSummary{}
				for _, c := range collections {
					colStats[c.Name] = &collectionSummary{
						Name:        c.Name,
						DisplayName: c.Spec.DisplayName,
						Description: c.Spec.Description,
						Owner:       c.Spec.Owner,
						Icon:        c.Spec.Icon,
						Tags:        c.Spec.Tags,
					}
				}

				var activeLinks, archivedLinks, expiredLinks int
				pinned := []linkSummary{}
				allSummaries := make([]linkSummary, 0, len(links))
				for i := range links {
					l := &links[i]
					state, expired := linkState(l, now)
					switch state {
					case "active":
						activeLinks++
					case "archived":
						archivedLinks++
					case "expired":
						expiredLinks++
					}
					st := statsByLink[string(l.UID)]
					s := linkSummary{
						Name:          l.Name,
						Slug:          l.Spec.Slug,
						Title:         l.Spec.Title,
						TargetURL:     l.Spec.TargetURL,
						CollectionRef: l.Spec.CollectionRef,
						Owner:         l.Spec.Owner,
						Pinned:        l.Spec.Pinned,
						Archived:      l.Spec.Archived,
						Expired:       expired,
						Status:        state,
						ClickCount:    st.ClickCount,
						UniqueActors:  st.UniqueActors,
						LastClickedAt: st.LastClickedAt,
					}
					allSummaries = append(allSummaries, s)
					if l.Spec.Pinned && state == "active" {
						pinned = append(pinned, s)
					}
					if cs, ok := colStats[l.Spec.CollectionRef]; ok {
						cs.LinkCount++
						if state == "active" {
							cs.ActiveCount++
						}
						cs.TotalClicks += st.ClickCount
					}
				}

				sort.Slice(allSummaries, func(i, j int) bool {
					if allSummaries[i].ClickCount != allSummaries[j].ClickCount {
						return allSummaries[i].ClickCount > allSummaries[j].ClickCount
					}
					return allSummaries[i].Slug < allSummaries[j].Slug
				})
				topLinks := allSummaries
				if len(topLinks) > 10 {
					topLinks = topLinks[:10]
				}
				sort.Slice(pinned, func(i, j int) bool {
					return pinned[i].Slug < pinned[j].Slug
				})

				colList := make([]collectionSummary, 0, len(colStats))
				for _, cs := range colStats {
					colList = append(colList, *cs)
				}
				sort.Slice(colList, func(i, j int) bool {
					return colList[i].DisplayName < colList[j].DisplayName
				})

				addon.Result(w, map[string]any{
					"totalLinks":    len(links),
					"activeLinks":   activeLinks,
					"archivedLinks": archivedLinks,
					"expiredLinks":  expiredLinks,
					"totalClicks":   totalClicks,
					"clicksLast7d":  clicks7d,
					"uniqueActors":  uniqueActors,
					"pinnedLinks":   pinned,
					"topLinks":      topLinks,
					"collections":   colList,
					"dailySeries":   analytics.DailySeries,
					"recentClicks":  analytics.RecentClicks,
				})
			},
		},
		{
			Name: "resolve",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyMethod(w, r, call, http.MethodGet) {
					return
				}
				if err := mayReadShortLinks(r.Context(), call, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				rawSlug := r.URL.Query().Get("slug")
				slug, err := golinks.NormalizeSlug(rawSlug)
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				links, err := listShortLinks(r.Context(), call)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				link := findShortLinkBySlug(links, slug)
				if link == nil {
					addon.Fail(w, http.StatusNotFound, "NotFound", "no short link exists for go/"+slug)
					return
				}
				now := time.Now().UTC()
				state, expired := linkState(link, now)
				if state == "archived" {
					addon.Fail(w, http.StatusGone, "LinkArchived", "go/"+slug+" is archived and no longer resolves")
					return
				}
				if state == "expired" {
					addon.Fail(w, http.StatusGone, "LinkExpired", "go/"+slug+" has expired and no longer resolves")
					return
				}
				targetURL, err := golinks.ValidateTargetURL(link.Spec.TargetURL)
				if err != nil {
					addon.Fail(w, http.StatusUnprocessableEntity, "UnsafeTargetURL", err.Error())
					return
				}
				stats, err := golinks.GetLinkStats(r.Context(), db.Workspace(call.Cluster), string(link.UID))
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{
					"name":          link.Name,
					"slug":          slug,
					"targetURL":     targetURL,
					"title":         link.Spec.Title,
					"description":   link.Spec.Description,
					"collectionRef": link.Spec.CollectionRef,
					"owner":         link.Spec.Owner,
					"tags":          link.Spec.Tags,
					"pinned":        link.Spec.Pinned,
					"archived":      link.Spec.Archived,
					"expired":       expired,
					"expiresAt":     link.Spec.ExpiresAt,
					"status":        state,
					"safe":          true,
					"clickCount":    stats.ClickCount,
					"uniqueActors":  stats.UniqueActors,
					"lastClickedAt": stats.LastClickedAt,
				})
			},
		},
		{
			Name: "analytics",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyMethod(w, r, call, http.MethodGet) {
					return
				}
				linkName := r.URL.Query().Get("link")
				if err := mayReadShortLinks(r.Context(), call, linkName); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				days := golinks.DefaultAnalyticsDays
				if rawDays := r.URL.Query().Get("days"); rawDays != "" {
					parsed, err := strconv.Atoi(rawDays)
					if err != nil || parsed <= 0 || parsed > golinks.MaxAnalyticsDays {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "days must be an integer between 1 and 90")
						return
					}
					days = parsed
				}
				var linkUID string
				if linkName != "" {
					link, _, err := getShortLink(r.Context(), call, linkName)
					if err != nil {
						handleKubeError(w, err)
						return
					}
					linkUID = string(link.UID)
				}
				analytics, err := golinks.GetAnalytics(r.Context(), db.Workspace(call.Cluster), linkUID, linkName, days, time.Now().UTC())
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, analytics)
			},
		},
	}
}
