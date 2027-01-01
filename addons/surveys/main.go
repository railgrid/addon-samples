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

// addon-surveys is a standalone NPS, CSAT, and CES survey platform for
// Railgrid workspaces with zero external SaaS keys.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/surveys/controllers"
	"github.com/railgrid/addon-samples/addons/surveys/migrations"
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
	surveysResource   = surveysv1alpha1.SchemeGroupVersion.WithResource("surveys")
	campaignsResource = surveysv1alpha1.SchemeGroupVersion.WithResource("campaigns")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "surveys",
		Group:       surveysv1alpha1.GroupName,
		Version:     surveysv1alpha1.Version,
		AddToScheme: surveysv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Standalone NPS, CSAT, and CES surveys, campaigns, verbatim feedback tagging, and CSV exports.",
		},
		Verbs:        verbs(db),
		Endpoints:    endpoints(db),
		Tools:        tools(db),
		Controllers:  []func(mcmanager.Manager) error{controllers.SetupSurveys(db), controllers.SetupCampaigns(db)},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Surveys", Path: "surveys"},
				{DisplayName: "Campaigns", Path: "campaigns"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "surveys", PathTemplate: "surveys/{name}"},
			},
		},
	}
}
