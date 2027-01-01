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

	"github.com/railgrid/addon-samples/addons/invoicing/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func TestTheAddonInstalls(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
	if len(def.Verbs) != 6 {
		t.Fatalf("expected 6 verbs, got %d", len(def.Verbs))
	}
	if len(def.Tools) != 9 {
		t.Fatalf("expected 9 MCP tools, got %d", len(def.Tools))
	}
	if len(def.Endpoints) < 5 {
		t.Fatalf("expected at least 5 endpoints, got %d", len(def.Endpoints))
	}
	if def.Skills == nil {
		t.Fatalf("expected embedded skills FS")
	}
	if len(def.Uses) != 2 {
		t.Fatalf("expected 2 optional platform Uses (worksuite, agents), got %d", len(def.Uses))
	}
	for _, u := range def.Uses {
		foundOpt := false
		for _, r := range def.Spec.Requires {
			if r.Name == u.Addon && r.Optional {
				foundOpt = true
			}
		}
		if !foundOpt {
			t.Fatalf("Use %q must have {Name: %q, Optional: true} in Spec.Requires", u.Addon, u.Addon)
		}
	}
}
