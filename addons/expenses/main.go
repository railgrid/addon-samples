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

// The expenses add-on: standalone expense management, policy enforcement,
// approval workflows, reimbursements, and spend analytics on Railgrid with
// zero external SaaS keys.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/expenses/controllers"
	"github.com/railgrid/addon-samples/addons/expenses/migrations"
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

func embeddedSkills() fs.FS {
	files, err := fs.Sub(skillFiles, "skills")
	if err != nil {
		panic(err)
	}
	return files
}

var (
	expensePolicies = expensesv1alpha1.SchemeGroupVersion.WithResource("expensepolicies")
	expenseReports  = expensesv1alpha1.SchemeGroupVersion.WithResource("expensereports")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "expenses",
		Group:       expensesv1alpha1.GroupName,
		Version:     expensesv1alpha1.Version,
		AddToScheme: expensesv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Standalone expense management: policies, reports, line items, receipt tracking, approvals, reimbursements, and spend analytics.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "worksuite", Optional: true},
				{Name: "agents", Optional: true},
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
		},
		Skills:       embeddedSkills(),
		Verbs:        verbs(db),
		Endpoints:    endpoints(db),
		Tools:        tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupReports(db),
			controllers.SetupPolicies(),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Reports", Path: "reports"},
				{DisplayName: "Policies", Path: "policies"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "expensereports", PathTemplate: "reports/{name}"},
				{Resource: "expensepolicies", PathTemplate: "policies/{name}"},
			},
		},
	}
}
