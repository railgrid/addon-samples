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

// Railframe: a code-first React/TSX motion-graphics video studio add-on for
// Railgrid workspaces. It pairs simple-webapp React projects with a headless
// Playwright MCP browser instance for deterministic frame inspection, storyboard
// capture in Postgres, and client-side WebCodecs MP4 export in the console.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/controllers"
	"github.com/railgrid/addon-samples/addons/railframe/internal/appsclient"
	"github.com/railgrid/addon-samples/addons/railframe/internal/render"
	"github.com/railgrid/addon-samples/addons/railframe/migrations"
	"github.com/railgrid/addon-samples/addons/railframe/skills"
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

// portalDist is the built micro-frontend (portal/dist/main.js).
//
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
	videoProjects = railframev1alpha1.SchemeGroupVersion.WithResource("videoprojects")
	renderJobs    = railframev1alpha1.SchemeGroupVersion.WithResource("renderjobs")
)

func main() {
	db := database.New(database.Options{Migrations: migrations.Files()})
	renderer := render.NewPlaywrightMCPRenderer()
	addon.Main(definition(db, renderer))
}

func definition(db *database.DB, renderer render.Renderer) addon.Addon {
	if renderer == nil {
		renderer = render.NewPlaywrightMCPRenderer()
	}
	return addon.Addon{
		Name:        "railframe",
		Group:       railframev1alpha1.GroupName,
		Version:     railframev1alpha1.Version,
		AddToScheme: railframev1alpha1.AddToScheme,
		CRDs:        crds(),
		Skills:      skills.Files,
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Code-first React/TSX motion-graphics video studio: live preview, deterministic Playwright frame capture, storyboard history, and client-side MP4 export.",
			Logo:        addon.SVGLogo(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#8b6bff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" width="24" height="24"><rect x="2" y="4" width="20" height="16" rx="2" /><line x1="7" y1="4" x2="7" y2="20" /><line x1="17" y1="4" x2="17" y2="20" /><line x1="2" y1="9" x2="7" y2="9" /><line x1="2" y1="15" x2="7" y2="15" /><line x1="17" y1="9" x2="22" y2="9" /><line x1="17" y1="15" x2="22" y2="15" /><polygon points="10 9 15 12 10 15 10 9" /></svg>`),
		},
		Uses: []addon.Use{
			{
				Addon: "agents",
				Group: appsclient.AppsGroup,
				Resources: []addon.UsedResource{
					{Resource: "studios", Verbs: []string{"get", "list", "create"}},
					{Resource: "studios/create-project", Verbs: []string{"create"}},
					{Resource: "projects", Verbs: []string{"get", "list", "watch", "create", "update", "patch"}},
					{Resource: "projects/files", Verbs: []string{"get"}},
					{Resource: "projects/files-content", Verbs: []string{"get", "create", "update"}},
					{Resource: "projects/files-upload", Verbs: []string{"create"}},
					{Resource: "projects/sync-development", Verbs: []string{"create"}},
					{Resource: "projects/authorize-development-preview", Verbs: []string{"create"}},
				},
			},
			{
				Addon: "infrastructure",
				Group: appsclient.InfraGroup,
				Resources: []addon.UsedResource{
					{Resource: "instances", Verbs: []string{"get", "list", "watch", "create", "update", "delete"}},
					{Resource: "instances/access", Verbs: []string{"create"}},
					{Resource: "instances/proxy", Verbs: []string{"get", "create", "delete"}},
				},
			},
		},
		Verbs:     verbs(db, renderer),
		Endpoints: endpoints(db),
		Tools:     tools(db, renderer),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupVideoProjects(db, renderer),
			controllers.SetupRenderJobs(db, renderer),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Video projects", Path: "videoprojects"},
				{DisplayName: "Renders", Path: "renders"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "videoprojects", PathTemplate: "studio/{name}", FullBleed: true},
			},
		},
	}
}
