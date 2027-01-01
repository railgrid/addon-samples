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
	"io/fs"
	"strings"
	"testing"

	"github.com/railgrid/addon-samples/addons/feedback-board/migrations"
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

	// Verify every platform Use has a matching Optional: true requirement.
	reqMap := map[string]bool{}
	for _, r := range def.Spec.Requires {
		reqMap[r.Name] = r.Optional
	}
	for _, use := range def.Uses {
		opt, ok := reqMap[use.Addon]
		if !ok {
			t.Fatalf("Use %q missing matching Spec.Requires entry", use.Addon)
		}
		if !opt {
			t.Fatalf("Spec.Requires entry %q must set Optional: true", use.Addon)
		}
	}

	// Verify embedded skill package exists with required YAML tags.
	data, err := fs.ReadFile(def.Skills, "feedback-triage/SKILL.md")
	if err != nil {
		t.Fatalf("missing embedded skill feedback-triage/SKILL.md: %v", err)
	}
	content := string(data)
	for _, tag := range []string{"feedback", "product", "roadmap"} {
		if !strings.Contains(content, "- "+tag) {
			t.Fatalf("feedback-triage/SKILL.md missing tag %q", tag)
		}
	}
}
