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

	"github.com/railgrid/addon-samples/addons/changelog/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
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
	if len(def.Endpoints) != 4 {
		t.Fatalf("expected 4 endpoints, got %d", len(def.Endpoints))
	}
	if len(def.Tools) != 11 {
		t.Fatalf("expected 11 MCP tools, got %d", len(def.Tools))
	}
	if len(def.Uses) != 4 {
		t.Fatalf("expected 4 optional platform Uses, got %d", len(def.Uses))
	}
	if def.Skills == nil {
		t.Fatal("expected embedded Skills FS to be wired")
	}
}

func TestMethodEnforcement(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	for _, ep := range def.Endpoints {
		req := httptest.NewRequest(http.MethodPost, "/"+ep.Name, nil)
		rec := httptest.NewRecorder()
		ep.Handle(rec, req, addon.Call{})
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("endpoint %s accepted POST with %d, want 405", ep.Name, rec.Code)
		}
	}
	for _, v := range def.Verbs {
		req := httptest.NewRequest(http.MethodGet, "/"+v.Resource+"/"+v.Name, nil)
		rec := httptest.NewRecorder()
		v.Handle(rec, req, addon.Call{})
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("verb %s/%s accepted GET with %d, want 405", v.Resource, v.Name, rec.Code)
		}
	}
}

func TestInputEnvelopeDecode(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{"emoji":"rocket","mode":"toggle"}}`))
	var in struct {
		Emoji string `json:"emoji"`
		Mode  string `json:"mode"`
	}
	if err := addon.Input(req, &in); err != nil {
		t.Fatalf("addon.Input failed: %v", err)
	}
	if in.Emoji != "rocket" || in.Mode != "toggle" {
		t.Fatalf("unexpected decoded input: %+v", in)
	}
}
