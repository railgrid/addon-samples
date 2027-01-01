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
	"k8s.io/apimachinery/pkg/runtime"

	changelogv1alpha1 "github.com/railgrid/addon-samples/addons/changelog/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/changelog/changelog"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_release_notes",
			Description: "List release notes in this workspace with optional state, category, product area, audience, and search filters.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":    map[string]any{"type": "string", "description": "draft, published, archived, or all (default: all)."},
					"category": map[string]any{"type": "string", "description": "new, improvement, fix, security, or breaking."},
					"area":     map[string]any{"type": "string", "description": "ProductArea object name."},
					"audience": map[string]any{"type": "string", "description": "public, internal, or beta."},
					"query":    map[string]any{"type": "string", "description": "Case-insensitive text filter."},
					"limit":    map[string]any{"type": "integer", "description": "Maximum number of items (default 50)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					State    string `json:"state"`
					Category string `json:"category"`
					Area     string `json:"area"`
					Audience string `json:"audience"`
					Query    string `json:"query"`
					Limit    int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, "", "list"); err != nil {
					return nil, err
				}
				state := strings.ToLower(strings.TrimSpace(in.State))
				if state == "" {
					state = "all"
				}
				limit := in.Limit
				if limit <= 0 || limit > 200 {
					limit = 50
				}
				out, _, err := buildFeed(ctx, db, call, feedFilter{
					State:    state,
					Category: strings.ToLower(strings.TrimSpace(in.Category)),
					Area:     strings.TrimSpace(in.Area),
					Audience: strings.ToLower(strings.TrimSpace(in.Audience)),
					Query:    strings.ToLower(strings.TrimSpace(in.Query)),
					Limit:    limit,
				})
				return out, err
			},
		},
		{
			Name:        "get_release_note",
			Description: "Get one release note by name including its markdown body, view count, and reaction breakdown.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "ReleaseNote object name."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, name, "get"); err != nil {
					return nil, err
				}
				rn, err := getReleaseNote(ctx, call, name)
				if err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				views, err := changelog.CountViewsForRelease(ctx, ws, string(rn.UID))
				if err != nil {
					return nil, err
				}
				reactions, reactionCount, err := changelog.ListReactionsForRelease(ctx, ws, string(rn.UID), callerIdentity(call))
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"releaseNote":   rn,
					"viewCount":     views,
					"reactionCount": reactionCount,
					"reactions":     reactions,
				}, nil
			},
		},
		{
			Name:        "create_release_note",
			Description: "Create a new ReleaseNote in this workspace.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "title"},
				"properties": map[string]any{
					"name":           map[string]any{"type": "string", "description": "DNS-style object name."},
					"title":          map[string]any{"type": "string", "description": "Headline of the release note."},
					"summary":        map[string]any{"type": "string", "description": "Concise one-line overview."},
					"bodyMarkdown":   map[string]any{"type": "string", "description": "Full Markdown announcement body."},
					"category":       map[string]any{"type": "string", "description": "new, improvement, fix, security, or breaking."},
					"version":        map[string]any{"type": "string", "description": "Version label such as v2.4.0."},
					"productAreaRef": map[string]any{"type": "string", "description": "ProductArea object name."},
					"author":         map[string]any{"type": "string", "description": "Author name."},
					"state":          map[string]any{"type": "string", "description": "draft, published, or archived (default: draft)."},
					"pinned":         map[string]any{"type": "boolean", "description": "Pin to top of the changelog feed."},
					"audience":       map[string]any{"type": "string", "description": "public, internal, or beta (default: public)."},
					"tags":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name           string   `json:"name"`
					Title          string   `json:"title"`
					Summary        string   `json:"summary"`
					BodyMarkdown   string   `json:"bodyMarkdown"`
					Category       string   `json:"category"`
					Version        string   `json:"version"`
					ProductAreaRef string   `json:"productAreaRef"`
					Author         string   `json:"author"`
					State          string   `json:"state"`
					Pinned         bool     `json:"pinned"`
					Audience       string   `json:"audience"`
					Tags           []string `json:"tags"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, "", "create"); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				title := strings.TrimSpace(in.Title)
				if name == "" || title == "" {
					return nil, errors.New("name and title are required")
				}
				cat, err := changelog.ValidateCategory(in.Category)
				if err != nil {
					return nil, err
				}
				state, err := changelog.ValidateState(in.State)
				if err != nil {
					return nil, err
				}
				aud, err := changelog.ValidateAudience(in.Audience)
				if err != nil {
					return nil, err
				}
				author := strings.TrimSpace(in.Author)
				if author == "" {
					author = callerIdentity(call)
				}
				var pubAt *metav1.Time
				if state == "published" {
					ts := metav1.NewTime(time.Now().UTC())
					pubAt = &ts
				}
				rn := &changelogv1alpha1.ReleaseNote{
					TypeMeta: metav1.TypeMeta{
						APIVersion: changelogv1alpha1.SchemeGroupVersion.String(),
						Kind:       "ReleaseNote",
					},
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: changelogv1alpha1.ReleaseNoteSpec{
						Title:          title,
						Summary:        strings.TrimSpace(in.Summary),
						BodyMarkdown:   in.BodyMarkdown,
						Category:       changelogv1alpha1.ReleaseCategory(cat),
						Version:        strings.TrimSpace(in.Version),
						ProductAreaRef: strings.TrimSpace(in.ProductAreaRef),
						Author:         author,
						State:          changelogv1alpha1.ReleaseState(state),
						PublishedAt:    pubAt,
						Pinned:         in.Pinned,
						Audience:       changelogv1alpha1.ReleaseAudience(aud),
						Tags:           in.Tags,
					},
				}
				raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(rn)
				if err != nil {
					return nil, err
				}
				out, err := call.Workspace.Resource(releaseNotesGVR).Create(ctx, &unstructured.Unstructured{Object: raw}, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				var created changelogv1alpha1.ReleaseNote
				if err := runtime.DefaultUnstructuredConverter.FromUnstructured(out.Object, &created); err != nil {
					return nil, err
				}
				return map[string]any{"releaseNote": created}, nil
			},
		},
		{
			Name:        "publish_release_note",
			Description: "Publish a draft or archived release note, stamping publishedAt if unset.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":        map[string]any{"type": "string", "description": "ReleaseNote object name."},
					"publishedAt": map[string]any{"type": "string", "description": "Optional RFC 3339 timestamp."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name        string `json:"name"`
					PublishedAt string `json:"publishedAt"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, name, "update"); err != nil {
					return nil, err
				}
				updated, err := publishReleaseNote(ctx, call, name, in.PublishedAt)
				if err != nil {
					return nil, err
				}
				return map[string]any{"releaseNote": updated}, nil
			},
		},
		{
			Name:        "react_to_release",
			Description: "Toggle or add an emoji reaction (rocket, heart, celebrate, eyes, thumbsup) on a release note.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "emoji"},
				"properties": map[string]any{
					"name":  map[string]any{"type": "string", "description": "ReleaseNote object name."},
					"emoji": map[string]any{"type": "string", "description": "rocket, heart, celebrate, eyes, or thumbsup."},
					"mode":  map[string]any{"type": "string", "description": "toggle (default) or add."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name  string `json:"name"`
					Emoji string `json:"emoji"`
					Mode  string `json:"mode"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, name, "get"); err != nil {
					return nil, err
				}
				return reactToReleaseNote(ctx, db, call, name, callerIdentity(call), in.Emoji, in.Mode)
			},
		},
		{
			Name:        "list_product_areas",
			Description: "List ProductAreas configured in this workspace with release and subscriber counts.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tag": map[string]any{"type": "string", "description": "Optional tag filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Tag string `json:"tag"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, productAreasGVR, "", "list"); err != nil {
					return nil, err
				}
				areas, err := listProductAreas(ctx, call)
				if err != nil {
					return nil, err
				}
				tag := strings.ToLower(strings.TrimSpace(in.Tag))
				filtered := make([]changelogv1alpha1.ProductArea, 0, len(areas))
				for _, a := range areas {
					if !a.DeletionTimestamp.IsZero() {
						continue
					}
					if tag != "" {
						matched := false
						for _, t := range a.Spec.Tags {
							if strings.ToLower(t) == tag {
								matched = true
								break
							}
						}
						if !matched {
							continue
						}
					}
					filtered = append(filtered, a)
				}
				return map[string]any{"items": filtered, "total": len(filtered)}, nil
			},
		},
		{
			Name:        "get_changelog_engagement",
			Description: "Get changelog engagement analytics: 14-day view/reaction trend series, top releases, and subscriber metrics.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"days":  map[string]any{"type": "integer", "description": "Trend window in days (default 14, max 90)."},
					"limit": map[string]any{"type": "integer", "description": "Maximum top releases to return (default 10)."},
					"area":  map[string]any{"type": "string", "description": "Optional ProductArea filter."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Days  int    `json:"days"`
					Limit int    `json:"limit"`
					Area  string `json:"area"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, "", "list"); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, productAreasGVR, "", "list"); err != nil {
					return nil, err
				}
				days := in.Days
				if days <= 0 {
					days = 14
				}
				if days > 90 {
					days = 90
				}
				limit := in.Limit
				if limit <= 0 {
					limit = 10
				}
				if limit > 50 {
					limit = 50
				}
				return buildEngagement(ctx, db, call, days, limit, strings.TrimSpace(in.Area))
			},
		},
		{
			Name:        "get_integrations",
			Description: "Check live availability and summary counts for optional connected Railgrid apps (code, factory, worksuite, agents).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, "", "list"); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "list_workspace_prs",
			Description: "List pull requests from the optional code.railgrid.ai add-on to draft release notes. Degrades cleanly when code is unavailable.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"repository": map[string]any{"type": "string", "description": "Optional repositoryRef filter."},
					"state":      map[string]any{"type": "string", "description": "open, merged, closed, or all (default: all)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Repository string `json:"repository"`
					State      string `json:"state"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, "", "list"); err != nil {
					return nil, err
				}
				avail, prs, reason, err := listWorkspacePRs(ctx, call, in.Repository, in.State)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"available":    avail,
					"reason":       reason,
					"pullRequests": prs,
					"total":        len(prs),
				}, nil
			},
		},
		{
			Name:        "draft_release_from_prs",
			Description: "Generate a draft ReleaseNote (or preview when dryRun is true) from selected pull requests in code.railgrid.ai.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"prNames"},
				"properties": map[string]any{
					"prNames":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "PullRequest resource names to include."},
					"name":           map[string]any{"type": "string", "description": "Optional DNS-style ReleaseNote name."},
					"title":          map[string]any{"type": "string", "description": "Optional headline override."},
					"version":        map[string]any{"type": "string", "description": "Optional version label (e.g. v2.7.0)."},
					"productAreaRef": map[string]any{"type": "string", "description": "Optional ProductArea name."},
					"audience":       map[string]any{"type": "string", "description": "public, internal, or beta (default: public)."},
					"dryRun":         map[string]any{"type": "boolean", "description": "If true, returns the generated draft without creating a CRD."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in DraftFromPRsInput
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				verb := "create"
				if in.DryRun {
					verb = "list"
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, "", verb); err != nil {
					return nil, err
				}
				if len(in.PRNames) == 0 {
					return nil, errors.New("prNames must include at least one pull request name")
				}
				avail, allPRs, reason, err := listWorkspacePRs(ctx, call, "", "all")
				if err != nil {
					return nil, err
				}
				if !avail {
					return map[string]any{"available": false, "created": false, "reason": reason}, nil
				}
				want := map[string]bool{}
				for _, n := range in.PRNames {
					if trimmed := strings.TrimSpace(n); trimmed != "" {
						want[trimmed] = true
					}
				}
				var selected []PullRequestDraftItem
				for _, pr := range allPRs {
					if want[pr.Name] {
						selected = append(selected, pr)
					}
				}
				if len(selected) == 0 {
					return nil, errors.New("none of the requested pull requests were found in this workspace")
				}
				rn, md, err := buildReleaseDraftFromPRs(selected, in, callerIdentity(call))
				if err != nil {
					return nil, err
				}
				if in.DryRun {
					return map[string]any{"available": true, "created": false, "dryRun": true, "draft": rn, "previewMarkdown": md}, nil
				}
				created, err := createReleaseNoteObject(ctx, call, rn)
				if err != nil {
					return nil, err
				}
				return map[string]any{"available": true, "created": true, "releaseNote": created, "previewMarkdown": md}, nil
			},
		},
		{
			Name:        "publish_announcement_doc",
			Description: "Publish a structured Launch Announcement Document for a ReleaseNote to Worksuite (falls back cleanly with previewMarkdown when Worksuite is unavailable).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":        map[string]any{"type": "string", "description": "ReleaseNote object name."},
					"title":       map[string]any{"type": "string", "description": "Optional Worksuite document title override."},
					"libraryName": map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (defaults to virtual 'default')."},
					"notes":       map[string]any{"type": "string", "description": "Optional GTM or distribution notes."},
					"linkedPRs":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional PR references to link in the announcement."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name        string   `json:"name"`
					Title       string   `json:"title"`
					LibraryName string   `json:"libraryName"`
					Notes       string   `json:"notes"`
					LinkedPRs   []string `json:"linkedPRs"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := mayAccess(ctx, call, releaseNotesGVR, name, "get"); err != nil {
					return nil, err
				}
				rn, err := getReleaseNote(ctx, call, name)
				if err != nil {
					return nil, err
				}
				return createAnnouncementDoc(ctx, db, call, rn, AnnouncementDocInput{
					Title:       in.Title,
					LibraryName: in.LibraryName,
					Notes:       in.Notes,
					LinkedPRs:   in.LinkedPRs,
				})
			},
		},
	}
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("the arguments are not what the tool's input schema says: %w", err)
	}
	return nil
}
