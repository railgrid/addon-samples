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

// The feedback-board add-on: a standalone Canny / Productboard / Featurebase
// replacement on Railgrid with zero external SaaS keys.
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/feedback-board/controllers"
	"github.com/railgrid/addon-samples/addons/feedback-board/migrations"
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
	feedbackBoardsGVR  = feedbackv1alpha1.SchemeGroupVersion.WithResource("feedbackboards")
	featureRequestsGVR = feedbackv1alpha1.SchemeGroupVersion.WithResource("featurerequests")
	changelogGVR       = feedbackv1alpha1.SchemeGroupVersion.WithResource("changelogentries")
)

var platformRequires = []extensionsv1alpha1.AddonRequirement{
	{Name: "factory", Optional: true},
	{Name: "planner", Optional: true},
	{Name: "worksuite", Optional: true},
	{Name: "code", Optional: true},
	{Name: "agents", Optional: true},
}

var platformUses = []addon.Use{
	{
		Addon: "factory",
		Group: "factory.providers.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "pipelines", Verbs: []string{"get", "list"}},
			{Resource: "workitems", Verbs: []string{"get", "list", "create"}},
		},
	},
	{
		Addon: "planner",
		Group: "planner.providers.railgrid.ai",
		Resources: []addon.UsedResource{
			{Resource: "boards", Verbs: []string{"get", "list"}},
			{Resource: "issues", Verbs: []string{"get", "list"}},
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
		Name:        "feedback-board",
		Group:       feedbackv1alpha1.GroupName,
		Version:     feedbackv1alpha1.Version,
		AddToScheme: feedbackv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			DisplayName: "Feedback Board",
			Description: "Self-hosted product feedback boards, ARR-weighted feature request voting, roadmap Kanban, changelog, and deep Railgrid platform integrations.",
			Requires:    platformRequires,
		},
		Uses:      platformUses,
		Skills:    skills(),
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupBoards(db),
			controllers.SetupRequests(db),
			controllers.SetupChangelog(),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Leaderboard", Path: "leaderboard"},
				{DisplayName: "Roadmap", Path: "roadmap"},
				{DisplayName: "Boards", Path: "boards"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "featurerequests", PathTemplate: "requests/{name}"},
			},
		},
	}
}
