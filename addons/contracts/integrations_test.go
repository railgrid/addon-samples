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
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/contracts/contracts"
	"github.com/railgrid/addon-samples/addons/contracts/migrations"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	return runtime.NewScheme()
}

func testGVRToListKind() map[schema.GroupVersionResource]string {
	return map[schema.GroupVersionResource]string{
		agreementsGVR:         "AgreementList",
		templatesGVR:          "ContractTemplateList",
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
	}
}

func testAgreementUnstructured(name string, uid types.UID, state, expiresAt string, valueCents int64) *unstructured.Unstructured {
	ag := &contractsv1alpha1.Agreement{
		TypeMeta: metav1.TypeMeta{
			APIVersion: contractsv1alpha1.SchemeGroupVersion.String(),
			Kind:       "Agreement",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			UID:  uid,
		},
		Spec: contractsv1alpha1.AgreementSpec{
			Title:             "Northstar Enterprise MSA",
			Counterparty:      "Northstar Logistics Inc.",
			CounterpartyEmail: "legal@northstar.example",
			Owner:             "maya.patel@company.example",
			Category:          "MSA",
			ValueCents:        valueCents,
			Currency:          "USD",
			State:             state,
			EffectiveDate:     "2026-01-01",
			ExpiresAt:         expiresAt,
			AutoRenew:         true,
			RenewalNoticeDays: 60,
			DocumentSHA256:    contracts.ComputeDocumentHash("Northstar Enterprise MSA", "Northstar Logistics Inc.", "# MSA\n\n## Fees\nAnnual net-30."),
			BodyMarkdown:      "# MSA\n\n## Fees\nAnnual net-30.\n\n## Security\nSOC 2 Type II.",
			Signers: []contractsv1alpha1.SignerSpec{
				{Name: "Elena Vance", Email: "elena@northstar.example", Role: "Customer"},
				{Name: "Marcus Reed", Email: "marcus@company.example", Role: "Legal"},
			},
		},
	}
	m, _ := runtime.DefaultUnstructuredConverter.ToUnstructured(ag)
	return &unstructured.Unstructured{Object: m}
}

func allowAllExternalForTest(t *testing.T) {
	t.Helper()
	orig := externalAuthorizer
	t.Cleanup(func() { externalAuthorizer = orig })
	externalAuthorizer = func(context.Context, addon.Call, authorizationv1.ResourceAttributes) (bool, error) {
		return true, nil
	}
}

func TestGatherIntegrationsAllConnected(t *testing.T) {
	allowAllExternalForTest(t)
	objs := []runtime.Object{
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "Document",
			"metadata": map[string]any{"name": "redline-northstar"},
			"spec":     map[string]any{"title": "Northstar MSA Redline"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "DocumentLibrary",
			"metadata": map[string]any{"name": "legal-docs"},
			"spec":     map[string]any{"title": "Legal & Deal-Desk"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "Repository",
			"metadata": map[string]any{"name": "legal-templates"},
			"spec":     map[string]any{"owner": "acme", "name": "legal-templates", "defaultBranch": "main"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "PullRequest",
			"metadata": map[string]any{"name": "pr-42"},
			"spec":     map[string]any{"repositoryRef": "legal-templates", "title": "Update EU SCCs in DPA annex", "branch": "feat/dpa-scc"},
			"status":   map[string]any{"number": int64(42), "phase": "Open"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1", "kind": "Agent",
			"metadata": map[string]any{"name": "deal-desk-copilot"},
			"spec":     map[string]any{"displayName": "Legal Deal-Desk Copilot"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1", "kind": "Run",
			"metadata": map[string]any{"name": "run-1"},
		}},
	}

	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), objs...)
	resp := gatherIntegrations(context.Background(), addon.Call{Workspace: client})

	if !resp.Worksuite.Available || resp.Worksuite.DocumentCount != 1 || resp.Worksuite.LibraryCount != 1 {
		t.Fatalf("unexpected worksuite status: %+v", resp.Worksuite)
	}
	if !resp.Code.Available || resp.Code.RepositoryCount != 1 || resp.Code.PullRequestCount != 1 {
		t.Fatalf("unexpected code status: %+v", resp.Code)
	}
	if !resp.Agents.Available || resp.Agents.AgentCount != 1 || resp.Agents.RunCount != 1 {
		t.Fatalf("unexpected agents status: %+v", resp.Agents)
	}
}

func TestGatherIntegrationsWorksuiteVirtualDefaultFallback(t *testing.T) {
	allowAllExternalForTest(t)
	// Zero DocumentLibrary CRs and zero Document CRs: must NEVER pre-GET documentlibraries/default,
	// and instead invoke virtual documentlibraries/default/list-documents via verbcall.
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind())
	client.PrependReactor("get", "documentlibraries", func(k8stesting.Action) (bool, runtime.Object, error) {
		t.Fatalf("must NEVER pre-GET documentlibraries/default")
		return true, nil, nil
	})

	orig := callVerb
	t.Cleanup(func() { callVerb = orig })
	var calledLib, calledVerb string
	callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		calledLib, calledVerb = name, verb
		return json.Unmarshal([]byte(`{"items":[{"name":"doc-virtual-1","title":"Virtual Legal Brief"}]}`), out)
	}

	resp := gatherIntegrations(context.Background(), addon.Call{
		Workspace: client,
		Config:    &rest.Config{Host: "https://kcp.local"},
	})
	if !resp.Worksuite.Available || resp.Worksuite.DocumentCount != 1 {
		t.Fatalf("expected virtual list-documents discovery, got %+v", resp.Worksuite)
	}
	if calledLib != "default" || calledVerb != "list-documents" {
		t.Fatalf("expected default/list-documents, got %s/%s", calledLib, calledVerb)
	}
}

