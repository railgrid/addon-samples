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

// The market-radar add-on monitors competitor, ecosystem, release, and
// industry feeds (RSS 2.0, Atom, webpage diffs, and deterministic mock demo
// sources) into a workspace-scoped Postgres table and serves cross-source
// search, digests, and MCP tools.
//
//	GET  /clusters/<workspace>/apis/radar.samples.railgrid.ai/v1alpha1/items?category=&source=&q=&sinceDays=7
//	GET  /clusters/<workspace>/apis/radar.samples.railgrid.ai/v1alpha1/digest?sinceDays=7
//	POST /clusters/<workspace>/apis/radar.samples.railgrid.ai/v1alpha1/watchsources/<name>/poll-now
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	radarv1alpha1 "github.com/railgrid/addon-samples/addons/market-radar/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/market-radar/controllers"
	"github.com/railgrid/addon-samples/addons/market-radar/migrations"
	"github.com/railgrid/addon-samples/addons/market-radar/radar"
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

var watchSources = radarv1alpha1.SchemeGroupVersion.WithResource("watchsources")

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

// definition is the add-on value consumed by both main and main_test.go.
func definition(db *database.DB) addon.Addon {
	fetcher := radar.NewFetcher()
	return addon.Addon{
		Name:        "market-radar",
		Group:       radarv1alpha1.GroupName,
		Version:     radarv1alpha1.Version,
		AddToScheme: radarv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Monitor competitor, ecosystem, release, and industry feeds (RSS, Atom, webpage diffs, or mock demos) with cross-source search, digests, and MCP tools.",
		},
		Verbs:        verbs(db, fetcher),
		Endpoints:    endpoints(db),
		Tools:        tools(db, fetcher),
		Controllers:  []func(mcmanager.Manager) error{controllers.SetupWatchSources(db, fetcher)},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Feed & Digest", Path: "digest"},
				{DisplayName: "Watch Sources", Path: "sources"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "watchsources", PathTemplate: "sources/{name}"},
			},
		},
	}
}
