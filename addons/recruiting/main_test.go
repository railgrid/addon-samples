/*
Copyright 2026 The Railgrid Contributors.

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
	"io/fs"
	"strings"
	"testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/recruiting/migrations"
)

func TestTheAddonInstalls(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
	if len(def.Verbs) != 4 {
		t.Fatalf("expected 4 verbs, got %d", len(def.Verbs))
	}
	if len(def.Endpoints) != 5 {
		t.Fatalf("expected 5 endpoints, got %d", len(def.Endpoints))
	}
	if len(def.Tools) != 9 {
		t.Fatalf("expected 9 MCP tools, got %d", len(def.Tools))
	}
	if def.Skills == nil {
		t.Fatal("expected embedded Skills FS to be wired")
	}
	raw, err := fs.ReadFile(def.Skills, "recruiting-ops/SKILL.md")
	if err != nil {
		t.Fatalf("reading recruiting-ops/SKILL.md: %v", err)
	}
	if !strings.Contains(string(raw), "tags: [recruiting, hiring, ats, interviews]") {
		t.Fatalf("SKILL.md missing expected tags frontmatter: %s", raw)
	}
	if len(def.Spec.Requires) != len(def.Uses) {
		t.Fatalf("expected %d optional requires matching Uses, got %d", len(def.Uses), len(def.Spec.Requires))
	}
	for _, req := range def.Spec.Requires {
		if !req.Optional {
			t.Fatalf("platform dependency %q must be Optional: true", req.Name)
		}
	}
}
