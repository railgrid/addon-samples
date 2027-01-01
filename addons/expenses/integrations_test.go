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
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apiserver/pkg/authentication/user"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/expenses/expenses"
	"github.com/railgrid/addon-samples/addons/expenses/migrations"
)

func allowAll(_ context.Context, _ authorizationv1.ResourceAttributes) (bool, error) {
	return true, nil
}

func denyAll(_ context.Context, _ authorizationv1.ResourceAttributes) (bool, error) {
	return false, nil
}

func TestOptionalUsesAndSkillsManifest(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}
	if len(def.Uses) != 2 {
		t.Fatalf("expected 2 Uses entries (worksuite, agents), got %d", len(def.Uses))
	}
	reqByName := map[string]bool{}
	for _, r := range def.Spec.Requires {
		reqByName[r.Name] = r.Optional
	}
	for _, use := range def.Uses {
		opt, ok := reqByName[use.Addon]
		if !ok || !opt {
			t.Fatalf("Use %q must have matching Spec.Requires{Name: %q, Optional: true}", use.Addon, use.Addon)
		}
	}
	data, err := def.Skills.Open("expense-ops/SKILL.md")
	if err != nil {
		t.Fatalf("embedded skill expense-ops/SKILL.md missing: %v", err)
	}
	defer func() { _ = data.Close() }()
	raw, err := io.ReadAll(data)
	if err != nil {
		t.Fatalf("reading SKILL.md: %v", err)
	}
	content := string(raw)
	for _, want := range []string{"name: expense-ops", "expenses", "finance", "spend", "policy"} {
		if !strings.Contains(content, want) {
			t.Errorf("SKILL.md missing %q", want)
		}
	}
}

func newFakeWorkspace(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	_ = expensesv1alpha1.AddToScheme(scheme)
	listKinds := map[schema.GroupVersionResource]string{
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		agentsGVR:             "AgentList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds, objs...)
}

func testEndpoint(name string, db *database.DB) addon.Endpoint {
	for _, ep := range endpoints(db) {
		if ep.Name == name {
			return ep
		}
	}
	panic("endpoint not found: " + name)
}

func TestIntegrationsEndpointRBACFailClosedAndDegradation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ep := testEndpoint("integrations", db)

	// 1. Fail-closed HTTP endpoint without reviewer -> 403 Forbidden
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	ep.Handle(rec, req, addon.Call{
		Request: virtualworkspace.Request{Cluster: "ws-1", Resource: "integrations"},
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected fail-closed 403 without reviewer, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Method guard -> 405 Method Not Allowed
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/integrations", nil)
	ep.Handle(rec, req, addon.Call{
		Request: virtualworkspace.Request{Cluster: "ws-1", Resource: "integrations"},
	})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on POST /integrations, got %d", rec.Code)
	}

	// 3. Denied caller on optional resources -> available=false (no disclosure)
	ws := newFakeWorkspace()
	res := probeIntegrationsWith(t.Context(), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Resource: "integrations"},
		Workspace: ws,
		Config:    nil,
	}, denyAll)
	if res.Worksuite.Available || res.Agents.Available {
		t.Fatalf("expected denied caller to see available=false, got %+v", res)
	}

	// 4. Allowed caller, nil Config and absent optional CRs -> no panic, no error
	res = probeIntegrationsWith(t.Context(), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Resource: "integrations"},
		Workspace: ws,
		Config:    nil,
	}, allowAll)
	if res.Worksuite.Count != 0 || res.Agents.Count != 0 {
		t.Fatalf("unexpected counts for empty workspace: %+v", res)
	}
}