func TestGatherIntegrationsGracefulDegradation(t *testing.T) {
	allowAllExternalForTest(t)
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind())
	for _, res := range []string{"documents", "documentlibraries"} {
		r := res
		client.PrependReactor("list", r, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, &meta.NoResourceMatchError{PartialResource: schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: r}}
		})
	}
	for _, res := range []string{"repositories", "pullrequests"} {
		r := res
		client.PrependReactor("list", r, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "code.railgrid.ai", Resource: r}, "", nil)
		})
	}
	client.PrependReactor("list", "agents", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewMethodNotSupported(agentsAgentsGVR.GroupResource(), "list")
	})

	resp := gatherIntegrations(context.Background(), addon.Call{Workspace: client, Config: nil})
	if resp.Worksuite.Available || resp.Code.Available || resp.Agents.Available {
		t.Fatalf("expected all 3 optional integrations unavailable, got %+v", resp)
	}
	if resp.Worksuite.Reason == "" || resp.Code.Reason == "" || resp.Agents.Reason == "" {
		t.Fatalf("expected descriptive unavailable reasons, got %+v", resp)
	}

	// Nil workspace & nil config must also degrade cleanly without panic.
	nilResp := gatherIntegrations(context.Background(), addon.Call{})
	if nilResp.Worksuite.Available || nilResp.Code.Available || nilResp.Agents.Available {
		t.Fatalf("expected unavailable on nil call, got %+v", nilResp)
	}
}

func TestAllEndpointsVerbsAndToolsRBACDenied(t *testing.T) {
	// Zero-value addon.Call has nil SAR reviewer -> call.Allowed returns error -> 403 Forbidden.
	for _, ep := range endpoints(nil) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/"+ep.Name, nil)
		ep.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Resource: ep.Name}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("endpoint %s: expected 403 when RBAC denied, got %d (%s)", ep.Name, rec.Code, rec.Body.String())
		}

		// Method guard: POST on read-only endpoints must be 405.
		rec405 := httptest.NewRecorder()
		req405 := httptest.NewRequest(http.MethodPost, "/"+ep.Name, nil)
		ep.Handle(rec405, req405, addon.Call{Request: virtualworkspace.Request{Resource: ep.Name}})
		if rec405.Code != http.StatusMethodNotAllowed {
			t.Fatalf("endpoint %s: expected 405 for POST, got %d", ep.Name, rec405.Code)
		}
	}

	for _, v := range verbs(nil) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/"+v.Name, bytes.NewBufferString(`{"input":{}}`))
		v.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Resource: v.Resource, Name: "test-agr"}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("verb %s: expected 403 when RBAC denied, got %d (%s)", v.Name, rec.Code, rec.Body.String())
		}
	}

	for _, tool := range tools(nil) {
		args := json.RawMessage(`{"name":"test-agr","title":"T","counterparty":"C","signerEmail":"a@b.c","signatureText":"A"}`)
		if tool.Name == "get_integrations" || tool.Name == "list_agreements" || tool.Name == "get_upcoming_renewals" {
			args = json.RawMessage(`{}`)
		}
		if _, err := tool.Handle(context.Background(), addon.Call{}, args); err == nil {
			t.Fatalf("MCP tool %s: expected RBAC error when caller unauthorized", tool.Name)
		}
	}
}

