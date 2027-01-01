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
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"

	changelogv1alpha1 "github.com/railgrid/addon-samples/addons/changelog/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/changelog/changelog"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, "", "list"); err != nil {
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
				if err := mayAccess(r.Context(), call, releaseNotesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := mayAccess(r.Context(), call, productAreasGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildOverview(r.Context(), db, call)
				if err != nil {
					handleBackendError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "feed",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				state := strings.ToLower(strings.TrimSpace(q.Get("state")))
				if state == "" {
					state = "published"
				}
				limit, _ := strconv.Atoi(q.Get("limit"))
				if limit <= 0 || limit > 200 {
					limit = 100
				}
				filter := feedFilter{
					State:    state,
					Category: strings.ToLower(strings.TrimSpace(q.Get("category"))),
					Area:     strings.TrimSpace(q.Get("area")),
					Audience: strings.ToLower(strings.TrimSpace(q.Get("audience"))),
					Query:    strings.ToLower(strings.TrimSpace(q.Get("q"))),
					Limit:    limit,
				}
				out, items, err := buildFeed(r.Context(), db, call, filter)
				if err != nil {
					handleBackendError(w, r, err)
					return
				}
				switch strings.ToLower(strings.TrimSpace(q.Get("format"))) {
				case "rss":
					writeRSS(w, call.Cluster, items)
				case "atom":
					writeAtom(w, call.Cluster, items)
				default:
					addon.Result(w, out)
				}
			},
		},
		{
			Name: "engagement",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := mayAccess(r.Context(), call, productAreasGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				days, _ := strconv.Atoi(q.Get("days"))
				if days <= 0 {
					days = 14
				}
				if days > 90 {
					days = 90
				}
				limit, _ := strconv.Atoi(q.Get("limit"))
				if limit <= 0 {
					limit = 10
				}
				if limit > 50 {
					limit = 50
				}
				out, err := buildEngagement(r.Context(), db, call, days, limit, strings.TrimSpace(q.Get("area")))
				if err != nil {
					handleBackendError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
	}
}

func handleBackendError(w http.ResponseWriter, r *http.Request, err error) {
	if apierrors.IsNotFound(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsUnauthorized(err) ||
		apierrors.IsConflict(err) ||
		apierrors.IsInvalid(err) ||
		apierrors.IsBadRequest(err) ||
		apierrors.IsMethodNotSupported(err) {
		writeActionError(w, r, err)
		return
	}
	databaseFailed(w, r, err)
}

var checkResourceAccess = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func mayAccess(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("asking whether you may %s %s failed: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		if name != "" {
			return fmt.Errorf("you may not %s %s %q in this workspace", verb, gvr.Resource, name)
		}
		return errors.New("you may not " + verb + " " + gvr.Resource + " in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "Backend request failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

type feedFilter struct {
	State    string
	Category string
	Area     string
	Audience string
	Query    string
	Limit    int
}

type feedEntry struct {
	Name            string                      `json:"name"`
	UID             string                      `json:"uid"`
	Title           string                      `json:"title"`
	Summary         string                      `json:"summary"`
	BodyMarkdown    string                      `json:"bodyMarkdown"`
	Category        string                      `json:"category"`
	Version         string                      `json:"version"`
	ProductAreaRef  string                      `json:"productAreaRef"`
	AreaDisplayName string                      `json:"areaDisplayName"`
	AreaColorToken  string                      `json:"areaColorToken"`
	Author          string                      `json:"author"`
	State           string                      `json:"state"`
	PublishedAt     string                      `json:"publishedAt"`
	Pinned          bool                        `json:"pinned"`
	Audience        string                      `json:"audience"`
	Tags            []string                    `json:"tags"`
	ViewCount       int64                       `json:"viewCount"`
	ReactionCount   int64                       `json:"reactionCount"`
	Reactions       []changelog.ReactionSummary `json:"reactions"`
	publishedTime   time.Time
}

func buildOverview(ctx context.Context, db *database.DB, call addon.Call) (map[string]any, error) {
	ws := db.Workspace(call.Cluster)
	releases, err := listReleaseNotes(ctx, call)
	if err != nil {
		return nil, err
	}
	areas, err := listProductAreas(ctx, call)
	if err != nil {
		return nil, err
	}
	viewsByUID, totalViews, err := changelog.CountViewsForWorkspace(ctx, ws)
	if err != nil {
		return nil, err
	}
	_, reactionTotals, totalReactions, emojiTotals, err := changelog.ListReactionsForWorkspace(ctx, ws, callerIdentity(call))
	if err != nil {
		return nil, err
	}
	uniqueSubscribers, wildcardSubscribers, subsByArea, err := changelog.CountSubscribersByArea(ctx, ws)
	if err != nil {
		return nil, err
	}

	var published, drafts, archived int64
	categoryCounts := map[string]int64{
		"new": 0, "improvement": 0, "fix": 0, "security": 0, "breaking": 0,
	}
	releasesByArea := map[string]int64{}
	publishedByArea := map[string]int64{}
	for i := range releases {
		rn := &releases[i]
		if !rn.DeletionTimestamp.IsZero() {
			continue
		}
		switch rn.Spec.State {
		case changelogv1alpha1.StatePublished:
			published++
		case changelogv1alpha1.StateArchived:
			archived++
		default:
			drafts++
		}
		cat := string(rn.Spec.Category)
		if cat == "" {
			cat = "new"
		}
		categoryCounts[cat]++
		if rn.Spec.ProductAreaRef != "" {
			releasesByArea[rn.Spec.ProductAreaRef]++
			if rn.Spec.State == changelogv1alpha1.StatePublished {
				publishedByArea[rn.Spec.ProductAreaRef]++
			}
		}
	}

	areaSummaries := make([]map[string]any, 0, len(areas))
	for i := range areas {
		a := &areas[i]
		if !a.DeletionTimestamp.IsZero() {
			continue
		}
		color := string(a.Spec.ColorToken)
		if color == "" {
			color = "accent"
		}
		areaSummaries = append(areaSummaries, map[string]any{
			"name":            a.Name,
			"displayName":     a.Spec.DisplayName,
			"description":     a.Spec.Description,
			"owner":           a.Spec.Owner,
			"colorToken":      color,
			"tags":            a.Spec.Tags,
			"releaseCount":    releasesByArea[a.Name],
			"publishedCount":  publishedByArea[a.Name],
			"subscriberCount": subsByArea[a.Name] + wildcardSubscribers,
		})
	}
	sort.Slice(areaSummaries, func(i, j int) bool {
		return areaSummaries[i]["displayName"].(string) < areaSummaries[j]["displayName"].(string)
	})

	_ = viewsByUID
	_ = reactionTotals

	return map[string]any{
		"totalReleases":       published + drafts + archived,
		"publishedReleases":   published,
		"draftReleases":       drafts,
		"archivedReleases":    archived,
		"totalViews":          totalViews,
		"totalReactions":      totalReactions,
		"activeSubscribers":   uniqueSubscribers,
		"wildcardSubscribers": wildcardSubscribers,
		"engagementRate":      changelog.EngagementRate(totalViews, totalReactions),
		"categoryCounts":      categoryCounts,
		"reactionTotals":      emojiTotals,
		"areas":               areaSummaries,
	}, nil
}

func buildFeed(ctx context.Context, db *database.DB, call addon.Call, f feedFilter) (map[string]any, []feedEntry, error) {
	ws := db.Workspace(call.Cluster)
	releases, err := listReleaseNotes(ctx, call)
	if err != nil {
		return nil, nil, err
	}
	areaMap := map[string]changelogv1alpha1.ProductArea{}
	if mayAccess(ctx, call, productAreasGVR, "", "list") == nil {
		if areas, aErr := listProductAreas(ctx, call); aErr == nil {
			for _, a := range areas {
				areaMap[a.Name] = a
			}
		}
	}

	viewsByUID, _, err := changelog.CountViewsForWorkspace(ctx, ws)
	if err != nil {
		return nil, nil, err
	}
	reactionsByUID, reactionTotals, _, _, err := changelog.ListReactionsForWorkspace(ctx, ws, callerIdentity(call))
	if err != nil {
		return nil, nil, err
	}

	entries := make([]feedEntry, 0, len(releases))
	for i := range releases {
		rn := &releases[i]
		if !rn.DeletionTimestamp.IsZero() {
			continue
		}
		state := string(rn.Spec.State)
		if state == "" {
			state = "draft"
		}
		if f.State != "all" && state != f.State {
			continue
		}
		cat := string(rn.Spec.Category)
		if cat == "" {
			cat = "new"
		}
		if f.Category != "" && f.Category != "all" && cat != f.Category {
			continue
		}
		if f.Area != "" && f.Area != "all" && rn.Spec.ProductAreaRef != f.Area {
			continue
		}
		aud := string(rn.Spec.Audience)
		if aud == "" {
			aud = "public"
		}
		if f.Audience != "" && f.Audience != "all" && aud != f.Audience {
			continue
		}
		if f.Query != "" {
			hay := strings.ToLower(rn.Name + " " + rn.Spec.Title + " " + rn.Spec.Summary + " " + rn.Spec.Version + " " + rn.Spec.Author + " " + strings.Join(rn.Spec.Tags, " "))
			if !strings.Contains(hay, f.Query) {
				continue
			}
		}

		pub := rn.CreationTimestamp.UTC()
		if rn.Spec.PublishedAt != nil && !rn.Spec.PublishedAt.IsZero() {
			pub = rn.Spec.PublishedAt.UTC()
		}
		areaName := rn.Spec.ProductAreaRef
		areaColor := "accent"
		if a, ok := areaMap[rn.Spec.ProductAreaRef]; ok {
			areaName = a.Spec.DisplayName
			if a.Spec.ColorToken != "" {
				areaColor = string(a.Spec.ColorToken)
			}
		}
		rx := reactionsByUID[string(rn.UID)]
		if rx == nil {
			rx = emptyReactionSlice()
		}
		tags := rn.Spec.Tags
		if tags == nil {
			tags = []string{}
		}
		entries = append(entries, feedEntry{
			Name:            rn.Name,
			UID:             string(rn.UID),
			Title:           rn.Spec.Title,
			Summary:         rn.Spec.Summary,
			BodyMarkdown:    rn.Spec.BodyMarkdown,
			Category:        cat,
			Version:         rn.Spec.Version,
			ProductAreaRef:  rn.Spec.ProductAreaRef,
			AreaDisplayName: areaName,
			AreaColorToken:  areaColor,
			Author:          rn.Spec.Author,
			State:           state,
			PublishedAt:     pub.Format(time.RFC3339),
			Pinned:          rn.Spec.Pinned,
			Audience:        aud,
			Tags:            tags,
			ViewCount:       viewsByUID[string(rn.UID)],
			ReactionCount:   reactionTotals[string(rn.UID)],
			Reactions:       rx,
			publishedTime:   pub,
		})
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Pinned != entries[j].Pinned {
			return entries[i].Pinned
		}
		return entries[i].publishedTime.After(entries[j].publishedTime)
	})
	if f.Limit > 0 && len(entries) > f.Limit {
		entries = entries[:f.Limit]
	}

	groupItems := make([]changelog.FeedGroupItem, len(entries))
	for i, e := range entries {
		groupItems[i] = changelog.FeedGroupItem{Name: e.Name, PublishedAt: e.publishedTime, Pinned: e.Pinned}
	}
	groups := changelog.GroupByMonth(groupItems)

	return map[string]any{
		"items":  entries,
		"groups": groups,
		"total":  len(entries),
	}, entries, nil
}

func buildEngagement(ctx context.Context, db *database.DB, call addon.Call, days, limit int, areaFilter string) (map[string]any, error) {
	ws := db.Workspace(call.Cluster)
	releases, err := listReleaseNotes(ctx, call)
	if err != nil {
		return nil, err
	}
	series, err := changelog.DailySeries(ctx, ws, time.Now().UTC(), days)
	if err != nil {
		return nil, err
	}
	top, err := changelog.TopReleases(ctx, ws, callerIdentity(call), limit)
	if err != nil {
		return nil, err
	}
	// Enrich top releases with title/version/state/area when present in cluster.
	releaseByUID := map[string]changelogv1alpha1.ReleaseNote{}
	for _, rn := range releases {
		releaseByUID[string(rn.UID)] = rn
	}
	enrichedTop := make([]map[string]any, 0, len(top))
	for _, item := range top {
		rn, ok := releaseByUID[item.ReleaseUID]
		if areaFilter != "" && areaFilter != "all" && ok && rn.Spec.ProductAreaRef != areaFilter {
			continue
		}
		title := item.ReleaseName
		version := ""
		area := ""
		state := "published"
		category := "new"
		if ok {
			title = rn.Spec.Title
			version = rn.Spec.Version
			area = rn.Spec.ProductAreaRef
			state = string(rn.Spec.State)
			category = string(rn.Spec.Category)
		}
		enrichedTop = append(enrichedTop, map[string]any{
			"releaseUid":     item.ReleaseUID,
			"releaseName":    item.ReleaseName,
			"title":          title,
			"version":        version,
			"productAreaRef": area,
			"state":          state,
			"category":       category,
			"viewCount":      item.ViewCount,
			"reactionCount":  item.ReactionCount,
			"engagementRate": item.EngagementRate,
			"reactions":      item.Reactions,
		})
	}

	subs, err := changelog.ListSubscribers(ctx, ws, areaFilter, false)
	if err != nil {
		return nil, err
	}
	_, totalViews, err := changelog.CountViewsForWorkspace(ctx, ws)
	if err != nil {
		return nil, err
	}
	_, _, totalReactions, emojiTotals, err := changelog.ListReactionsForWorkspace(ctx, ws, callerIdentity(call))
	if err != nil {
		return nil, err
	}
	uniqueActive, wildcardActive, byArea, err := changelog.CountSubscribersByArea(ctx, ws)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"days":                days,
		"dailySeries":         series,
		"topReleases":         enrichedTop,
		"subscribers":         subs,
		"subscriberCount":     uniqueActive,
		"wildcardSubscribers": wildcardActive,
		"subscribersByArea":   byArea,
		"totalViews":          totalViews,
		"totalReactions":      totalReactions,
		"avgEngagementRate":   changelog.EngagementRate(totalViews, totalReactions),
		"reactionTotals":      emojiTotals,
	}, nil
}

func emptyReactionSlice() []changelog.ReactionSummary {
	out := make([]changelog.ReactionSummary, 0, len(changelog.AllowedEmojis))
	for _, e := range changelog.AllowedEmojis {
		out = append(out, changelog.ReactionSummary{Emoji: e})
	}
	return out
}

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Description string    `xml:"description"`
	Link        string    `xml:"link"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Category    string `xml:"category,omitempty"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
}

func writeRSS(w http.ResponseWriter, cluster string, items []feedEntry) {
	rssItems := make([]rssItem, 0, len(items))
	for _, it := range items {
		desc := it.Summary
		if desc == "" {
			desc = it.BodyMarkdown
		}
		rssItems = append(rssItems, rssItem{
			Title:       strings.TrimSpace(it.Version + " " + it.Title),
			Description: desc,
			Category:    it.Category,
			GUID:        it.UID,
			PubDate:     it.publishedTime.UTC().Format(time.RFC1123Z),
		})
	}
	doc := rssFeed{
		Version: "2.0",
		Channel: rssChannel{
			Title:       "Changelog — " + cluster,
			Description: "Product release notes and announcements.",
			Link:        "/clusters/" + cluster + "/apis/" + changelogv1alpha1.GroupName + "/" + changelogv1alpha1.Version + "/feed",
			Items:       rssItems,
		},
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(doc)
}

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	Xmlns   string      `xml:"xmlns,attr"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title   string `xml:"title"`
	ID      string `xml:"id"`
	Updated string `xml:"updated"`
	Summary string `xml:"summary"`
}

func writeAtom(w http.ResponseWriter, cluster string, items []feedEntry) {
	updated := time.Now().UTC().Format(time.RFC3339)
	entries := make([]atomEntry, 0, len(items))
	for i, it := range items {
		if i == 0 {
			updated = it.publishedTime.UTC().Format(time.RFC3339)
		}
		sum := it.Summary
		if sum == "" {
			sum = it.BodyMarkdown
		}
		entries = append(entries, atomEntry{
			Title:   strings.TrimSpace(it.Version + " " + it.Title),
			ID:      "urn:uuid:" + it.UID,
			Updated: it.publishedTime.UTC().Format(time.RFC3339),
			Summary: sum,
		})
	}
	doc := atomFeed{
		Xmlns:   "http://www.w3.org/2005/Atom",
		Title:   "Changelog — " + cluster,
		ID:      "urn:railgrid:changelog:" + cluster,
		Updated: updated,
		Entries: entries,
	}
	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(doc)
}
