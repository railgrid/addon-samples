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

// The okrs add-on: standalone Objectives & Key Results (OKRs) with alignment
// trees, weighted rollups, cycle pace tracking, and immutable check-in history
// stored in PostgreSQL with forced row-level security.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/controllers"
	"github.com/railgrid/addon-samples/addons/okrs/migrations"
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
	cyclesGVR     = okrv1alpha1.SchemeGroupVersion.WithResource("cycles")
	objectivesGVR = okrv1alpha1.SchemeGroupVersion.WithResource("objectives")
	keyResultsGVR = okrv1alpha1.SchemeGroupVersion.WithResource("keyresults")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "okrs",
		Group:       okrv1alpha1.GroupName,
		Version:     okrv1alpha1.Version,
		AddToScheme: okrv1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Objectives & Key Results (OKRs): alignment trees, weighted rollups, cycle pace tracking, QBR readouts, and immutable check-in history with zero external SaaS keys.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "worksuite", Optional: true},
				{Name: "planner", Optional: true},
				{Name: "code", Optional: true},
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
				Addon: "planner",
				Group: plannerGroup,
				Resources: []addon.UsedResource{
					{Resource: "boards", Verbs: []string{"get", "list"}},
					{Resource: "issues", Verbs: []string{"get", "list"}},
				},
			},
			{
				Addon: "code",
				Group: codeGroup,
				Resources: []addon.UsedResource{
					{Resource: "repositories", Verbs: []string{"get", "list"}},
					{Resource: "pullrequests", Verbs: []string{"get", "list"}},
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
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupKeyResults(db),
			controllers.SetupObjectives(db),
			controllers.SetupCycles(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Alignment", Path: "alignment"},
				{DisplayName: "Cycles", Path: "cycles"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "objectives", PathTemplate: "objectives/{name}"},
			},
		},
	}
}