func TestPublishAuditPacketFallbackAndDirectVirtualCall(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	rep := &expensesv1alpha1.ExpenseReport{
		TypeMeta:   metav1.TypeMeta{APIVersion: expensesv1alpha1.SchemeGroupVersion.String(), Kind: "ExpenseReport"},
		ObjectMeta: metav1.ObjectMeta{Name: "q4-trip", UID: "uid-q4-trip"},
		Spec: expensesv1alpha1.ExpenseReportSpec{
			Title:         "Q4 Trip",
			EmployeeEmail: "alice@acme.dev",
			Department:    "Engineering",
			State:         expensesv1alpha1.StateSubmitted,
			Currency:      "USD",
		},
	}
	ws := newFakeWorkspace(rep)
	if _, err := expenses.AddItem(ctx, db.Workspace("ws-1"), expenses.NewItem{
		ReportUID: "uid-q4-trip", ReportName: "q4-trip",
		Merchant: "Delta", Category: "Travel", AmountCents: 42000,
		Currency: "USD", IncurredOn: "2026-12-01", ReceiptRef: "RCPT-1", Reimbursable: true,
	}, nil); err != nil {
		t.Fatalf("AddItem: %v", err)
	}

	// Case A: Fail-closed HTTP verb without reviewer -> 403 Forbidden
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/expensereports/q4-trip/publish-audit-packet", bytes.NewBufferString(`{"input":{}}`))
	handlePublishAuditPacket(db)(rec, req, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Name: "q4-trip", Resource: "expensereports/publish-audit-packet"},
		Workspace: ws,
		Caller:    &user.DefaultInfo{Name: "alice@acme.dev"},
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected fail-closed 403 on publish-audit-packet, got %d", rec.Code)
	}

	// Case B: Config is nil -> graceful available=false with previewMarkdown
	fb, err := publishAuditPacketWith(ctx, db, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Name: "q4-trip"},
		Workspace: ws,
		Config:    nil,
	}, "q4-trip", "alice@acme.dev", AuditPacketInput{}, allowAll)
	if err != nil {
		t.Fatalf("unexpected error on nil config fallback: %v", err)
	}
	if fb.Available || !strings.Contains(fb.PreviewMarkdown, "Delta") {
		t.Fatalf("expected fallback with previewMarkdown containing Delta, got %+v", fb)
	}

	// Case C: Mock Worksuite server verifies direct POST to documentlibraries/default/create-document (no pre-GET!)
	var sawPreGET bool
	var sawCreatePOST bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "documentlibraries") {
			sawPreGET = true
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document") {
			sawCreatePOST = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"document":{"name":"expense-audit-q4-trip","title":"Audit Packet — Q4 Trip"}}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	okRes, err := publishAuditPacketWith(ctx, db, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Name: "q4-trip"},
		Workspace: ws,
		Config:    &rest.Config{Host: srv.URL},
	}, "q4-trip", "alice@acme.dev", AuditPacketInput{}, allowAll)
	if err != nil {
		t.Fatalf("unexpected error on Worksuite publish: %v", err)
	}
	if sawPreGET {
		t.Fatal("must NEVER pre-GET documentlibraries/default before calling virtual create-document verb")
	}
	if !sawCreatePOST {
		t.Fatal("expected direct POST to documentlibraries/default/create-document")
	}
	if !okRes.Available || okRes.DocumentName != "expense-audit-q4-trip" {
		t.Fatalf("unexpected publish result: %+v", okRes)
	}

	// Case D: Worksuite returns 403 -> still available=false with previewMarkdown (never error!)
	deniedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":"Forbidden","message":"denied"}}`))
	}))
	defer deniedSrv.Close()

	deniedRes, err := publishAuditPacketWith(ctx, db, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Name: "q4-trip"},
		Workspace: ws,
		Config:    &rest.Config{Host: deniedSrv.URL},
	}, "q4-trip", "alice@acme.dev", AuditPacketInput{}, allowAll)
	if err != nil {
		t.Fatalf("expected graceful nil error on Worksuite 403, got: %v", err)
	}
	if deniedRes.Available || deniedRes.PreviewMarkdown == "" {
		t.Fatalf("expected graceful fallback on Worksuite 403, got %+v", deniedRes)
	}
}

func TestRespondDomainErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"verbcall 403", &verbcall.Error{Verb: "create-document", Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"}, http.StatusForbidden},
		{"verbcall 500 -> 502", &verbcall.Error{Verb: "create-document", Status: http.StatusInternalServerError, Code: "Internal", Message: "boom"}, http.StatusBadGateway},
		{"k8s invalid -> 400", apierrors.NewInvalid(schema.GroupKind{Group: "expenses.samples.railgrid.ai", Kind: "ExpenseReport"}, "bad", nil), http.StatusBadRequest},
		{"k8s bad request -> 400", apierrors.NewBadRequest("bad"), http.StatusBadRequest},
		{"k8s forbidden -> 403", apierrors.NewForbidden(schema.GroupResource{Resource: "expensereports"}, "r1", nil), http.StatusForbidden},
		{"k8s not found -> 404", apierrors.NewNotFound(schema.GroupResource{Resource: "expensereports"}, "r1"), http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			respondDomainError(rec, req, tc.err)
			if rec.Code != tc.want {
				t.Fatalf("got HTTP %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
			if rec.Code == http.StatusServiceUnavailable {
				t.Fatal("must not map domain/k8s/verbcall errors to 503 DatabaseUnavailable")
			}
		})
	}
}

