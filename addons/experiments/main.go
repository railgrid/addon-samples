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

// The experiments add-on: a flagship A/B experimentation, deterministic
// SHA-256 traffic bucketing, frequentist statistical analysis, and Railgrid
// platform integration suite (Statsig / GrowthBook / Optimizely replacement).
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/controllers"
	"github.com/railgrid/addon-samples/addons/experiments/migrations"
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

//go:embed all:skills
var skillFiles embed.FS

func skills() fs.FS {
	files, err := fs.Sub(skillFiles, "skills")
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
	experimentsRes = experimentsv1alpha1.SchemeGroupVersion.WithResource("experiments")
	metricsRes     = experimentsv1alpha1.SchemeGroupVersion.WithResource("metricdefinitions")
)

var platformRequires = []extensionsv1alpha1.AddonRequirement{
	{Name: "semantic-ai", Optional: true},
	{Name: "data-warehouse", Optional: true},
	{Name: "worksuite", Optional: true},
	{Name: "code", Optional: true},
	{Name: "factory", Optional: true},
	{Name: "agents", Optional: true},
}

var platformUses = []addon.Use{
	{
		Addon: "semantic-ai",
		Group: "semantic-ai.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "semanticmodels", Verbs: []string{"get", "list"}},
			{Resource: "semanticmodels/describe-model", Verbs: []string{"create"}},
			{Resource: "semanticmodels/generate-sql", Verbs: []string{"create"}},
			{Resource: "semanticmodels/search-semantics", Verbs: []string{"create"}},
		},
	},
	{
		Addon: "data-warehouse",
		Group: "data-warehouse.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "warehouses", Verbs: []string{"get", "list"}},
			{Resource: "tables", Verbs: []string{"get", "list"}},
			{Resource: "tables/query-table", Verbs: []string{"create"}},
			{Resource: "tables/execute-sql", Verbs: []string{"create"}},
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
}

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "experiments",
		Group:       experimentsv1alpha1.GroupName,
		Version:     experimentsv1alpha1.Version,
		AddToScheme: experimentsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Flagship A/B testing & experimentation platform with deterministic SHA-256 bucketing, frequentist z-test & 95% CI forest plots, SRM alerts, power sizing, and deep Railgrid platform integrations.",
			Requires:    platformRequires,
		},
		Uses:         platformUses,
		Skills:       skills(),
		Verbs:        verbs(db),
		Endpoints:    endpoints(db),
		Tools:        tools(db),
		Controllers:  []func(mcmanager.Manager) error{controllers.SetupExperiments(db), controllers.SetupMetrics()},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Experiments", Path: "experiments"},
				{DisplayName: "Metrics", Path: "metrics"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "experiments", PathTemplate: "experiments/{name}"},
			},
		},
	}
}
