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

// The uptime add-on: standalone synthetic monitoring, heartbeat tracking,
// SLA reporting, alert policies, and maintenance windows for Railgrid
// workspaces with zero external SaaS keys.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/controllers"
	"github.com/railgrid/addon-samples/addons/uptime/migrations"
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

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "uptime",
		Group:       uptimev1alpha1.GroupName,
		Version:     uptimev1alpha1.Version,
		AddToScheme: uptimev1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Standalone synthetic uptime monitoring, heartbeats, SLA reporting, alert policies, maintenance windows, live Edge/Infra correlation, Worksuite SLA reports, and Draft Factory remediation — zero external SaaS keys.",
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
			controllers.SetupUptimeMonitors(db),
			controllers.SetupAlertPolicies(),
			controllers.SetupMaintenanceWindows(),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Monitors", Path: "monitors"},
				{DisplayName: "Policies & Maintenance", Path: "policies"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "uptimemonitors", PathTemplate: "monitors/{name}"},
			},
		},
	}
}
