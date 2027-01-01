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
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/addon-samples/addons/invoicing/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func withAllowAccess(t *testing.T, fn func(context.Context, addon.Call, authorizationv1.ResourceAttributes) (bool, error)) {
	t.Helper()
	orig := allowAccess
	allowAccess = fn
	t.Cleanup(func() { allowAccess = orig })
}

func allowAll(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
	return true, nil
}

func denyAll(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
	return false, nil
}

func makeFakeWorkspace(t *testing.T, objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	t.Helper()
	// Keep scheme free of typed Invoice/CustomerAccount registrations so dynamicfake
	// preserves UnstructuredList items on List() calls.
	scheme := runtime.NewScheme()
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
		invoicesGVR:           "InvoiceList",
		customerAccountsGVR:   "CustomerAccountList",
	}, objs...)
}

func findEndpoint(t *testing.T, name string) addon.Endpoint {
	t.Helper()
	for _, ep := range endpoints(nil) {
		if ep.Name == name {
			return ep
		}
	}
	t.Fatalf("endpoint %q not found", name)
	return addon.Endpoint{}
}

func findVerb(t *testing.T, name string) addon.Verb {
	t.Helper()
	for _, v := range verbs(nil) {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("verb %q not found", name)
	return addon.Verb{}
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	ep := findEndpoint(t, "integrations")

	// Method guard.
	rec := httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodPost, "/integrations", nil), addon.Call{})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /integrations got %d, want 405", rec.Code)
	}

	// Default fail-closed RBAC guard (real call.Allowed with nil reviewer).
	rec = httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), addon.Call{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated GET /integrations got %d, want 403", rec.Code)
	}

	// Explicit RBAC denial.
	withAllowAccess(t, denyAll)
	rec = httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), addon.Call{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied GET /integrations got %d, want 403", rec.Code)
	}

	// Nil workspace / nil config degrades cleanly to available=false (HTTP 200).
	withAllowAccess(t, allowAll)
	rec = httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), addon.Call{})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /integrations with nil workspace got %d, want 200", rec.Code)
	}
	var env struct {
		Result integrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Worksuite.Available || env.Result.Agents.Available {
		t.Fatalf("expected both integrations unavailable with nil workspace, got %+v", env.Result)
	}
}

func TestIntegrationsProbeConnectedWithVirtualWorksuite(t *testing.T) {
	withAllowAccess(t, allowAll)
	orig := callVerb
	t.Cleanup(func() { callVerb = orig })

	var listedLib, listedVerb string
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, name, verb string, _ any, out any) error {
		listedLib, listedVerb = name, verb
		if verb == "list-documents" {
			raw, _ := json.Marshal(map[string]any{
				"items": []map[string]any{
					{"name": "stmt-1", "title": "Q2 Statement"},
				},
			})
			return json.Unmarshal(raw, out)
		}
		return nil
	}

	agentObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "agents.ai.railgrid.ai/v1alpha1",
		"kind":       "Agent",
		"metadata":   map[string]any{"name": "ar-copilot"},
		"spec":       map[string]any{"displayName": "AR Collections Copilot"},
	}}
	fakeWS := makeFakeWorkspace(t, agentObj)

	resp := gatherIntegrations(t.Context(), addon.Call{
		Workspace: fakeWS,
		Config:    &rest.Config{Host: "https://example.invalid"},
	})
	if !resp.Worksuite.Available || resp.Worksuite.DocumentCount != 1 {
		t.Fatalf("expected worksuite available with 1 virtual doc, got %+v", resp.Worksuite)
	}
	if listedLib != "default" || listedVerb != "list-documents" {
		t.Fatalf("expected list-documents on default, got %s/%s", listedLib, listedVerb)
	}
	if !resp.Agents.Available || resp.Agents.AgentCount != 1 || resp.Agents.Agents[0].Name != "ar-copilot" {
		t.Fatalf("expected agents available with ar-copilot, got %+v", resp.Agents)
	}
}

