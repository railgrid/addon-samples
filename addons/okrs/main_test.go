/*
Copyright 2026 The Railgrid Contrib Authors.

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
	"github.com/railgrid/addon-samples/addons/okrs/migrations"
)

func TestTheAddonInstalls(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
	if def.Skills == nil {
		t.Fatalf("expected embedded Skills FS to be wired on Addon.Skills")
	}
	reqMap := map[string]bool{}
	for _, r := range def.Spec.Requires {
		if !r.Optional {
			t.Fatalf("platform dependency %q must have Optional: true", r.Name)
		}
		reqMap[r.Name] = true
	}
	for _, use := range def.Uses {
		if !reqMap[use.Addon] {
			t.Fatalf("Uses entry %q missing matching Optional requirement in Spec.Requires", use.Addon)
		}
	}
}
