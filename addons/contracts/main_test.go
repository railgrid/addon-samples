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

	"github.com/railgrid/addon-samples/addons/contracts/migrations"
)

func TestTheAddonInstalls(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
}

func TestOptionalPlatformUsesAndEmbeddedSkill(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))

	if len(def.Uses) != 3 {
		t.Fatalf("expected 3 optional Uses (worksuite, code, agents), got %d", len(def.Uses))
	}
	if len(def.Claims) != 0 {
		t.Fatalf("expected 0 duplicate Claims (all external groups declared in Uses), got %d", len(def.Claims))
	}

	reqOptional := map[string]bool{}
	for _, r := range def.Spec.Requires {
		reqOptional[r.Name] = r.Optional
	}
	for _, u := range def.Uses {
		opt, ok := reqOptional[u.Addon]
		if !ok || !opt {
			t.Fatalf("Uses entry %q must have {Name: %q, Optional: true} in Spec.Requires", u.Addon, u.Addon)
		}
	}

	if def.Skills == nil {
		t.Fatal("Addon.Skills must be wired to embedded skills/")
	}
	raw, err := fs.ReadFile(def.Skills, "contract-ops/SKILL.md")
	if err != nil {
		t.Fatalf("read embedded skill: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"name: contract-ops", "tags: [contracts, legal, renewals, clm]", "publish_redline_doc", "get_integrations"} {
		if !strings.Contains(text, want) {
			t.Fatalf("embedded SKILL.md missing %q", want)
		}
	}
}
