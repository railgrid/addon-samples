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
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/railgrid/addon-samples/addons/surveys/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func TestTheAddonInstalls(t *testing.T) {
	if _, err := definition(database.New(database.Options{Migrations: migrations.Files()})).Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
}

func TestMethodGuards(t *testing.T) {
	db := database.New(database.Options{Migrations: migrations.Files()})
	def := definition(db)
	if len(def.Verbs) != 4 {
		t.Fatalf("expected 4 verbs, got %d", len(def.Verbs))
	}
	for _, v := range def.Verbs {
		req := httptest.NewRequest(http.MethodGet, "/"+v.Name, nil)
		rec := httptest.NewRecorder()
		v.Handle(rec, req, addon.Call{})
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("verb %s accepted GET with %d, want 405", v.Name, rec.Code)
		}
	}
	if len(def.Endpoints) != 3 {
		t.Fatalf("expected 3 endpoints, got %d", len(def.Endpoints))
	}
	for _, ep := range def.Endpoints {
		req := httptest.NewRequest(http.MethodPost, "/"+ep.Name, bytes.NewBufferString(`{}`))
		rec := httptest.NewRecorder()
		ep.Handle(rec, req, addon.Call{})
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("endpoint %s accepted POST with %d, want 405", ep.Name, rec.Code)
		}
	}
	if len(def.Tools) != 7 {
		t.Fatalf("expected 7 MCP tools, got %d", len(def.Tools))
	}
}