func TestPublishRedlineDocDirectFallbackAndErrorMapping(t *testing.T) {
	allowAllExternalForTest(t)
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team-legal")

	agObj := testAgreementUnstructured("northstar-msa", types.UID("uid-ns-1"), contractsv1alpha1.StateSigned, "2027-02-15", 18500000)
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), agObj)

	// Assert we NEVER pre-GET documentlibraries/default.
	client.PrependReactor("get", "documentlibraries", func(k8stesting.Action) (bool, runtime.Object, error) {
		t.Fatalf("publish-redline-doc must NEVER pre-GET documentlibraries/default")
		return true, nil, nil
	})

	docHash := contracts.ComputeDocumentHash("Northstar Enterprise MSA", "Northstar Logistics Inc.", "# MSA\n\n## Fees\nAnnual net-30.")
	if _, err := contracts.AppendSignature(ctx, ws, contracts.AppendSignatureInput{
		AgreementUID:   "uid-ns-1",
		AgreementName:  "northstar-msa",
		SignerName:     "Elena Vance",
		SignerEmail:    "elena@northstar.example",
		SignerRole:     "Customer",
		SignatureText:  "Elena Vance",
		DocumentSHA256: docHash,
		SignedAt:       time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("seed signature: %v", err)
	}

	orig := callVerb
	t.Cleanup(func() { callVerb = orig })

	baseCall := addon.Call{
		Request:   virtualworkspace.Request{Cluster: "team-legal"},
		Workspace: client,
		Config:    &rest.Config{Host: "https://kcp.local"},
	}

	// Case 1: Unavailable (401/403/404/405) returns nil error + available=false + previewMarkdown (HTTP 200!).
	for _, st := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed} {
		status := st
		var calledLib, calledVerb string
		callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
			calledLib, calledVerb = name, verb
			return &verbcall.Error{Verb: verb, Status: status, Code: "Unavailable", Message: "worksuite denied"}
		}
		res, err := publishRedlineDocAction(ctx, db, baseCall, "northstar-msa", publishRedlineDocInput{
			RedlineSummary: "Capped consequential damages at 12 months fees.",
			IncludeBody:    true,
		})
		if err != nil {
			t.Fatalf("status %d: expected HTTP 200 graceful fallback, got err: %v", status, err)
		}
		if res.Available {
			t.Fatalf("status %d: expected available=false", status)
		}
		if calledLib != "default" || calledVerb != "create-document" {
			t.Fatalf("expected direct default/create-document, got %s/%s", calledLib, calledVerb)
		}
		if !strings.Contains(res.PreviewMarkdown, "Capped consequential damages") || !strings.Contains(res.PreviewMarkdown, "Northstar Logistics Inc.") {
			t.Fatalf("previewMarkdown missing expected content:\n%s", res.PreviewMarkdown)
		}
	}

	// Case 2: Nil call.Config returns available=false + previewMarkdown (never 500).
	nilRes, err := publishRedlineDocAction(ctx, db, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "team-legal"},
		Workspace: client,
		Config:    nil,
	}, "northstar-msa", publishRedlineDocInput{})
	if err != nil || nilRes.Available || nilRes.PreviewMarkdown == "" {
		t.Fatalf("expected nil Config graceful fallback, got res=%+v err=%v", nilRes, err)
	}

	// Case 3: Connected success annotates agreement and writes redline_published audit event!
	callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		return json.Unmarshal([]byte(`{"document":{"name":"redline-northstar-abc","title":"Redline & Contract Summary: Northstar Enterprise MSA"}}`), out)
	}
	okRes, err := publishRedlineDocAction(ctx, db, baseCall, "northstar-msa", publishRedlineDocInput{
		RedlineSummary: "Final legal redline approved.",
		CommercialNote: "CRM ARR: $185,000 (Enterprise tier).",
	})
	if err != nil {
		t.Fatalf("expected publish success, got err: %v", err)
	}
	if !okRes.Available || okRes.Document != "redline-northstar-abc" {
		t.Fatalf("unexpected success payload: %+v", okRes)
	}
	if okRes.Agreement == nil || okRes.Agreement.Annotations[annotationRedlineDoc] != "redline-northstar-abc" {
		t.Fatalf("expected agreement annotated with redline-doc, got %+v", okRes.Agreement)
	}
	evts, err := contracts.ListEvents(ctx, ws, "uid-ns-1", 10)
	if err != nil || len(evts) == 0 || evts[0].EventType != "redline_published" {
		t.Fatalf("expected redline_published audit event, got %+v (err=%v)", evts, err)
	}

	// Case 4: *verbcall.Error 400 maps to HTTP 400 (never 503 DatabaseUnavailable).
	callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		return &verbcall.Error{Verb: verb, Status: http.StatusBadRequest, Code: "InvalidDocument", Message: "invalid markdown"}
	}
	_, err400 := publishRedlineDocAction(ctx, db, baseCall, "northstar-msa", publishRedlineDocInput{})
	rec400 := httptest.NewRecorder()
	writeActionError(rec400, httptest.NewRequest(http.MethodPost, "/", nil), err400)
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for 400 verbcall.Error, got %d: %s", rec400.Code, rec400.Body.String())
	}

	// Case 5: *verbcall.Error 500 maps to HTTP 502 BadGateway (never 503 DatabaseUnavailable).
	rec502 := httptest.NewRecorder()
	writeActionError(rec502, httptest.NewRequest(http.MethodPost, "/", nil), &verbcall.Error{Verb: "create-document", Status: 500, Code: "Internal", Message: "upstream error"})
	if rec502.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for 500 verbcall.Error, got %d: %s", rec502.Code, rec502.Body.String())
	}

	// Case 6: K8s IsInvalid maps to 400 BadRequest (never 503).
	recInvalid := httptest.NewRecorder()
	writeActionError(recInvalid, httptest.NewRequest(http.MethodPost, "/", nil), apierrors.NewBadRequest("bad field"))
	if recInvalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for K8s BadRequest, got %d: %s", recInvalid.Code, recInvalid.Body.String())
	}
}

