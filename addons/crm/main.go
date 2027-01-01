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

// The crm add-on: a standalone wholesale CRM built natively on Railgrid
// (replacing HubSpot, Pipedrive, and Attio with zero external SaaS keys).
//
//	apis/v1alpha1/   Account, Contact, and Deal kinds (crm.samples.railgrid.ai/v1alpha1)
//	crds/            CustomResourceDefinitions generated from the Go types
//	migrations/      workspace-scoped Postgres schema (crm_activities)
//	skills/          bundled revenue-ops skill packages for workspace agents
//	crm/             domain logic, pipeline rollups, forecasting, markdown briefs, and SQL queries
//	controllers/     watch-driven reconcilers for Account, Contact, and Deal
//	integrations.go  optional platform integrations (worksuite, agents, code) + Worksuite doc writer
//	verbs.go         deals/advance-stage, deals/log-activity, deals/create-brief, accounts/log-activity, accounts/create-qbr-doc
//	backend.go       workspace read endpoints: pipeline, activities, search, integrations
//	tools.go         MCP tools for workspace assistants
//	portal/          console micro-frontend (Pipeline, Accounts, Account 360, Deal Detail, Contacts)
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/controllers"
	"github.com/railgrid/addon-samples/addons/crm/migrations"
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
	accountsResource = crmv1alpha1.SchemeGroupVersion.WithResource("accounts")
	contactsResource = crmv1alpha1.SchemeGroupVersion.WithResource("contacts")
	dealsResource    = crmv1alpha1.SchemeGroupVersion.WithResource("deals")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "crm",
		Group:       crmv1alpha1.GroupName,
		Version:     crmv1alpha1.Version,
		AddToScheme: crmv1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Standalone native CRM replacing HubSpot, Pipedrive, and Attio: accounts, contacts, deal pipeline, forecasting, activity timelines, and native Worksuite/Agents/Code integrations with zero external SaaS keys.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "worksuite", Optional: true},
				{Name: "agents", Optional: true},
				{Name: "code", Optional: true},
			},
		},
		Uses: []addon.Use{
			{
				Addon: "worksuite",
				Group: worksuiteGroup,
				Resources: []addon.UsedResource{
					{Resource: "documents", Verbs: []string{"get", "list", "create"}},
					{Resource: "documentlibraries", Verbs: []string{"get", "list"}},
					{Resource: "documentlibraries/list-documents", Verbs: []string{"create"}},
					{Resource: "documentlibraries/create-document", Verbs: []string{"create"}},
				},
			},
			{
				Addon: "agents",
				Group: agentsGroup,
				Resources: []addon.UsedResource{
					{Resource: "agents", Verbs: []string{"get", "list"}},
					{Resource: "agents/run", Verbs: []string{"create"}},
					{Resource: "runs", Verbs: []string{"get", "list"}},
				},
			},
			{
				Addon: "code",
				Group: codeGroup,
				Resources: []addon.UsedResource{
					{Resource: "repositories", Verbs: []string{"get", "list"}},
				},
			},
		},
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupAccounts(db),
			controllers.SetupContacts(),
			controllers.SetupDeals(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Pipeline", Path: "pipeline"},
				{DisplayName: "Accounts", Path: "accounts"},
				{DisplayName: "Contacts", Path: "contacts"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "accounts", PathTemplate: "accounts/{name}"},
				{Resource: "deals", PathTemplate: "deals/{name}"},
				{Resource: "contacts", PathTemplate: "contacts/{name}"},
			},
		},
	}
}
