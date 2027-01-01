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

// The statuspage add-on: a standalone, zero-external-SaaS replacement for
// Atlassian Statuspage / Instatus built on Railgrid CRDs, Postgres RLS,
// watch-driven controllers, verbs, backend endpoints, MCP tools, and Console UI.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/controllers"
	"github.com/railgrid/addon-samples/addons/statuspage/migrations"
	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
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
	serviceComponentsGVR  = statusv1alpha1.SchemeGroupVersion.WithResource("servicecomponents")
	statusIncidentsGVR    = statusv1alpha1.SchemeGroupVersion.WithResource("statusincidents")
	maintenanceWindowsGVR = statusv1alpha1.SchemeGroupVersion.WithResource("maintenancewindows")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "statuspage",
		Group:       statusv1alpha1.GroupName,
		Version:     statusv1alpha1.Version,
		AddToScheme: statusv1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Standalone status page with service components, 90-day uptime history, live Edge/Infra health mapping, incident timelines, Worksuite postmortems, Draft Factory remediation, and maintenance windows — zero external SaaS keys.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "edges", Optional: true},
				{Name: "infrastructure", Optional: true},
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
				},
			},
			{
				Addon: "infrastructure",
				Group: "infrastructure.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "instances", Verbs: []string{"get", "list"}},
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
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupServiceComponents(db),
			controllers.SetupStatusIncidents(db),
			controllers.SetupMaintenanceWindows(),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Status", Path: "status"},
				{DisplayName: "Incidents", Path: "incidents"},
				{DisplayName: "Components", Path: "components"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "statusincidents", PathTemplate: "incidents/{name}"},
				{Resource: "servicecomponents", PathTemplate: "components/{name}"},
				{Resource: "maintenancewindows", PathTemplate: "maintenance/{name}"},
			},
		},
	}
}