func TestComputeRenewalsMetrics(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	now := time.Now().UTC()
	expUrgent := now.AddDate(0, 0, 15).Format("2006-01-02")
	expUpcoming := now.AddDate(0, 0, 60).Format("2006-01-02")
	expPast := now.AddDate(0, 0, -10).Format("2006-01-02")

	objs := []runtime.Object{
		testAgreementUnstructured("agr-urgent", "uid-u", contractsv1alpha1.StateSigned, expUrgent, 6400000),
		testAgreementUnstructured("agr-upcoming", "uid-p", contractsv1alpha1.StateSigned, expUpcoming, 9250000),
		testAgreementUnstructured("agr-expired", "uid-e", contractsv1alpha1.StateExpired, expPast, 3000000),
	}
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), objs...)
	res, err := computeRenewals(ctx, db, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "team-rev"},
		Workspace: client,
	}, 90)
	if err != nil {
		t.Fatalf("computeRenewals: %v", err)
	}
	if res["acvAtRiskCents"].(int64) != 18650000 {
		t.Fatalf("expected acvAtRiskCents=18650000, got %v", res["acvAtRiskCents"])
	}
	if res["expiredCount"].(int) != 1 || res["urgentCount"].(int) != 1 || res["upcomingCount"].(int) != 1 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	cal, ok := res["renewalCalendar"].([]contracts.RenewalBucket)
	if !ok || len(cal) != 7 {
		t.Fatalf("expected 7 renewalCalendar buckets, got %+v", res["renewalCalendar"])
	}
	if cal[0].Key != "expired" || cal[0].Count != 1 || cal[0].ValueCents != 3000000 {
		t.Fatalf("unexpected overdue bucket: %+v", cal[0])
	}
}

