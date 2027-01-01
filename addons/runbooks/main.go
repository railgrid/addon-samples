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

// The runbooks add-on: an incident and operational runbook execution engine
// with cluster-scoped CRDs, a Postgres step execution ledger with forced RLS,
// advisory-locked state transitions, CSV export, MCP tools, and console pages.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/runbooks/controllers"
	"github.com/railgrid/addon-samples/addons/runbooks/migrations"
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

func skills() fs.FS {
	files, err := fs.Sub(skillFiles, "skills")
	if err != nil {
		panic(err)
	}
	return files
}

var (
	runbooksGVR   = runbooksv1alpha1.SchemeGroupVersion.WithResource("runbooks")
	executionsGVR = runbooksv1alpha1.SchemeGroupVersion.WithResource("runbookexecutions")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "runbooks",
		Group:       runbooksv1alpha1.GroupName,
		Version:     runbooksv1alpha1.Version,
		AddToScheme: runbooksv1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Incident and operational runbook execution engine across Railgrid Edges and Infrastructure with ordered step tracking, approval guards, reliability analytics, Worksuite audit reports, and Draft Factory automation.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "edges", Optional: true},
				{Name: "infrastructure", Optional: true},
				{Name: "code", Optional: true},
				{Name: "worksuite", Optional: true},
				{Name: "factory", Optional: true},
				{Name: "agents", Optional: true},
			},
		},
		Uses: []addon.Use{
			{
				Addon: "edges",
				Group: "edges.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "kubernetesclusters", Verbs: []string{"get", "list"}},
					{Resource: "linuxservers", Verbs: []string{"get", "list"}},
					{Resource: "macosservers", Verbs: []string{"get", "list"}},
					{Resource: "windowsservers", Verbs: []string{"get", "list"}},
				},
			},
			{
				Addon: "infrastructure",
				Group: "infrastructure.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "instances", Verbs: []string{"get", "list"}},
					{Resource: "templates", Verbs: []string{"get", "list"}},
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
				Addon: "factory",
				Group: "factory.providers.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "pipelines", Verbs: []string{"get", "list"}},
					{Resource: "workitems", Verbs: []string{"get", "list", "create"}},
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
		},
		Endpoints: endpoints(db),
		Verbs:     verbs(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupRunbooks(db),
			controllers.SetupRunbookExecutions(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Runbooks", Path: "runbooks"},
				{DisplayName: "History", Path: "history"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "runbooks", PathTemplate: "runbooks/{name}"},
				{Resource: "runbookexecutions", PathTemplate: "executions/{name}"},
			},
		},
	}
}
