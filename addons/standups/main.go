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

// The standups add-on: async team check-ins and blocker radar.
//
//	apis/v1alpha1/   StandupTeam and CheckinPrompt CRDs
//	crds/            generated CustomResourceDefinitions
//	migrations/      standup_entries Postgres schema (RLS-scoped by workspace)
//	standups/        domain logic, exact integer math, Markdown/CSV, SQL store
//	controllers/     reconcilers and finalizer cleanup for both kinds
//	verbs.go         submit-checkin, escalate-blocker, resolve-blocker verbs
//	backend.go       overview, team-detail, blockers, digest, export endpoints
//	tools.go         MCP tools for assistants
//	main.go          add-on definition and entrypoint
//	portal/          Vue 3 micro-frontend embedded as portal/dist
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	standupsv1alpha1 "github.com/railgrid/addon-samples/addons/standups/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/standups/controllers"
	"github.com/railgrid/addon-samples/addons/standups/migrations"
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
	standupTeamsGVR   = standupsv1alpha1.SchemeGroupVersion.WithResource("standupteams")
	checkinPromptsGVR = standupsv1alpha1.SchemeGroupVersion.WithResource("checkinprompts")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "standups",
		Group:       standupsv1alpha1.GroupName,
		Version:     standupsv1alpha1.Version,
		AddToScheme: standupsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Async team check-ins, participation streaks, team mood tracking, blocker radar, and Markdown/CSV digests.",
		},
		Verbs:        verbs(db),
		Endpoints:    endpoints(db),
		Tools:        tools(db),
		Controllers:  []func(mcmanager.Manager) error{controllers.SetupStandupTeams(db), controllers.SetupCheckinPrompts(db)},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Standups", Path: "standups"},
				{DisplayName: "Blockers & Digest", Path: "blockers"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "standupteams", PathTemplate: "teams/{name}"},
				{Resource: "checkinprompts", PathTemplate: "prompts/{name}"},
			},
		},
	}
}