func TestConfusedDeputyRBACDeniedOnOptionalIntegrations(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	agObj := testAgreementUnstructured("northstar-msa", types.UID("uid-cd-1"), contractsv1alpha1.StateSigned, "2027-02-15", 18500000)
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), agObj)

	// Fail immediately if any external platform resource is touched when caller SAR is denied!
	for _, extRes := range []string{"documents", "documentlibraries", "repositories", "pullrequests", "agents", "runs"} {
		resName := extRes
		client.PrependReactor("list", resName, func(k8stesting.Action) (bool, runtime.Object, error) {
			t.Fatalf("confused deputy: called Workspace.List(%s) despite caller RBAC denial", resName)
			return true, nil, nil
		})
	}

	origVerb := callVerb
	t.Cleanup(func() { callVerb = origVerb })
	callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		t.Fatalf("confused deputy: called verbcall(%s/%s/%s) despite caller RBAC denial", gvr.Resource, name, verb)
		return nil
	}

	// Capture every SAR attribute checked so we prove separate Resource + Subresource fields.
	var mu sync.Mutex
	var checked []authorizationv1.ResourceAttributes
	origAuth := externalAuthorizer
	t.Cleanup(func() { externalAuthorizer = origAuth })
	externalAuthorizer = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		mu.Lock()
		checked = append(checked, attrs)
		mu.Unlock()
		return false, nil
	}

	call := addon.Call{
		Request:   virtualworkspace.Request{Cluster: "team-denied"},
		Workspace: client,
		Config:    &rest.Config{Host: "https://kcp.local"},
	}

	// 1. gatherIntegrations must degrade all 3 optional integrations to available=false with zero external calls.
	ints := gatherIntegrations(ctx, call)
	if ints.Worksuite.Available || ints.Code.Available || ints.Agents.Available {
		t.Fatalf("expected all integrations unavailable on caller denial, got %+v", ints)
	}

	// 2. publishRedlineDocAction must degrade cleanly to HTTP 200 available=false + previewMarkdown with zero verbcalls.
	res, err := publishRedlineDocAction(ctx, db, call, "northstar-msa", publishRedlineDocInput{
		RedlineSummary: "Confused deputy guard check",
	})
	if err != nil {
		t.Fatalf("expected graceful degradation on caller denial, got err: %v", err)
	}
	if res.Available || !strings.Contains(res.PreviewMarkdown, "Confused deputy guard check") {
		t.Fatalf("expected available=false with previewMarkdown, got %+v", res)
	}

	// Verify separate Resource + Subresource was checked for documentlibraries/create-document!
	foundSubresourceCheck := false
	for _, a := range checked {
		if a.Group == "worksuite.railgrid.ai" && a.Resource == "documentlibraries" && a.Subresource == "create-document" && a.Name == "default" && a.Verb == "create" {
			foundSubresourceCheck = true
			break
		}
	}
	if !foundSubresourceCheck {
		t.Fatalf("expected SAR check with Resource=documentlibraries, Subresource=create-document, Name=default, Verb=create; saw %+v", checked)
	}

	// 3. Also verify partial denial (create-document allowed, documents create denied) still degrades cleanly.
	externalAuthorizer = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		if attrs.Resource == "documentlibraries" && attrs.Subresource == "create-document" {
			return true, nil
		}
		return false, nil
	}
	res2, err := publishRedlineDocAction(ctx, db, call, "northstar-msa", publishRedlineDocInput{})
	if err != nil || res2.Available || res2.PreviewMarkdown == "" {
		t.Fatalf("expected graceful degradation when documents create denied, got res=%+v err=%v", res2, err)
	}
}