func TestPublishStatementDocGracefulAndSuccess(t *testing.T) {
	withAllowAccess(t, allowAll)
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-stmt")

	acct := &invv1alpha1.CustomerAccount{
		TypeMeta:   metav1.TypeMeta{APIVersion: invv1alpha1.GroupName + "/" + invv1alpha1.Version, Kind: "CustomerAccount"},
		ObjectMeta: metav1.ObjectMeta{Name: "northwind-supply"},
		Spec: invv1alpha1.CustomerAccountSpec{
			DisplayName:      "Northwind Supply",
			BillingEmail:     "ap@northwind.example",
			PaymentTermsDays: 30,
			Currency:         "USD",
		},
	}
	inv := &invv1alpha1.Invoice{
		TypeMeta:   metav1.TypeMeta{APIVersion: invv1alpha1.GroupName + "/" + invv1alpha1.Version, Kind: "Invoice"},
		ObjectMeta: metav1.ObjectMeta{Name: "inv-2026-0102", UID: "uid-stmt-1"},
		Spec: invv1alpha1.InvoiceSpec{
			InvoiceNumber: "INV-2026-0102",
			CustomerRef:   "northwind-supply",
			Currency:      "USD",
			State:         invv1alpha1.InvoiceStateIssued,
			TaxRateBps:    825,
			IssuedAt:      "2026-05-01",
			DueAt:         "2026-05-31",
		},
	}
	if _, err := invoicing.AddLineItem(ctx, ws, invoicing.LineItem{
		InvoiceUID:     "uid-stmt-1",
		InvoiceName:    "inv-2026-0102",
		Description:    "Cold-chain pallet",
		Quantity:       2,
		UnitPriceCents: 50000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := invoicing.RecordPayment(ctx, ws, invoicing.Payment{
		InvoiceUID:  "uid-stmt-1",
		InvoiceName: "inv-2026-0102",
		AmountCents: 25000,
		Method:      "ach",
		Reference:   "ACH-55",
		PaidAt:      time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	acctU, err := toUnstructured(acct)
	if err != nil {
		t.Fatal(err)
	}
	invU, err := toUnstructured(inv)
	if err != nil {
		t.Fatal(err)
	}
	fakeWS := makeFakeWorkspace(t, acctU, invU)
	callBase := addon.Call{
		Workspace: fakeWS,
	}
	callBase.Cluster = "ws-stmt"
	callBase.Name = "inv-2026-0102"

	// 1. Verb RBAC denial -> 403 and GET -> 405.
	verb := findVerb(t, "publish-statement-doc")
	rec := httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodGet, "/invoices/inv-2026-0102/publish-statement-doc", nil), callBase)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET verb got %d, want 405", rec.Code)
	}
	origAllow := allowAccess
	allowAccess = denyAll
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/invoices/inv-2026-0102/publish-statement-doc", bytes.NewBufferString(`{"input":{}}`)), callBase)
	allowAccess = origAllow
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied verb got %d, want 403", rec.Code)
	}

	// 2. Nil Config -> HTTP 200 available=false + previewMarkdown.
	res, err := execPublishStatementDoc(ctx, db, callBase, "inv-2026-0102", publishStatementDocInput{IncludeCustomerInvoices: true})
	if err != nil {
		t.Fatalf("nil config returned error: %v", err)
	}
	if res.Available || !strings.Contains(res.PreviewMarkdown, "INV-2026-0102") || !strings.Contains(res.PreviewMarkdown, "Cold-chain pallet") {
		t.Fatalf("unexpected nil config result: %+v", res)
	}

	// 3. Worksuite 404/Forbidden/NoMatchError -> HTTP 200 available=false + previewMarkdown.
	orig := callVerb
	t.Cleanup(func() { callVerb = orig })
	for _, tcErr := range []error{
		&verbcall.Error{Verb: "create-document", Status: http.StatusNotFound, Code: "NotFound", Message: "not bound"},
		&verbcall.Error{Verb: "create-document", Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"},
		&meta.NoResourceMatchError{PartialResource: worksuiteLibrariesGVR},
	} {
		callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, name, verb string, _ any, _ any) error {
			if name != "default" || verb != "create-document" {
				t.Fatalf("expected direct call to documentlibraries/default/create-document, got %s/%s", name, verb)
			}
			return tcErr
		}
		callWithCfg := callBase
		callWithCfg.Config = &rest.Config{Host: "https://example.invalid"}
		r, err := execPublishStatementDoc(ctx, db, callWithCfg, "inv-2026-0102", publishStatementDocInput{})
		if err != nil || r.Available || r.PreviewMarkdown == "" {
			t.Fatalf("expected graceful unavailable for %v, got res=%+v err=%v", tcErr, r, err)
		}
	}

	// 4. Success -> available=true and invoice annotated.
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, name, verb string, input any, out any) error {
		if name != "default" || verb != "create-document" {
			t.Fatalf("expected documentlibraries/default/create-document, got %s/%s", name, verb)
		}
		payload, _ := json.Marshal(input)
		if !strings.Contains(string(payload), "Account Statement: Northwind Supply") {
			t.Fatalf("unexpected create-document payload: %s", payload)
		}
		raw, _ := json.Marshal(map[string]any{"document": map[string]any{"name": "stmt-created-1", "title": "Account Statement"}})
		return json.Unmarshal(raw, out)
	}
	callWithCfg := callBase
	callWithCfg.Config = &rest.Config{Host: "https://example.invalid"}
	okRes, err := execPublishStatementDoc(ctx, db, callWithCfg, "inv-2026-0102", publishStatementDocInput{Notes: "Please remit via ACH."})
	if err != nil {
		t.Fatalf("publish success failed: %v", err)
	}
	if !okRes.Available || okRes.Document != "stmt-created-1" {
		t.Fatalf("unexpected success result: %+v", okRes)
	}
	if okRes.Invoice == nil || okRes.Invoice.Annotations[annotationStatementDoc] != "stmt-created-1" {
		t.Fatalf("expected statement doc annotation saved on invoice")
	}

	// 5. Cash collection stats in aging report.
	report, err := buildAgingReport(ctx, db, callBase, time.Now().UTC())
	if err != nil {
		t.Fatalf("buildAgingReport failed: %v", err)
	}
	if report.TotalCollectedCents != 25000 || report.Collected30dCents != 25000 {
		t.Fatalf("unexpected collection stats: total=%d 30d=%d", report.TotalCollectedCents, report.Collected30dCents)
	}
	if len(report.MonthlyCollections) != 6 {
		t.Fatalf("expected 6 monthly collection buckets, got %d", len(report.MonthlyCollections))
	}
	if report.CollectionRateBps <= 0 || report.CollectionRateBps >= 10000 {
		t.Fatalf("expected partial collection rate bps in (0,10000), got %d", report.CollectionRateBps)
	}

	// 6. Parent CustomerAccount RBAC guard: denied get on customeraccounts omits Customer safely.
	withAllowAccess(t, func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		return attrs.Resource != "customeraccounts", nil
	})
	detailNoCust, err := loadInvoiceDetail(ctx, db, callBase, "inv-2026-0102", time.Now().UTC())
	if err != nil {
		t.Fatalf("loadInvoiceDetail with denied customeraccounts failed: %v", err)
	}
	if detailNoCust.Customer != nil {
		t.Fatalf("expected Customer omitted when customeraccounts get is denied, got %+v", detailNoCust.Customer)
	}
}

