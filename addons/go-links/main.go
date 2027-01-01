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

// The go-links add-on: a standalone GoLinks / Bitly / Dub replacement with
// zero external SaaS keys. It stores ShortLink and LinkCollection objects in
// kcp and click analytics in PostgreSQL with workspace row-level security.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	golinksv1alpha1 "github.com/railgrid/addon-samples/addons/go-links/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/go-links/controllers"
	"github.com/railgrid/addon-samples/addons/go-links/migrations"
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
	shortLinksGVR      = golinksv1alpha1.SchemeGroupVersion.WithResource("shortlinks")
	linkCollectionsGVR = golinksv1alpha1.SchemeGroupVersion.WithResource("linkcollections")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "go-links",
		Group:       golinksv1alpha1.GroupName,
		Version:     golinksv1alpha1.Version,
		AddToScheme: golinksv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			DisplayName: "Go Links",
			Description: "Internal short links (go/<slug>), collections, instant slug lookup, and click analytics with zero external SaaS keys.",
		},
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupShortLinks(db),
			controllers.SetupLinkCollections(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Go Links", Path: "links"},
				{DisplayName: "Analytics", Path: "analytics"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "shortlinks", PathTemplate: "links/{name}"},
				{Resource: "linkcollections", PathTemplate: "analytics?collection={name}"},
			},
		},
	}
}
