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

// The observability add-on connects TelemetrySources (mock, Prometheus,
// Datadog) to Railgrid, syncs monitor state into workspace-scoped Postgres,
// provides approval-gated SilenceRequests, and exposes read/draft MCP tools.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/install"
	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/controllers"
	"github.com/railgrid/addon-samples/addons/observability/migrations"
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
	telemetrySources = obsv1alpha1.SchemeGroupVersion.WithResource("telemetrysources")
	silenceRequests  = obsv1alpha1.SchemeGroupVersion.WithResource("silencerequests")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "observability",
		Group:       obsv1alpha1.GroupName,
		Version:     obsv1alpha1.Version,
		AddToScheme: obsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Observability monitors, ad-hoc metrics/log queries (mock, Prometheus, Datadog), and approval-gated silence requests.",
		},
		Claims: []install.Claim{
			{
				Group:    "",
				Resource: "secrets",
				Verbs:    []string{"get"},
				MatchLabels: map[string]string{
					controllers.OwnerLabelKey: controllers.OwnerLabelValue,
				},
			},
		},
		Verbs:     verbs(),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupTelemetrySources(db),
			controllers.SetupSilenceRequests(),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Observability", Path: "observability"},
				{DisplayName: "Silences & Sources", Path: "silences"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "telemetrysources", PathTemplate: "telemetrysources/{name}"},
				{Resource: "silencerequests", PathTemplate: "silencerequests/{name}"},
			},
		},
	}
}
