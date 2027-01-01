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

// The analytics add-on: product analytics sources (mock, PostHog, Mixpanel),
// saved trend/funnel/retention insights, workspace-scoped Postgres snapshots,
// an interactive query builder, and MCP tools for workspace assistants.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/install"

	analyticsv1alpha1 "github.com/railgrid/addon-samples/addons/analytics/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/analytics/controllers"
	"github.com/railgrid/addon-samples/addons/analytics/insights"
	"github.com/railgrid/addon-samples/addons/analytics/migrations"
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

var (
	analyticsSources = analyticsv1alpha1.SchemeGroupVersion.WithResource("analyticssources")
	savedInsights    = analyticsv1alpha1.SchemeGroupVersion.WithResource("savedinsights")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

// definition is the add-on: everything it is, in one value.
func definition(db *database.DB) addon.Addon {
	store := insights.PostgresStore{}
	return addon.Addon{
		Name:        "analytics",
		Group:       analyticsv1alpha1.GroupName,
		Version:     analyticsv1alpha1.Version,
		AddToScheme: analyticsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Product analytics sources (mock, PostHog, Mixpanel), saved trend/funnel/retention insights, and historical KPI snapshots.",
		},
		Claims: []install.Claim{
			{
				Group:       "",
				Resource:    "secrets",
				Verbs:       []string{"get"},
				MatchLabels: map[string]string{"railgrid.ai/owner": "analytics"},
			},
		},
		Verbs:     verbs(db),
		Endpoints: endpoints(db, store),
		Tools:     tools(db, store),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupAnalyticsSources(),
			controllers.SetupSavedInsights(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Insights", Path: "insights"},
				{DisplayName: "Sources", Path: "sources"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "analyticssources", PathTemplate: "sources/{name}"},
				{Resource: "savedinsights", PathTemplate: "insights/{name}"},
			},
		},
	}
}
