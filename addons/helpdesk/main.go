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

// The helpdesk add-on: standalone wholesale helpdesk replacing Zendesk,
// Intercom, and Freshdesk with zero external SaaS keys.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	helpdeskv1alpha1 "github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/helpdesk/controllers"
	"github.com/railgrid/addon-samples/addons/helpdesk/migrations"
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
	ticketsGVR = helpdeskv1alpha1.SchemeGroupVersion.WithResource("tickets")
	queuesGVR  = helpdeskv1alpha1.SchemeGroupVersion.WithResource("supportqueues")
	macrosGVR  = helpdeskv1alpha1.SchemeGroupVersion.WithResource("replymacros")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "helpdesk",
		Group:       helpdeskv1alpha1.GroupName,
		Version:     helpdeskv1alpha1.Version,
		AddToScheme: helpdeskv1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Standalone native helpdesk replacing Zendesk, Intercom, and Freshdesk: support queues, SLA timers, threaded replies, canned macros, CSAT, platform integrations, and MCP tools.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "factory", Optional: true},
				{Name: "planner", Optional: true},
				{Name: "worksuite", Optional: true},
				{Name: "code", Optional: true},
				{Name: "agents", Optional: true},
			},
		},
		Uses: []addon.Use{
			{
				Addon: "factory",
				Group: "factory.providers.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "pipelines", Verbs: []string{"get", "list"}},
					{Resource: "workitems", Verbs: []string{"get", "list", "create"}},
				},
			},
			{
				Addon: "planner",
				Group: "planner.providers.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "boards", Verbs: []string{"get", "list"}},
					{Resource: "boards/add-comment", Verbs: []string{"create"}},
					{Resource: "boards/update-issue", Verbs: []string{"create"}},
					{Resource: "issues", Verbs: []string{"get", "list"}},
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
				Addon: "code",
				Group: "code.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "repositories", Verbs: []string{"get", "list"}},
					{Resource: "pullrequests", Verbs: []string{"get", "list"}},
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
			controllers.SetupSupportQueues(),
			controllers.SetupTickets(db),
			controllers.SetupReplyMacros(),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Inbox", Path: "inbox"},
				{DisplayName: "Queues", Path: "queues"},
				{DisplayName: "Macros", Path: "macros"},
				{DisplayName: "Metrics", Path: "metrics"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "tickets", PathTemplate: "tickets/{name}"},
				{Resource: "supportqueues", PathTemplate: "queues/{name}"},
				{Resource: "replymacros", PathTemplate: "macros/{name}"},
			},
		},
	}
}
