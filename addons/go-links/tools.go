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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	golinksv1alpha1 "github.com/railgrid/addon-samples/addons/go-links/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/go-links/golinks"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_go_links",
			Description: "List short go-links in this workspace, optionally filtered by collection, search query, or archive status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"collection":      map[string]any{"type": "string", "description": "Filter by collectionRef name."},
					"query":           map[string]any{"type": "string", "description": "Case-insensitive search across slug, title, target URL, and tags."},
					"includeArchived": map[string]any{"type": "boolean", "description": "Include archived links when true."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayReadShortLinks(ctx, call, ""); err != nil {
					return nil, err
				}
				var in struct {
					Collection      string `json:"collection"`
					Query           string `json:"query"`
					IncludeArchived bool   `json:"includeArchived"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				links, err := listShortLinks(ctx, call)
				if err != nil {
					return nil, err
				}
				statsByLink, err := golinks.GetWorkspaceStatsByLink(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, err
				}
				q := strings.ToLower(strings.TrimSpace(in.Query))
				col := strings.TrimSpace(in.Collection)
				now := time.Now().UTC()
				items := []map[string]any{}
				for i := range links {
					l := &links[i]
					if !in.IncludeArchived && l.Spec.Archived {
						continue
					}
					if col != "" && l.Spec.CollectionRef != col {
						continue
					}
					if q != "" {
						hay := strings.ToLower(strings.Join(append([]string{l.Name, l.Spec.Slug, l.Spec.Title, l.Spec.TargetURL, l.Spec.Description}, l.Spec.Tags...), " "))
						if !strings.Contains(hay, q) {
							continue
						}
					}
					state, expired := linkState(l, now)
					st := statsByLink[string(l.UID)]
					items = append(items, map[string]any{
						"name":          l.Name,
						"slug":          l.Spec.Slug,
						"targetURL":     l.Spec.TargetURL,
						"title":         l.Spec.Title,
						"collectionRef": l.Spec.CollectionRef,
						"owner":         l.Spec.Owner,
						"pinned":        l.Spec.Pinned,
						"archived":      l.Spec.Archived,
						"expired":       expired,
						"status":        state,
						"clickCount":    st.ClickCount,
						"uniqueActors":  st.UniqueActors,
					})
				}
				return map[string]any{"links": items, "count": len(items)}, nil
			},
		},
		{
			Name:        "resolve_go_link",
			Description: "Resolve a go/<slug> shortcut to its validated target URL and status metadata.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"slug": map[string]any{"type": "string", "description": "The slug to resolve (with or without leading go/)."},
				},
				"required":             []string{"slug"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayReadShortLinks(ctx, call, ""); err != nil {
					return nil, err
				}
				var in struct {
					Slug string `json:"slug"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				slug, err := golinks.NormalizeSlug(in.Slug)
				if err != nil {
					return nil, err
				}
				links, err := listShortLinks(ctx, call)
				if err != nil {
					return nil, err
				}
				link := findShortLinkBySlug(links, slug)
				if link == nil {
					return nil, fmt.Errorf("no short link found for go/%s", slug)
				}
				state, expired := linkState(link, time.Now().UTC())
				if state == "archived" {
					return nil, fmt.Errorf("go/%s is archived and no longer resolves", slug)
				}
				if state == "expired" {
					return nil, fmt.Errorf("go/%s has expired and no longer resolves", slug)
				}
				targetURL, err := golinks.ValidateTargetURL(link.Spec.TargetURL)
				if err != nil {
					return nil, err
				}
				stats, err := golinks.GetLinkStats(ctx, db.Workspace(call.Cluster), string(link.UID))
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"name":          link.Name,
					"slug":          slug,
					"targetURL":     targetURL,
					"title":         link.Spec.Title,
					"collectionRef": link.Spec.CollectionRef,
					"status":        state,
					"expired":       expired,
					"clickCount":    stats.ClickCount,
					"uniqueActors":  stats.UniqueActors,
				}, nil
			},
		},
		{
			Name:        "create_go_link",
			Description: "Create a new ShortLink (go/<slug>) pointing to a validated http:// or https:// URL.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"slug":          map[string]any{"type": "string", "description": "Lowercase slug token (e.g. handbook, runbook)."},
					"targetURL":     map[string]any{"type": "string", "description": "Destination URL (http:// or https:// only)."},
					"title":         map[string]any{"type": "string", "description": "Human-readable title."},
					"description":   map[string]any{"type": "string", "description": "Optional description."},
					"collectionRef": map[string]any{"type": "string", "description": "Optional LinkCollection object name."},
					"owner":         map[string]any{"type": "string", "description": "Optional owner name or team."},
					"tags":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"expiresAt":     map[string]any{"type": "string", "description": "Optional RFC 3339 expiration timestamp."},
					"pinned":        map[string]any{"type": "boolean", "description": "Pin to workspace shortcuts strip."},
				},
				"required":             []string{"slug", "targetURL"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayAccess(ctx, call, shortLinksGVR, "create", ""); err != nil {
					return nil, err
				}
				var in struct {
					Slug          string   `json:"slug"`
					TargetURL     string   `json:"targetURL"`
					Title         string   `json:"title"`
					Description   string   `json:"description"`
					CollectionRef string   `json:"collectionRef"`
					Owner         string   `json:"owner"`
					Tags          []string `json:"tags"`
					ExpiresAt     string   `json:"expiresAt"`
					Pinned        bool     `json:"pinned"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				slug, err := golinks.NormalizeSlug(in.Slug)
				if err != nil {
					return nil, err
				}
				targetURL, err := golinks.ValidateTargetURL(in.TargetURL)
				if err != nil {
					return nil, err
				}
				existing, err := listShortLinks(ctx, call)
				if err != nil {
					return nil, err
				}
				if ok, conflict := golinks.IsSlugUnique(existing, slug, ""); !ok {
					return nil, fmt.Errorf("slug go/%s is already used by link %q", slug, conflict)
				}
				owner := strings.TrimSpace(in.Owner)
				if owner == "" {
					owner = callerActor(call, "")
				}
				spec := map[string]any{
					"slug":      slug,
					"targetURL": targetURL,
					"pinned":    in.Pinned,
				}
				if strings.TrimSpace(in.Title) != "" {
					spec["title"] = strings.TrimSpace(in.Title)
				}
				if strings.TrimSpace(in.Description) != "" {
					spec["description"] = strings.TrimSpace(in.Description)
				}
				if strings.TrimSpace(in.CollectionRef) != "" {
					spec["collectionRef"] = strings.TrimSpace(in.CollectionRef)
				}
				if owner != "" {
					spec["owner"] = owner
				}
				if len(in.Tags) > 0 {
					spec["tags"] = in.Tags
				}
				if strings.TrimSpace(in.ExpiresAt) != "" {
					spec["expiresAt"] = strings.TrimSpace(in.ExpiresAt)
				}
				obj := &unstructured.Unstructured{
					Object: map[string]any{
						"apiVersion": golinksv1alpha1.GroupName + "/" + golinksv1alpha1.Version,
						"kind":       "ShortLink",
						"metadata": map[string]any{
							"name": slug,
						},
						"spec": spec,
					},
				}
				created, err := call.Workspace.Resource(shortLinksGVR).Create(ctx, obj, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"name":      created.GetName(),
					"slug":      slug,
					"targetURL": targetURL,
					"title":     in.Title,
				}, nil
			},
		},
		{
			Name:        "record_go_link_click",
			Description: "Record a click event on an active short go-link by object name or slug.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "description": "ShortLink object name."},
					"slug":     map[string]any{"type": "string", "description": "Alternative lookup by slug."},
					"referrer": map[string]any{"type": "string", "description": "Optional referrer host or URL."},
					"actor":    map[string]any{"type": "string", "description": "Optional actor identifier."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name     string `json:"name"`
					Slug     string `json:"slug"`
					Referrer string `json:"referrer"`
					Actor    string `json:"actor"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Name) == "" && strings.TrimSpace(in.Slug) == "" {
					return nil, errors.New("either name or slug is required")
				}
				var (
					link *golinksv1alpha1.ShortLink
					raw  *unstructured.Unstructured
					err  error
				)
				if name := strings.TrimSpace(in.Name); name != "" {
					if err := mayAccess(ctx, call, shortLinksGVR, "get", name); err != nil {
						return nil, err
					}
					link, raw, err = getShortLink(ctx, call, name)
					if err != nil {
						return nil, err
					}
				} else {
					if err := mayReadShortLinks(ctx, call, ""); err != nil {
						return nil, err
					}
					slug, err := golinks.NormalizeSlug(in.Slug)
					if err != nil {
						return nil, err
					}
					all, err := listShortLinks(ctx, call)
					if err != nil {
						return nil, err
					}
					link = findShortLinkBySlug(all, slug)
					if link == nil {
						return nil, fmt.Errorf("no short link found for go/%s", slug)
					}
					_, raw, _ = getShortLink(ctx, call, link.Name)
				}
				now := time.Now().UTC()
				state, _ := linkState(link, now)
				if state != "active" {
					return nil, fmt.Errorf("cannot record click: go/%s is %s", link.Spec.Slug, state)
				}
				targetURL, err := golinks.ValidateTargetURL(link.Spec.TargetURL)
				if err != nil {
					return nil, err
				}
				rec, stats, err := golinks.RecordClick(ctx, db.Workspace(call.Cluster), golinks.ClickInput{
					LinkUID:   string(link.UID),
					LinkName:  link.Name,
					Slug:      link.Spec.Slug,
					Actor:     callerActor(call, in.Actor),
					Referrer:  in.Referrer,
					Source:    "mcp",
					ClickedAt: now,
				})
				if err != nil {
					return nil, err
				}
				updateLinkClickStatus(ctx, call, raw, stats)
				return map[string]any{
					"id":           rec.ID,
					"name":         link.Name,
					"slug":         rec.Slug,
					"targetURL":    targetURL,
					"clickCount":   stats.ClickCount,
					"uniqueActors": stats.UniqueActors,
				}, nil
			},
		},
		{
			Name:        "archive_go_link",
			Description: "Archive or restore a ShortLink by object name without deleting its click history.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "description": "ShortLink object name."},
					"archived": map[string]any{"type": "boolean", "description": "Set archived state (defaults to true)."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name     string `json:"name"`
					Archived *bool  `json:"archived"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := mayAccess(ctx, call, shortLinksGVR, "update", name); err != nil {
					return nil, err
				}
				link, raw, err := getShortLink(ctx, call, name)
				if err != nil {
					return nil, err
				}
				archived := true
				if in.Archived != nil {
					archived = *in.Archived
				}
				cp := raw.DeepCopy()
				if err := unstructured.SetNestedField(cp.Object, archived, "spec", "archived"); err != nil {
					return nil, err
				}
				if _, err := call.Workspace.Resource(shortLinksGVR).Update(ctx, cp, metav1.UpdateOptions{}); err != nil {
					return nil, err
				}
				return map[string]any{
					"name":     link.Name,
					"slug":     link.Spec.Slug,
					"archived": archived,
				}, nil
			},
		},
		{
			Name:        "get_link_analytics",
			Description: "Return click analytics (daily series, referrers, sources, top links, recent clicks) for one link or the entire workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"link": map[string]any{"type": "string", "description": "Optional ShortLink object name; omit for workspace-wide analytics."},
					"days": map[string]any{"type": "integer", "description": "Window size in days (1-90, default 14)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Link string `json:"link"`
					Days int    `json:"days"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				linkName := strings.TrimSpace(in.Link)
				if err := mayReadShortLinks(ctx, call, linkName); err != nil {
					return nil, err
				}
				days := in.Days
				if days <= 0 {
					days = golinks.DefaultAnalyticsDays
				}
				var linkUID string
				if linkName != "" {
					link, _, err := getShortLink(ctx, call, linkName)
					if err != nil {
						return nil, err
					}
					linkUID = string(link.UID)
				}
				return golinks.GetAnalytics(ctx, db.Workspace(call.Cluster), linkUID, linkName, days, time.Now().UTC())
			},
		},
		{
			Name:        "list_collections",
			Description: "List LinkCollections in this workspace with their link counts and total clicks.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayReadCollections(ctx, call, ""); err != nil {
					return nil, err
				}
				cols, err := listLinkCollections(ctx, call)
				if err != nil {
					return nil, err
				}
				out := make([]map[string]any, 0, len(cols))
				for _, c := range cols {
					out = append(out, map[string]any{
						"name":        c.Name,
						"displayName": c.Spec.DisplayName,
						"description": c.Spec.Description,
						"owner":       c.Spec.Owner,
						"icon":        c.Spec.Icon,
						"tags":        c.Spec.Tags,
						"linkCount":   c.Status.LinkCount,
						"activeCount": c.Status.ActiveCount,
						"totalClicks": c.Status.TotalClicks,
					})
				}
				return map[string]any{"collections": out, "count": len(out)}, nil
			},
		},
	}
}

func decodeToolArgs(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
