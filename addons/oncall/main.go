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

// The oncall add-on: incident response, provider connections, workspace-scoped
// timeline events, lifecycle verbs, backend endpoints, MCP tools, and console pages.
//
//	apis/v1alpha1/   OnCallConnection and Incident CRDs (oncall.samples.railgrid.ai/v1alpha1)
//	crds/            generated CustomResourceDefinitions embedded into the binary
//	migrations/      workspace-scoped Postgres schema (incident_timeline)
//	providers/       mock, PagerDuty v2 REST, and Grafana OnCall clients
//	incidents/       lifecycle state machine, summary aggregation, postmortem formatter
//	timeline/        workspace-scoped Postgres queries for incident_timeline
//	controllers/     OnCallConnection (RequeueAfter sync) and Incident (finalizer cleanup)
//	verbs.go         ack, escalate, resolve, add-note verbs on incidents
//	backend.go       workspace-scoped GET /timeline and GET /summary endpoints
//	tools.go         authorized MCP tools for assistant-driven incident response
//	portal/          micro-frontend pages in the Railgrid console (Incidents, Connections)
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/edges"
	"github.com/railgrid/railgrid/pkg/addons/sdk/install"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/controllers"
	"github.com/railgrid/addon-samples/addons/oncall/migrations"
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
	incidentsGVR         = oncallv1alpha1.SchemeGroupVersion.WithResource("incidents")
	onCallConnectionsGVR = oncallv1alpha1.SchemeGroupVersion.WithResource("oncallconnections")
)

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

// definition describes the complete oncall add-on.
func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "oncall",
		Group:       oncallv1alpha1.GroupName,
		Version:     oncallv1alpha1.Version,
		AddToScheme: oncallv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "On-call incident response, timeline tracking, provider connections (mock, PagerDuty, Grafana OnCall), and assistant-driven postmortems.",
		},
		Claims: []install.Claim{
			{
				Group:       "",
				Resource:    "secrets",
				Verbs:       []string{"get", "list", "watch"},
				MatchLabels: map[string]string{oncallv1alpha1.SecretOwnerLabel: oncallv1alpha1.SecretOwnerValue},
			},
		},
		Uses:      []addon.Use{edges.UseKubernetesClusters()},
		Verbs:     verbs(db),
		Endpoints: endpoints(db),
		Tools:     tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupOnCallConnections(),
			controllers.SetupIncidents(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Incidents", Path: "incidents"},
				{DisplayName: "Connections", Path: "connections"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: incidentsGVR.Resource, PathTemplate: "incidents/{name}"},
				{Resource: onCallConnectionsGVR.Resource, PathTemplate: "connections/{name}"},
			},
		},
	}
}
