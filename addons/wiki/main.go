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

// The wiki add-on: a standalone Notion / Confluence / GitBook replacement
// built on Railgrid with immutable PostgreSQL revisions, tsvector full-text
// search, space hierarchies, view analytics, optional platform integrations,
// embedded skills, MCP tools, and console pages.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	wikiv1alpha1 "github.com/railgrid/addon-samples/addons/wiki/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/wiki/controllers"
	"github.com/railgrid/addon-samples/addons/wiki/migrations"
)

//go:embed crds/*.yaml
var crdFiles embed.FS

func crds() fs.FS {
	files, err := fs.Sub(crdFiles, "crds")
	if err != nil {
		panic(err)
	}
	return files
}

//go:embed all:portal/dist
var portalDist embed.FS

func portalFiles() fs.FS {
	files, err := fs.Sub(portalDist, "portal/dist")
	if err != nil {
		panic(err)
	}
	return files
}

//go:embed all:skills
var skillFiles embed.FS

func skillsFS() fs.FS {
	files, err := fs.Sub(skillFiles, "skills")
	if err != nil {
		panic(err)
	}
	return files
}

var (
	spacesRes   = wikiv1alpha1.SchemeGroupVersion.WithResource("spaces")
	docpagesRes = wikiv1alpha1.SchemeGroupVersion.WithResource("docpages")
)

var platformRequires = []extensionsv1alpha1.AddonRequirement{
	{Name: "worksuite", Optional: true},
	{Name: "code", Optional: true},
	{Name: "planner", Optional: true},
	{Name: "agents", Optional: true},
}

var platformUses = []addon.Use{
	{
		Addon: "worksuite",
		Group: "worksuite.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "documents", Verbs: []string{"get", "list", "create"}},
			{Resource: "documentlibraries", Verbs: []string{"get", "list"}},
			{Resource: "documentlibraries/list-documents", Verbs: []string{"create"}},
			{Resource: "documentlibraries/create-document", Verbs: []string{"create"}},
		},
	},
	{
		Addon: "code",
		Group: "code.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "repositories", Verbs: []string{"get", "list"}},
			{Resource: "pullrequests", Verbs: []string{"get", "list"}},
		},
	},
	{
		Addon: "planner",
		Group: "planner.providers.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "boards", Verbs: []string{"get", "list"}},
			{Resource: "issues", Verbs: []string{"get", "list"}},
		},
	},
	{
		Addon: "agents",
		Group: "agents.ai.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "agents", Verbs: []string{"get", "list"}},
			{Resource: "agents/run", Verbs: []string{"create"}},
			{Resource: "runs", Verbs: []string{"get", "list"}},
		},
	},
}

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "wiki",
		Group:       wikiv1alpha1.GroupName,
		Version:     wikiv1alpha1.Version,
		AddToScheme: wikiv1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skillsFS(),
		MCPInstructions: "Use get_integrations and search_wiki before creating new pages. " +
			"Append immutable edits via save_wiki_revision with a clear changeNote, and export pages to Worksuite via export_page_to_worksuite.",
		Spec: extensionsv1alpha1.AddonSpec{
			DisplayName: "Wiki",
			Description: "Standalone team wiki and knowledge base with spaces, Markdown pages, immutable PostgreSQL revisions, full-text search, Worksuite export, and MCP tools.",
			Requires:    platformRequires,
		},
		Uses:         platformUses,
		Verbs:        verbs(db),
		Endpoints:    endpoints(db),
		Tools:        tools(db),
		Controllers:  []func(mcmanager.Manager) error{controllers.SetupDocPages(db), controllers.SetupSpaces(db)},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Pages", Path: "pages"},
				{DisplayName: "Spaces", Path: "spaces"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "docpages", PathTemplate: "pages/{name}"},
				{Resource: "spaces", PathTemplate: "spaces/{name}"},
			},
		},
	}
}
