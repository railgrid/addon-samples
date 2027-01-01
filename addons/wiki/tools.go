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
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	wikiv1alpha1 "github.com/railgrid/addon-samples/addons/wiki/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/wiki/wiki"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "get_integrations",
			Title:       "Get Integrations",
			Description: "Probe optional Railgrid platform add-ons bound in this workspace (worksuite, code, planner, agents) and return available counts and summaries.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayAccessDocPages(ctx, call, "", "list"); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "search_wiki",
			Title:       "Search Wiki",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
			Description: "Full-text search across the latest revision of all wiki DocPages in this workspace using PostgreSQL tsvector ranking and highlighted snippets.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Search query text."},
					"space": map[string]any{"type": "string", "description": "Optional Space metadata.name filter."},
					"limit": map[string]any{"type": "integer", "description": "Maximum results (default 25, max 100)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Query string `json:"query"`
					Space string `json:"space"`
					Limit int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccessDocPages(ctx, call, "", "list"); err != nil {
					return nil, err
				}
				hits, err := wiki.SearchPages(ctx, db.Workspace(call.Cluster), in.Query, in.Space, in.Limit)
				if err != nil {
					return nil, fmt.Errorf("searching wiki failed: %w", err)
				}
				return map[string]any{"query": in.Query, "space": in.Space, "count": len(hits), "hits": hits}, nil
			},
		},
		{
			Name:        "get_wiki_page",
			Description: "Read a wiki DocPage by metadata.name including its Markdown body, extracted wiki links, reading time, and revision metrics.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "DocPage metadata.name."},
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
				if strings.TrimSpace(in.Name) == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := mayAccessDocPages(ctx, call, in.Name, "get"); err != nil {
					return nil, err
				}
				page, err := getDocPage(ctx, call, in.Name)
				if err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				_, _ = wiki.RecordView(ctx, ws, string(page.UID), page.Name, callerName(call), wiki.SourceMCP)
				stats, _ := wiki.GetPageStats(ctx, ws, string(page.UID))
				return map[string]any{
					"page":           page,
					"stats":          stats,
					"links":          wiki.ExtractLinks(page.Spec.BodyMarkdown),
					"readingMinutes": wiki.EstimateReadingMinutes(page.Spec.BodyMarkdown),
				}, nil
			},
		},
		{
			Name:        "list_spaces",
			Description: "List all documentation Spaces in this workspace with their page counts and view totals.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := mayAccessSpaces(ctx, call, "", "list"); err != nil {
					return nil, err
				}
				spaces, err := listSpaces(ctx, call)
				if err != nil {
					return nil, err
				}
				return map[string]any{"spaces": spaces, "count": len(spaces)}, nil
			},
		},
		{
			Name:        "create_wiki_page",
			Description: "Create a new wiki DocPage inside a Space and record its initial immutable v1 revision.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"title", "spaceRef"},
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "Optional DNS-label metadata.name (slugified from title if omitted)."},
					"title":         map[string]any{"type": "string", "description": "Page title."},
					"spaceRef":      map[string]any{"type": "string", "description": "Target Space metadata.name."},
					"parentPageRef": map[string]any{"type": "string", "description": "Optional parent DocPage metadata.name."},
					"summary":       map[string]any{"type": "string", "description": "Concise page summary."},
					"bodyMarkdown":  map[string]any{"type": "string", "description": "Markdown body content."},
					"tags":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"state":         map[string]any{"type": "string", "enum": []string{"draft", "published", "archived"}},
					"pinned":        map[string]any{"type": "boolean"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name          string   `json:"name"`
					Title         string   `json:"title"`
					SpaceRef      string   `json:"spaceRef"`
					ParentPageRef string   `json:"parentPageRef"`
					Summary       string   `json:"summary"`
					BodyMarkdown  string   `json:"bodyMarkdown"`
					Tags          []string `json:"tags"`
					State         string   `json:"state"`
					Pinned        bool     `json:"pinned"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayAccessDocPages(ctx, call, "", "create"); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					name = wiki.Slugify(in.Title)
				}
				if name == "" || strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.SpaceRef) == "" {
					return nil, fmt.Errorf("title, spaceRef, and a valid slug name are required")
				}
				state := in.State
				if state == "" {
					state = wikiv1alpha1.PageStateDraft
				}
				var publishedAt *metav1.Time
				if state == wikiv1alpha1.PageStatePublished {
					now := metav1.Now()
					publishedAt = &now
				}
				page := &wikiv1alpha1.DocPage{
					TypeMeta:   metav1.TypeMeta{APIVersion: wikiv1alpha1.SchemeGroupVersion.String(), Kind: "DocPage"},
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: wikiv1alpha1.DocPageSpec{
						Title:           in.Title,
						SpaceRef:        in.SpaceRef,
						ParentPageRef:   in.ParentPageRef,
						Summary:         in.Summary,
						BodyMarkdown:    in.BodyMarkdown,
						Author:          callerName(call),
						State:           state,
						Tags:            in.Tags,
						Pinned:          in.Pinned,
						LastPublishedAt: publishedAt,
					},
				}
				created, err := createDocPageObj(ctx, call, page)
				if err != nil {
					return nil, err
				}
				rev, err := wiki.CreateRevision(ctx, db.Workspace(call.Cluster), wiki.CreateRevisionInput{
					PageUID:      string(created.UID),
					PageName:     created.Name,
					SpaceRef:     created.Spec.SpaceRef,
					Title:        created.Spec.Title,
					BodyMarkdown: created.Spec.BodyMarkdown,
					Summary:      created.Spec.Summary,
					ChangeNote:   "Created via MCP",
					Editor:       callerName(call),
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"page": created, "revision": rev}, nil
			},
		},
		{
			Name:        "save_wiki_revision",
			Description: "Append a new immutable revision to an existing DocPage and update its latest title, summary, and Markdown body.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "bodyMarkdown"},
				"properties": map[string]any{
					"name":         map[string]any{"type": "string", "description": "DocPage metadata.name."},
					"title":        map[string]any{"type": "string", "description": "Optional updated title."},
					"summary":      map[string]any{"type": "string", "description": "Optional updated summary."},
					"bodyMarkdown": map[string]any{"type": "string", "description": "Updated Markdown content."},
					"changeNote":   map[string]any{"type": "string", "description": "Summary of what changed in this revision."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name         string `json:"name"`
					Title        string `json:"title"`
					Summary      string `json:"summary"`
					BodyMarkdown string `json:"bodyMarkdown"`
					ChangeNote   string `json:"changeNote"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Name) == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := mayAccessDocPages(ctx, call, in.Name, "update"); err != nil {
					return nil, err
				}
				page, err := getDocPage(ctx, call, in.Name)
				if err != nil {
					return nil, err
				}
				title := strings.TrimSpace(in.Title)
				if title == "" {
					title = page.Spec.Title
				}
				summary := in.Summary
				if summary == "" && in.Title == "" {
					summary = page.Spec.Summary
				}
				rev, err := wiki.CreateRevision(ctx, db.Workspace(call.Cluster), wiki.CreateRevisionInput{
					PageUID:      string(page.UID),
					PageName:     page.Name,
					SpaceRef:     page.Spec.SpaceRef,
					Title:        title,
					BodyMarkdown: in.BodyMarkdown,
					Summary:      summary,
					ChangeNote:   in.ChangeNote,
					Editor:       callerName(call),
				})
				if err != nil {
					return nil, err
				}
				page.Spec.Title = title
				page.Spec.Summary = summary
				page.Spec.BodyMarkdown = in.BodyMarkdown
				updated, err := updateDocPage(ctx, call, page)
				if err != nil {
					return nil, err
				}
				return map[string]any{"page": updated, "revision": rev}, nil
			},
		},
		{
			Name:        "publish_wiki_page",
			Description: "Publish a wiki DocPage by setting its state to published and stamping lastPublishedAt.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "DocPage metadata.name."},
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
				if strings.TrimSpace(in.Name) == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := mayAccessDocPages(ctx, call, in.Name, "update"); err != nil {
					return nil, err
				}
				page, err := getDocPage(ctx, call, in.Name)
				if err != nil {
					return nil, err
				}
				now := metav1.Now()
				page.Spec.State = wikiv1alpha1.PageStatePublished
				page.Spec.LastPublishedAt = &now
				updated, err := updateDocPage(ctx, call, page)
				if err != nil {
					return nil, err
				}
				return map[string]any{"page": updated}, nil
			},
		},
		{
			Name:        "get_page_revisions",
			Description: "List immutable revision history for a DocPage, ordered newest first.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":  map[string]any{"type": "string", "description": "DocPage metadata.name."},
					"limit": map[string]any{"type": "integer", "description": "Maximum revisions to return (default 50)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name  string `json:"name"`
					Limit int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Name) == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := mayAccessDocPages(ctx, call, in.Name, "get"); err != nil {
					return nil, err
				}
				page, err := getDocPage(ctx, call, in.Name)
				if err != nil {
					return nil, err
				}
				revs, err := wiki.ListRevisions(ctx, db.Workspace(call.Cluster), string(page.UID), in.Limit)
				if err != nil {
					return nil, err
				}
				return map[string]any{"page": page.Name, "pageUID": string(page.UID), "revisions": revs}, nil
			},
		},
		{
			Name:        "export_page_to_worksuite",
			Title:       "Export Page to Worksuite",
			Description: "Export a wiki DocPage as a Worksuite Document using Worksuite's virtual documentlibraries/default/create-document verb. Degrades gracefully with previewMarkdown when Worksuite is unavailable.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":        map[string]any{"type": "string", "description": "DocPage metadata.name to export."},
					"title":       map[string]any{"type": "string", "description": "Optional override title for the Worksuite document."},
					"libraryName": map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (defaults to 'default')."},
					"notes":       map[string]any{"type": "string", "description": "Optional export note included in the document header."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name        string `json:"name"`
					Title       string `json:"title"`
					LibraryName string `json:"libraryName"`
					Notes       string `json:"notes"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Name) == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := mayAccessDocPages(ctx, call, in.Name, "get"); err != nil {
					return nil, err
				}
				page, err := getDocPage(ctx, call, in.Name)
				if err != nil {
					return nil, err
				}
				return exportDocPageToWorksuite(ctx, db, call, page, ExportWorksuiteInput{
					Title:       in.Title,
					LibraryName: in.LibraryName,
					Notes:       in.Notes,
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
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