func TestIntegrationsWorksuiteAndAgentsAvailable(t *testing.T) {
	ws := newFakeWorkspace(&unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1",
			"kind":       "Agent",
			"metadata":   map[string]any{"name": "finance-bot"},
		},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/list-documents") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"items":[{"name":"doc-1","title":"Q4 Audit"},{"name":"doc-2","title":"Travel Policy"}]}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	res := probeIntegrationsWith(t.Context(), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Resource: "integrations"},
		Workspace: ws,
		Config:    &rest.Config{Host: srv.URL},
	}, allowAll)
	if !res.Worksuite.Available || res.Worksuite.Count != 2 {
		t.Fatalf("unexpected worksuite: %+v", res.Worksuite)
	}
	if !res.Agents.Available || res.Agents.Count != 1 {
		t.Fatalf("unexpected agents: %+v", res.Agents)
	}
}

func TestSafeFilenameSegment(t *testing.T) {
	if got := safeFilenameSegment("uid-123\" \r\n../../evil"); got != "uid-123....evil" {
		t.Fatalf("safeFilenameSegment = %q", got)
	}
}

func TestAddDeleteItemLockedInSubmittedState(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	for _, lockedState := range []string{
		expensesv1alpha1.StateSubmitted,
		expensesv1alpha1.StateApproved,
		expensesv1alpha1.StateReimbursed,
	} {
		t.Run("locked_"+lockedState, func(t *testing.T) {
			name := "rep-" + lockedState
			rep := &expensesv1alpha1.ExpenseReport{
				TypeMeta:   metav1.TypeMeta{APIVersion: expensesv1alpha1.SchemeGroupVersion.String(), Kind: "ExpenseReport"},
				ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID("uid-" + name)},
				Spec: expensesv1alpha1.ExpenseReportSpec{
					Title:         "Locked " + lockedState,
					EmployeeEmail: "alice@acme.dev",
					State:         lockedState,
					Currency:      "USD",
				},
			}
			ws := newFakeWorkspace(rep)
			call := addon.Call{
				Request:   virtualworkspace.Request{Cluster: "ws-lock", Name: name},
				Workspace: ws,
			}

			_, _, err := addReportItem(ctx, db, call, name, "alice@acme.dev", addItemInput{
				Merchant:    "Delta",
				Category:    "Travel",
				AmountCents: 10000,
			}, true)
			if err == nil {
				t.Fatalf("expected conflict error adding item in state %q", lockedState)
			}
			rec := httptest.NewRecorder()
			respondDomainError(rec, httptest.NewRequest(http.MethodPost, "/", nil), err)
			if rec.Code != http.StatusConflict {
				t.Fatalf("expected HTTP 409 for add in state %q, got %d (%s)", lockedState, rec.Code, rec.Body.String())
			}

			_, _, err = deleteReportItem(ctx, db, call, name, "alice@acme.dev", "item-any")
			if err == nil {
				t.Fatalf("expected conflict error deleting item in state %q", lockedState)
			}
			rec = httptest.NewRecorder()
			respondDomainError(rec, httptest.NewRequest(http.MethodPost, "/", nil), err)
			if rec.Code != http.StatusConflict {
				t.Fatalf("expected HTTP 409 for delete in state %q, got %d (%s)", lockedState, rec.Code, rec.Body.String())
			}
		})
	}

	// Verify draft and rejected remain editable.
	for _, openState := range []string{expensesv1alpha1.StateDraft, expensesv1alpha1.StateRejected} {
		t.Run("open_"+openState, func(t *testing.T) {
			name := "rep-" + openState
			rep := &expensesv1alpha1.ExpenseReport{
				TypeMeta:   metav1.TypeMeta{APIVersion: expensesv1alpha1.SchemeGroupVersion.String(), Kind: "ExpenseReport"},
				ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID("uid-" + name)},
				Spec: expensesv1alpha1.ExpenseReportSpec{
					Title:         "Open " + openState,
					EmployeeEmail: "alice@acme.dev",
					State:         openState,
					Currency:      "USD",
				},
			}
			ws := newFakeWorkspace(rep)
			call := addon.Call{
				Request:   virtualworkspace.Request{Cluster: "ws-lock", Name: name},
				Workspace: ws,
			}
			item, _, err := addReportItem(ctx, db, call, name, "alice@acme.dev", addItemInput{
				Merchant:    "Uber",
				Category:    "Transport",
				AmountCents: 2500,
			}, true)
			if err != nil {
				t.Fatalf("expected add to succeed in state %q, got %v", openState, err)
			}
			if _, _, err := deleteReportItem(ctx, db, call, name, "alice@acme.dev", item.ID); err != nil {
				t.Fatalf("expected delete to succeed in state %q, got %v", openState, err)
			}
		})
	}
}
