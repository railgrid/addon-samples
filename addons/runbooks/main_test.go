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
	"github.com/railgrid/addon-samples/addons/runbooks/migrations"
)

func TestTheAddonInstalls(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
	if len(def.Tools) != 10 {
		t.Fatalf("expected 10 MCP tools, got %d", len(def.Tools))
	}
	if len(def.Verbs) != 6 {
		t.Fatalf("expected 6 verbs, got %d", len(def.Verbs))
	}
	if len(def.Endpoints) != 5 {
		t.Fatalf("expected 5 endpoints, got %d", len(def.Endpoints))
	}
	if def.Skills == nil {
		t.Fatal("expected embedded Skills FS to be wired on Addon.Skills")
	}
	if _, err := def.Skills.Open("runbook-ops/SKILL.md"); err != nil {
		t.Fatalf("expected skills/runbook-ops/SKILL.md to be embedded: %v", err)
	}
	if len(def.Uses) != 6 {
		t.Fatalf("expected 6 optional platform Uses, got %d", len(def.Uses))
	}
	if len(def.Spec.Requires) != 6 {
		t.Fatalf("expected 6 optional Spec.Requires entries, got %d", len(def.Spec.Requires))
	}
	reqByName := map[string]bool{}
	for _, req := range def.Spec.Requires {
		if !req.Optional {
			t.Fatalf("Spec.Requires entry %q must be Optional: true", req.Name)
		}
		reqByName[req.Name] = true
	}
	for _, use := range def.Uses {
		if !reqByName[use.Addon] {
			t.Fatalf("Uses entry %q has no matching Optional: true entry in Spec.Requires", use.Addon)
		}
	}
}
