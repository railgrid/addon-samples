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

	"github.com/railgrid/addon-samples/addons/uptime/migrations"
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
	if len(def.Verbs) != 7 {
		t.Fatalf("expected 7 verbs, got %d", len(def.Verbs))
	}
	if len(def.Endpoints) != 4 {
		t.Fatalf("expected 4 endpoints, got %d", len(def.Endpoints))
	}
	if len(def.Tools) != 10 {
		t.Fatalf("expected 10 tools, got %d", len(def.Tools))
	}
	if def.Skills == nil {
		t.Fatal("expected embedded Skills FS to be wired on Addon.Skills")
	}
	wantOptional := map[string]bool{
		"edges":          false,
		"infrastructure": false,
		"worksuite":      false,
		"factory":        false,
		"agents":         false,
	}
	for _, req := range def.Spec.Requires {
		if _, ok := wantOptional[req.Name]; ok {
			if !req.Optional {
				t.Fatalf("Spec.Requires entry %q must have Optional: true", req.Name)
			}
			wantOptional[req.Name] = true
		}
	}
	for name, seen := range wantOptional {
		if !seen {
			t.Fatalf("missing Optional Spec.Requires entry %q", name)
		}
	}
	if len(def.Uses) != 5 {
		t.Fatalf("expected 5 Uses entries, got %d", len(def.Uses))
	}
}
