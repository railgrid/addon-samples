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

package main

import (
	"testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/error-triage/controllers"
	"github.com/railgrid/addon-samples/addons/error-triage/migrations"
	"github.com/railgrid/addon-samples/addons/error-triage/providers"
)

func TestTheAddonInstalls(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}), providers.DefaultRegistry())
	if _, err := def.Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}

	// Ensure core secrets claim is narrowed by owner label.
	foundSecretsClaim := false
	for _, c := range def.Claims {
		if c.Group == "" && c.Resource == "secrets" {
			foundSecretsClaim = true
			if c.MatchLabels[controllers.SecretOwnerLabel] != controllers.SecretOwnerValue {
				t.Fatalf("secrets claim missing required matchLabel %s=%s: %+v",
					controllers.SecretOwnerLabel, controllers.SecretOwnerValue, c.MatchLabels)
			}
		}
	}
	if !foundSecretsClaim {
		t.Fatal("expected core secrets claim with owner MatchLabels")
	}

	// Verify expected verbs are declared on errorissues.
	wantVerbs := map[string]bool{
		"assign":     false,
		"resolve":    false,
		"ignore":     false,
		"reopen":     false,
		"triage-log": false,
	}
	for _, v := range def.Verbs {
		if v.Resource == "errorissues" {
			if _, ok := wantVerbs[v.Name]; ok {
				wantVerbs[v.Name] = true
			}
			if v.Name == "triage-log" && !v.ReadOnly {
				t.Fatal("triage-log verb must be ReadOnly")
			}
		}
	}
	for name, seen := range wantVerbs {
		if !seen {
			t.Fatalf("missing verb %q on errorissues", name)
		}
	}

	// Verify expected MCP tools exist.
	wantTools := map[string]bool{
		"list_open_errors": false,
		"get_error_detail": false,
		"triage_error":     false,
		"resolve_error":    false,
	}
	for _, tool := range def.Tools {
		if _, ok := wantTools[tool.Name]; ok {
			wantTools[tool.Name] = true
		}
	}
	for name, seen := range wantTools {
		if !seen {
			t.Fatalf("missing MCP tool %q", name)
		}
	}
}
