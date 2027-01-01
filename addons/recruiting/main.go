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

// The recruiting add-on: standalone applicant tracking & structured interview
// scorecards powered by cluster-scoped CRDs (JobOpening, Candidate) and
// workspace-isolated Postgres storage with forced row-level security.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/recruiting/controllers"
	"github.com/railgrid/addon-samples/addons/recruiting/migrations"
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
	jobOpeningsRes = recruitingv1alpha1.SchemeGroupVersion.WithResource("jobopenings")
	candidatesRes  = recruitingv1alpha1.SchemeGroupVersion.WithResource("candidates")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "recruiting",
		Group:       recruitingv1alpha1.GroupName,
		Version:     recruitingv1alpha1.Version,
		AddToScheme: recruitingv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			DisplayName: "Recruiting",
			Description: "Applicant tracking, stage funnel analytics, structured interview scorecards, Worksuite interview packets, Scheduler bookings, and Onboarding handoffs.",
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
		Skills:    skills(),
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupJobOpenings(db),
			controllers.SetupCandidates(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Pipeline", Path: "pipeline"},
				{DisplayName: "Job Openings", Path: "jobs"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "candidates", PathTemplate: "candidates/{name}"},
				{Resource: "jobopenings", PathTemplate: "jobs/{name}"},
			},
		},
	}
}
