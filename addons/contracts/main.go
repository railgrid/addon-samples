/*
Copyright 2026 The Railgrid Contributors.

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

// Package main wires the standalone contracts Railgrid add-on: contract
// templates, agreements, cryptographic SHA-256 tamper-evident signature chains,
// renewal risk tracking, MCP tools, and Console pages.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/contracts/controllers"
	"github.com/railgrid/addon-samples/addons/contracts/migrations"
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
	agreementsGVR = contractsv1alpha1.SchemeGroupVersion.WithResource("agreements")
	templatesGVR  = contractsv1alpha1.SchemeGroupVersion.WithResource("contracttemplates")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "contracts",
		Group:       contractsv1alpha1.GroupName,
		Version:     contractsv1alpha1.Version,
		AddToScheme: contractsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills(),
		Spec: extensionsv1alpha1.AddonSpec{
			DisplayName: "Contracts",
			Description: "Commercial contract lifecycle management with tamper-evident SHA-256 signature chains, renewal ACV-at-risk calendars, CRM/Invoicing correlation, Worksuite redline summaries, and Legal Deal-Desk Copilot.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "worksuite", Optional: true},
				{Name: "code", Optional: true},
				{Name: "agents", Optional: true},
			},
		},
		Uses: []addon.Use{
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
			controllers.SetupAgreements(db),
			controllers.SetupTemplates(),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Agreements", Path: "agreements"},
				{DisplayName: "Renewals & Templates", Path: "renewals"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "agreements", PathTemplate: "agreements/{name}"},
				{Resource: "contracttemplates", PathTemplate: "renewals/{name}"},
			},
		},
	}
}