func TestConfusedDeputyRBACDeniedOnOptionalIntegrations(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	acct := &invv1alpha1.CustomerAccount{
		TypeMeta:   metav1.TypeMeta{APIVersion: invv1alpha1.GroupName + "/" + invv1alpha1.Version, Kind: "CustomerAccount"},
		ObjectMeta: metav1.ObjectMeta{Name: "secret-cust"},
		Spec: invv1alpha1.CustomerAccountSpec{
			DisplayName:  "Confidential Customer",
			BillingEmail: "ap@secret.example",
			TaxID:        "EIN 99-9999999",
			Currency:     "USD",
		},
	}
	inv := &invv1alpha1.Invoice{
		TypeMeta:   metav1.TypeMeta{APIVersion: invv1alpha1.GroupName + "/" + invv1alpha1.Version, Kind: "Invoice"},
		ObjectMeta: metav1.ObjectMeta{Name: "inv-rbac-1", UID: "uid-rbac-1"},
		Spec: invv1alpha1.InvoiceSpec{
			InvoiceNumber: "INV-RBAC-1",
			CustomerRef:   "secret-cust",
			Currency:      "USD",
			State:         invv1alpha1.InvoiceStateIssued,
		},
	}
	acctU, err := toUnstructured(acct)
	if err != nil {
		t.Fatal(err)
	}
	invU, err := toUnstructured(inv)
	if err != nil {
		t.Fatal(err)
	}
	agentObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "agents.ai.railgrid.ai/v1alpha1",
		"kind":       "Agent",
		"metadata":   map[string]any{"name": "secret-agent"},
		"spec":       map[string]any{"displayName": "Secret Agent"},
	}}
	docObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "worksuite.railgrid.ai/v1alpha1",
		"kind":       "Document",
		"metadata":   map[string]any{"name": "secret-doc"},
		"spec":       map[string]any{"title": "Secret Doc"},
	}}
	fakeWS := makeFakeWorkspace(t, acctU, invU, agentObj, docObj)

	// Allow ONLY invoicing.invoices; deny worksuite, agents, and customeraccounts.
	withAllowAccess(t, func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		return attrs.Group == invv1alpha1.GroupName && attrs.Resource == "invoices", nil
	})

	orig := callVerb
	t.Cleanup(func() { callVerb = orig })
	verbCalled := false
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, _, _ string, _ any, _ any) error {
		verbCalled = true
		return nil
	}

	call := addon.Call{
		Workspace: fakeWS,
		Config:    &rest.Config{Host: "https://example.invalid"},
	}
	call.Cluster = "ws-rbac"
	call.Name = "inv-rbac-1"

	// 1. GET /integrations degrades cleanly without disclosing Worksuite/Agents or calling list-documents.
	intResp := gatherIntegrations(ctx, call)
	if intResp.Worksuite.Available || intResp.Worksuite.DocumentCount != 0 {
		t.Fatalf("expected Worksuite hidden when caller lacks permissions, got %+v", intResp.Worksuite)
	}
	if intResp.Agents.Available || intResp.Agents.AgentCount != 0 {
		t.Fatalf("expected Agents hidden when caller lacks permissions, got %+v", intResp.Agents)
	}
	if verbCalled {
		t.Fatalf("list-documents verbcall must not fire when caller lacks permission")
	}

	// 2. publish-statement-doc degrades cleanly to Available=false + PreviewMarkdown without calling create-document.
	pubRes, err := execPublishStatementDoc(ctx, db, call, "inv-rbac-1", publishStatementDocInput{})
	if err != nil {
		t.Fatalf("expected graceful degradation on Worksuite write denial, got error: %v", err)
	}
	if pubRes.Available || pubRes.PreviewMarkdown == "" || verbCalled {
		t.Fatalf("expected Available=false, non-empty PreviewMarkdown, and no verbcall; got %+v verbCalled=%v", pubRes, verbCalled)
	}

	// 3. buildEnrichedInvoices omits CustomerAccount CRs when caller lacks customeraccounts list.
	invs, custs, _, _, err := buildEnrichedInvoices(ctx, db, call, time.Now().UTC())
	if err != nil {
		t.Fatalf("buildEnrichedInvoices failed: %v", err)
	}
	if len(invs) != 1 {
		t.Fatalf("expected 1 invoice, got %d", len(invs))
	}
	if len(custs) != 0 {
		t.Fatalf("expected 0 customeraccounts disclosed when list denied, got %+v", custs)
	}
}

