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

// The vendors add-on: a standalone SaaS vendor spend, contract renewal,
// compliance posture (SOC2, DPA, SSO), and security review registry with
// exact integer risk scoring and Postgres RLS-backed control assessments.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/controllers"
	"github.com/railgrid/addon-samples/addons/vendors/migrations"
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
	vendorsRes         = vendorsv1alpha1.SchemeGroupVersion.WithResource("vendors")
	securityReviewsRes = vendorsv1alpha1.SchemeGroupVersion.WithResource("securityreviews")
)

var platformRequires = []extensionsv1alpha1.AddonRequirement{
	{Name: "worksuite", Optional: true},
	{Name: "code", Optional: true},
	{Name: "agents", Optional: true},
}

var platformUses = []addon.Use{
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
}

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "vendors",
		Group:       vendorsv1alpha1.GroupName,
		Version:     vendorsv1alpha1.Version,
		AddToScheme: vendorsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			DisplayName: "Vendors",
			Description: "SaaS vendor spend, renewal radar, SOC 2/DPA compliance posture, deterministic risk scoring, and Worksuite Risk Memos.",
			Requires:    platformRequires,
		},
		Uses:      platformUses,
		Skills:    skills(),
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupVendors(db),
			controllers.SetupSecurityReviews(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Vendors", Path: "vendors"},
				{DisplayName: "Spend", Path: "spend"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "vendors", PathTemplate: "vendors/{name}"},
				{Resource: "securityreviews", PathTemplate: "reviews/{name}"},
			},
		},
	}
}
