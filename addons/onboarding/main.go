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

// The onboarding add-on: reusable employee, customer, contractor, and partner
// onboarding playbooks with materialized checklists, overdue tracking, and
// phase progress in Postgres.
//
//	apis/v1alpha1/   OnboardingPlan and OnboardingJourney CRDs
//	crds/            generated CustomResourceDefinitions
//	migrations/      Postgres schema (onboarding_tasks with forced RLS)
//	onboarding/      pure integer math, CSV export, and Postgres store
//	controllers/     reconcilers syncing status and cleaning up deleted rows
//	verbs.go         start-journey, update-task, reassign-task, set-journey-state
//	backend.go       overview, journey-detail, tasks, export endpoints
//	tools.go         7 MCP tools enforcing RBAC via call.Allowed
//	portal/          Violet Circuit console micro-frontend
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/controllers"
	"github.com/railgrid/addon-samples/addons/onboarding/migrations"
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
	plansGVR    = onboardingv1alpha1.SchemeGroupVersion.WithResource("onboardingplans")
	journeysGVR = onboardingv1alpha1.SchemeGroupVersion.WithResource("onboardingjourneys")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "onboarding",
		Group:       onboardingv1alpha1.GroupName,
		Version:     onboardingv1alpha1.Version,
		AddToScheme: onboardingv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			DisplayName: "Onboarding",
			Description: "Employee, customer, contractor, and partner onboarding playbooks with phased checklists, due-date offsets, overdue tracking, Worksuite welcome packets, and dev sandbox provisioning.",
			Requires: []extensionsv1alpha1.AddonRequirement{
				{Name: "infrastructure", Optional: true},
				{Name: "code", Optional: true},
				{Name: "worksuite", Optional: true},
				{Name: "planner", Optional: true},
				{Name: "agents", Optional: true},
			},
		},
		Uses: []addon.Use{
			{
				Addon: "infrastructure",
				Group: "infrastructure.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "templates", Verbs: []string{"get", "list"}},
					{Resource: "instances", Verbs: []string{"get", "list", "create"}},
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
				Addon: "planner",
				Group: "planner.providers.railgrid.ai",
				Resources: []addon.UsedResource{
					{Resource: "boards", Verbs: []string{"get", "list"}},
					{Resource: "issues", Verbs: []string{"get", "list"}},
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
		Skills:       skills(),
		Verbs:        verbs(db),
		Endpoints:    endpoints(db),
		Tools:        tools(db),
		Controllers:  []func(mcmanager.Manager) error{controllers.SetupPlans(), controllers.SetupJourneys(db)},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Journeys", Path: "journeys"},
				{DisplayName: "Playbooks", Path: "plans"},
				{DisplayName: "Task queue", Path: "tasks"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "onboardingjourneys", PathTemplate: "journeys/{name}"},
				{Resource: "onboardingplans", PathTemplate: "plans/{name}"},
			},
		},
	}
}