func TestUpstreamAndK8sErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"verbcall 500 -> 502", &verbcall.Error{Verb: "create-document", Status: 500, Code: "Internal", Message: "boom"}, http.StatusBadGateway},
		{"verbcall 400 -> 400", &verbcall.Error{Verb: "create-document", Status: 400, Code: "Invalid", Message: "bad markdown"}, http.StatusBadRequest},
		{"verbcall 403 -> 403", &verbcall.Error{Verb: "create-document", Status: 403, Code: "Forbidden", Message: "no"}, http.StatusForbidden},
		{"k8s Invalid -> 400", apierrors.NewInvalid(schema.GroupKind{Group: invv1alpha1.GroupName, Kind: "Invoice"}, "inv-1", nil), http.StatusBadRequest},
		{"k8s BadRequest -> 400", apierrors.NewBadRequest("bad field"), http.StatusBadRequest},
		{"k8s NotFound -> 404", apierrors.NewNotFound(schema.GroupResource{Group: invv1alpha1.GroupName, Resource: "invoices"}, "missing"), http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeUpstreamOrDomainError(rec, httptest.NewRequest(http.MethodPost, "/", nil), tc.err)
			if rec.Code != tc.want {
				t.Fatalf("got status %d (%s), want %d", rec.Code, rec.Body.String(), tc.want)
			}
			if rec.Code == http.StatusServiceUnavailable {
				t.Fatalf("must never return 503 DatabaseUnavailable for %v", tc.err)
			}
		})
	}
}
