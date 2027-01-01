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

// The timeoff add-on: standalone PTO, leave balances, and team OOO calendar.
//
//	apis/v1alpha1/   LeavePolicy and EmployeeBalance cluster-scoped CRDs
//	crds/            generated CustomResourceDefinitions embedded into the binary
//	migrations/      Postgres schema (leave_requests, leave_ledger) with RLS
//	timeoff/         exact integer-hour math, advisory-locked store, CSV exporter
//	controllers/     reconcilers and finalizers for LeavePolicy and EmployeeBalance
//	backend.go       verbs (request-leave, decide-leave, cancel-leave, adjust-balance)
//	                 and endpoints (overview, employee-detail, calendar, export)
//	tools.go         7 MCP tools for assistant integration
//	portal/          Violet Circuit micro-frontend pages (make portal)
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	timeoffv1alpha1 "github.com/railgrid/addon-samples/addons/timeoff/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/timeoff/controllers"
	"github.com/railgrid/addon-samples/addons/timeoff/migrations"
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
	leavePoliciesGVR    = timeoffv1alpha1.SchemeGroupVersion.WithResource("leavepolicies")
	employeeBalancesGVR = timeoffv1alpha1.SchemeGroupVersion.WithResource("employeebalances")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "timeoff",
		Group:       timeoffv1alpha1.GroupName,
		Version:     timeoffv1alpha1.Version,
		AddToScheme: timeoffv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Standalone PTO, leave balances, approval workflows, immutable balance ledger, and team OOO calendar with department conflict detection.",
		},
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupLeavePolicies(db),
			controllers.SetupEmployeeBalances(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Time Off", Path: "timeoff"},
				{DisplayName: "Team Calendar", Path: "calendar"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "employeebalances", PathTemplate: "employees/{name}"},
			},
		},
	}
}
