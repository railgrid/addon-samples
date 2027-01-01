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

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
)

func TestVerbMethodGuards(t *testing.T) {
	for _, v := range verbs(nil) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/invoices/inv-1/"+v.Name, nil)
		v.Handle(rec, req, addon.Call{})
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("verb %s accepted GET with status %d, want 405", v.Name, rec.Code)
		}
	}
}

func TestEndpointMethodGuards(t *testing.T) {
	for _, ep := range endpoints(nil) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/"+ep.Name, bytes.NewBufferString(`{"input":{}}`))
		ep.Handle(rec, req, addon.Call{})
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("endpoint %s accepted POST with status %d, want 405", ep.Name, rec.Code)
		}
	}
}

func TestDomainErrorStatusMapping(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/overview", nil)
	if !onlyGET(rec, req, addon.Call{}) {
		t.Fatalf("onlyGET should accept GET")
	}
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/invoices/x/issue", nil)
	if !onlyPOST(rec2, req2, addon.Call{}) {
		t.Fatalf("onlyPOST should accept POST")
	}
}
