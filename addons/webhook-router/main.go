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

// The webhook-router add-on: verifies, filters, stores, inspects, simulates,
// and replays inbound webhooks across bound Railgrid workspaces.
//
//	apis/v1alpha1/   WebhookEndpoint (cluster-scoped)
//	crds/            generated CRD YAML embedded into the binary
//	migrations/      workspace-scoped webhook_deliveries Postgres schema
//	verify/          constant-time HMAC-SHA256 verification and event filter
//	deliveries/      workspace-scoped SQL statements
//	controllers/     finalizer cleanup and Ready status reconciler
//	verbs.go         deliver, replay, simulate verbs on webhookendpoints
//	backend.go       GET /deliveries and GET /stats endpoints
//	tools.go         MCP tools with call.Allowed enforcement
//	portal/          console micro-frontend (Deliveries and Endpoints pages)
package main

import (
	"embed"
	"io/fs"

	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/install"
	webhookv1alpha1 "github.com/railgrid/addon-samples/addons/webhook-router/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/webhook-router/controllers"
	"github.com/railgrid/addon-samples/addons/webhook-router/migrations"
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

var webhookEndpoints = webhookv1alpha1.SchemeGroupVersion.WithResource("webhookendpoints")

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "webhook-router",
		Group:       webhookv1alpha1.GroupName,
		Version:     webhookv1alpha1.Version,
		AddToScheme: webhookv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Inbound webhook router with HMAC-SHA256 verification, event filtering, Postgres delivery history, replay, simulation, and MCP inspection tools.",
		},
		Claims: []install.Claim{
			{
				Group:       "",
				Resource:    "secrets",
				Verbs:       []string{"get"},
				MatchLabels: map[string]string{ownerLabelKey: ownerLabelValue},
			},
		},
		Verbs:        verbs(db),
		Endpoints:    endpoints(db),
		Tools:        tools(db),
		Controllers:  []func(mcmanager.Manager) error{controllers.SetupWebhookEndpoints(db)},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Deliveries", Path: "deliveries"},
				{DisplayName: "Endpoints", Path: "webhookendpoints"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "webhookendpoints", PathTemplate: "webhookendpoints/{name}"},
			},
		},
	}
}
