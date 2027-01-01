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
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/authentication/user"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
	wikiv1alpha1 "github.com/railgrid/addon-samples/addons/wiki/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/wiki/migrations"
)

func newTestDynamicClient(objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	_ = wikiv1alpha1.AddToScheme(scheme)
	gvrToListKind := map[schema.GroupVersionResource]string{
		docpagesRes:     "DocPageList",
		spacesRes:       "SpaceList",
		worksuiteDocsGV: "DocumentList",
		worksuiteLibsGV: "DocumentLibraryList",
		codeReposGVR:    "RepositoryList",
		codePRsGVR:      "PullRequestList",
		plannerBoardsGV: "BoardList",
		plannerIssuesGV: "IssueList",
		agentsGVR:       "AgentList",
		agentRunsGVR:    "RunList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, gvrToListKind, objects...)
}

func withAccess(t *testing.T, allowed bool) {
	t.Helper()
	orig := checkResourceAccess
	checkResourceAccess = func(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
		return allowed, nil
	}
	t.Cleanup(func() { checkResourceAccess = orig })
}

func testCall(cluster, resource, name string, dyn *dynamicfake.FakeDynamicClient, cfg *rest.Config) addon.Call {
	return addon.Call{
		Request:   virtualworkspace.Request{Cluster: cluster, Resource: resource, Name: name},
		Workspace: dyn,
		Config:    cfg,
		Caller:    &user.DefaultInfo{Name: "alice"},
	}
}

func docPageUnstructured(name, title, spaceRef, body string) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": wikiv1alpha1.SchemeGroupVersion.String(),
			"kind":       "DocPage",
			"metadata": map[string]any{
				"name": name,
				"uid":  "uid-" + name,
			},
			"spec": map[string]any{
				"title":        title,
				"spaceRef":     spaceRef,
				"summary":      "Summary for " + title,
				"bodyMarkdown": body,
				"author":       "alice@example.org",
				"state":        "published",
				"tags":         []any{"architecture", "wiki"},
			},
		},
	}
}

func TestSkillEmbeddedAndUsesDeclared(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if len(def.Spec.Requires) != 4 {
		t.Fatalf("expected 4 optional Spec.Requires entries, got %d", len(def.Spec.Requires))
	}
	for _, req := range def.Spec.Requires {
		if !req.Optional {
			t.Fatalf("requirement %q must have Optional: true", req.Name)
		}
	}
	raw, err := fs.ReadFile(def.Skills, "wiki-knowledge/SKILL.md")
	if err != nil {
		t.Fatalf("embedded skill missing: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"name: wiki-knowledge", "tags: [wiki, docs, knowledge, handbook]", "export_page_to_worksuite"} {
		if !strings.Contains(text, want) {
			t.Fatalf("SKILL.md missing %q", want)
		}
	}
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	eps := endpoints(nil)
	var integEp addon.Endpoint
	for _, ep := range eps {
		if ep.Name == "integrations" {
			integEp = ep
		}
	}
	if integEp.Handle == nil {
		t.Fatal("integrations endpoint missing")
	}

	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)

	// 1. Forbidden caller gets 403.
	withAccess(t, false)
	rec := httptest.NewRecorder()
	integEp.Handle(rec, req, testCall("team1", "integrations", "", nil, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for denied caller, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Absent optional add-ons degrade cleanly to HTTP 200 available: false.
	withAccess(t, true)
	absentClient := newTestDynamicClient()
	absentClient.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: action.GetResource()}
	})
	rec = httptest.NewRecorder()
	integEp.Handle(rec, req, testCall("team1", "integrations", "", absentClient, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for absent addons, got %d: %s", rec.Code, rec.Body.String())
	}
	var envAbsent struct {
		Result IntegrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envAbsent); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"worksuite", "code", "planner", "agents"} {
		st, ok := envAbsent.Result.Integrations[name]
		if !ok || st.Available {
			t.Fatalf("expected %s unavailable, got %+v", name, st)
		}
	}

	// 3. Connected add-ons return live counts.
	connClient := newTestDynamicClient(
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "Document",
			"metadata": map[string]any{"name": "handbook-doc"},
			"spec":     map[string]any{"title": "Engineering Handbook"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "Repository",
			"metadata": map[string]any{"name": "platform-api"},
			"spec":     map[string]any{"displayName": "Platform API", "defaultBranch": "main"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "PullRequest",
			"metadata": map[string]any{"name": "pr-42"},
			"spec":     map[string]any{"title": "Add RLS docs", "state": "open"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "planner.providers.railgrid.ai/v1alpha1", "kind": "Board",
			"metadata": map[string]any{"name": "eng-board"},
			"spec":     map[string]any{"title": "Engineering", "key": "ENG"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1", "kind": "Agent",
			"metadata": map[string]any{"name": "wiki-assistant"},
			"spec":     map[string]any{"displayName": "Wiki Assistant"},
		}},
	)
	rec = httptest.NewRecorder()
	integEp.Handle(rec, req, testCall("team1", "integrations", "", connClient, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for connected addons, got %d: %s", rec.Code, rec.Body.String())
	}
	var envConn struct {
		Result IntegrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envConn); err != nil {
		t.Fatal(err)
	}
	if !envConn.Result.Integrations["worksuite"].Available || envConn.Result.Integrations["worksuite"].Count != 1 {
		t.Fatalf("unexpected worksuite status: %+v", envConn.Result.Integrations["worksuite"])
	}
	if !envConn.Result.Integrations["code"].Available || envConn.Result.Integrations["code"].Count != 1 || envConn.Result.Integrations["code"].SecondaryCount != 1 {
		t.Fatalf("unexpected code status: %+v", envConn.Result.Integrations["code"])
	}
	if !envConn.Result.Integrations["planner"].Available || envConn.Result.Integrations["planner"].Count != 1 {
		t.Fatalf("unexpected planner status: %+v", envConn.Result.Integrations["planner"])
	}
	if !envConn.Result.Integrations["agents"].Available || envConn.Result.Integrations["agents"].Count != 1 {
		t.Fatalf("unexpected agents status: %+v", envConn.Result.Integrations["agents"])
	}
}

func TestExportToWorksuiteVerb(t *testing.T) {
	origCallVerb := callVerb
	t.Cleanup(func() { callVerb = origCallVerb })

	var exportVerb addon.Verb
	for _, v := range verbs(nil) {
		if v.Resource == "docpages" && v.Name == "export-to-worksuite" {
			exportVerb = v
		}
	}
	if exportVerb.Handle == nil {
		t.Fatal("export-to-worksuite verb missing")
	}

	page := docPageUnstructured("arch-guide", "Architecture Guide", "engineering", "# Overview\n\nSee [[runbook-ops]].")
	client := newTestDynamicClient(page)
	var preGetLibrary bool
	client.PrependReactor("get", "documentlibraries", func(k8stesting.Action) (bool, runtime.Object, error) {
		preGetLibrary = true
		return true, nil, apierrors.NewNotFound(worksuiteLibsGV.GroupResource(), "default")
	})

	post := func(name string, body string, cfg *rest.Config, allowed bool) *httptest.ResponseRecorder {
		withAccess(t, allowed)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/docpages/"+name+"/export-to-worksuite", bytes.NewBufferString(body))
		exportVerb.Handle(rec, req, testCall("team1", "docpages/export-to-worksuite", name, client, cfg))
		return rec
	}

	// 1. Forbidden -> 403.
	if rec := post("arch-guide", `{"input":{}}`, &rest.Config{}, false); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Missing page -> 404.
	if rec := post("missing", `{"input":{}}`, &rest.Config{}, true); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. nil call.Config -> HTTP 200 {available: false, previewMarkdown}.
	rec := post("arch-guide", `{"input":{"notes":"Quarterly export"}}`, nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for nil config fallback, got %d: %s", rec.Code, rec.Body.String())
	}
	var envNil struct {
		Result WorksuiteExportResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envNil); err != nil {
		t.Fatal(err)
	}
	if envNil.Result.Available || envNil.Result.Library != "default" || !strings.Contains(envNil.Result.PreviewMarkdown, "Quarterly export") {
		t.Fatalf("unexpected nil-config result: %+v", envNil.Result)
	}

	// 4. Worksuite 403 verbcall.Error -> HTTP 200 {available: false, previewMarkdown}.
	callVerb = func(context.Context, *rest.Config, schema.GroupVersionResource, string, string, any, any) error {
		return &verbcall.Error{Verb: "create-document", Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"}
	}
	rec = post("arch-guide", `{"input":{}}`, &rest.Config{Host: "https://example.invalid"}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for forbidden worksuite fallback, got %d: %s", rec.Code, rec.Body.String())
	}
	var env403 struct {
		Result WorksuiteExportResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env403); err != nil {
		t.Fatal(err)
	}
	if env403.Result.Available || env403.Result.Created || !strings.Contains(env403.Result.PreviewMarkdown, "# Architecture Guide") {
		t.Fatalf("unexpected 403 fallback result: %+v", env403.Result)
	}

	// 5. Success calls virtual documentlibraries/default/create-document directly without pre-GET.
	var calledLib, calledVerb string
	callVerb = func(_ context.Context, _ *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		if gvr != worksuiteLibsGV {
			t.Fatalf("unexpected GVR: %v", gvr)
		}
		calledLib, calledVerb = name, verb
		m := input.(map[string]any)
		raw, _ := json.Marshal(map[string]any{
			"document": map[string]any{
				"name":  m["name"],
				"title": m["title"],
				"uid":   "doc-uid-1",
			},
		})
		return json.Unmarshal(raw, out)
	}
	rec = post("arch-guide", `{"input":{"title":"Arch Guide Export"}}`, &rest.Config{Host: "https://example.invalid"}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on success, got %d: %s", rec.Code, rec.Body.String())
	}
	if preGetLibrary {
		t.Fatal("must NEVER pre-GET documentlibraries/default before create-document")
	}
	if calledLib != "default" || calledVerb != "create-document" {
		t.Fatalf("expected default/create-document, got %s/%s", calledLib, calledVerb)
	}
	var envOK struct {
		Result WorksuiteExportResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envOK); err != nil {
		t.Fatal(err)
	}
	if !envOK.Result.Available || !envOK.Result.Created || envOK.Result.Document == nil || envOK.Result.Document.Title != "Arch Guide Export" {
		t.Fatalf("unexpected success result: %+v", envOK.Result)
	}

	// 6. Upstream 500 error maps to 502 (never 503 DatabaseUnavailable).
	callVerb = func(context.Context, *rest.Config, schema.GroupVersionResource, string, string, any, any) error {
		return errors.New("upstream boom")
	}
	rec = post("arch-guide", `{"input":{}}`, &rest.Config{Host: "https://example.invalid"}, true)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream failure, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestIntegrationToolsRBAC(t *testing.T) {
	origCallVerb := callVerb
	t.Cleanup(func() { callVerb = origCallVerb })
	callVerb = func(context.Context, *rest.Config, schema.GroupVersionResource, string, string, any, any) error {
		return &verbcall.Error{Verb: "create-document", Status: http.StatusNotFound, Code: "NotFound"}
	}

	client := newTestDynamicClient(docPageUnstructured("onboarding", "Onboarding", "handbook", "# Welcome"))
	toolMap := map[string]addon.Tool{}
	for _, tl := range tools(nil) {
		toolMap[tl.Name] = tl
	}

	// get_integrations denied -> error.
	withAccess(t, false)
	if _, err := toolMap["get_integrations"].Handle(t.Context(), testCall("team1", "", "", client, nil), nil); err == nil {
		t.Fatal("expected RBAC error from get_integrations")
	}

	// get_integrations allowed -> IntegrationsResponse.
	withAccess(t, true)
	out, err := toolMap["get_integrations"].Handle(t.Context(), testCall("team1", "", "", client, nil), nil)
	if err != nil {
		t.Fatalf("get_integrations failed: %v", err)
	}
	if _, ok := out.(IntegrationsResponse); !ok {
		t.Fatalf("unexpected type: %T", out)
	}

	// export_page_to_worksuite denied -> error.
	withAccess(t, false)
	if _, err := toolMap["export_page_to_worksuite"].Handle(t.Context(), testCall("team1", "", "", client, nil), json.RawMessage(`{"name":"onboarding"}`)); err == nil {
		t.Fatal("expected RBAC error from export_page_to_worksuite")
	}

	// export_page_to_worksuite allowed with unavailable Worksuite -> fallback previewMarkdown.
	withAccess(t, true)
	res, err := toolMap["export_page_to_worksuite"].Handle(t.Context(), testCall("team1", "", "", client, &rest.Config{Host: "https://example.invalid"}), json.RawMessage(`{"name":"onboarding"}`))
	if err != nil {
		t.Fatalf("export_page_to_worksuite failed: %v", err)
	}
	exp, ok := res.(WorksuiteExportResult)
	if !ok || exp.Available || !strings.Contains(exp.PreviewMarkdown, "# Onboarding") {
		t.Fatalf("unexpected export result: %+v", res)
	}
}

func TestHandleDomainErrorMappings(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"verbcall 400", &verbcall.Error{Verb: "v", Status: 400, Code: "BadInput", Message: "bad"}, http.StatusBadRequest},
		{"verbcall 422", &verbcall.Error{Verb: "v", Status: 422, Code: "Invalid", Message: "invalid"}, http.StatusUnprocessableEntity},
		{"verbcall 500", &verbcall.Error{Verb: "v", Status: 500, Code: "Boom", Message: "boom"}, http.StatusBadGateway},
		{"k8s invalid", apierrors.NewInvalid(schema.GroupKind{Group: "g", Kind: "K"}, "n", nil), http.StatusBadRequest},
		{"k8s bad request", apierrors.NewBadRequest("bad"), http.StatusBadRequest},
		{"k8s not found", apierrors.NewNotFound(schema.GroupResource{Group: "g", Resource: "r"}, "n"), http.StatusNotFound},
		{"k8s forbidden", apierrors.NewForbidden(schema.GroupResource{Group: "g", Resource: "r"}, "n", errors.New("no")), http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			handleDomainError(rec, req, tc.err)
			if rec.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "DatabaseUnavailable") {
				t.Fatalf("must never map to DatabaseUnavailable: %s", rec.Body.String())
			}
		})
	}
}

func TestExternalRBACGuardsNoConfusedDeputy(t *testing.T) {
	origCheck := checkResourceAccess
	origCallVerb := callVerb
	t.Cleanup(func() {
		checkResourceAccess = origCheck
		callVerb = origCallVerb
	})

	var externalListHit bool
	client := newTestDynamicClient(
		docPageUnstructured("guide", "Guide", "engineering", "# Guide"),
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "Document",
			"metadata": map[string]any{"name": "secret-doc"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "Repository",
			"metadata": map[string]any{"name": "secret-repo"},
		}},
	)
	client.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetResource().Group != wikiv1alpha1.GroupName {
			externalListHit = true
		}
		return false, nil, nil
	})

	// Allow ONLY wiki docpages, deny all external platform groups.
	checkResourceAccess = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		return attrs.Group == wikiv1alpha1.GroupName, nil
	}

	// 1. GET /integrations must degrade all 4 to available: false without touching call.Workspace.
	var integEp addon.Endpoint
	for _, ep := range endpoints(nil) {
		if ep.Name == "integrations" {
			integEp = ep
		}
	}
	rec := httptest.NewRecorder()
	integEp.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), testCall("team1", "integrations", "", client, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if externalListHit {
		t.Fatal("external platform group was listed despite caller RBAC denial")
	}
	var env struct {
		Result IntegrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"worksuite", "code", "planner", "agents"} {
		if st := env.Result.Integrations[name]; st.Available {
			t.Fatalf("expected %s unavailable when caller denied external list, got %+v", name, st)
		}
	}

	// 2. export-to-worksuite must NOT invoke callVerb when caller lacks Worksuite create permission.
	var verbCalled bool
	callVerb = func(context.Context, *rest.Config, schema.GroupVersionResource, string, string, any, any) error {
		verbCalled = true
		return nil
	}
	var exportVerb addon.Verb
	for _, v := range verbs(nil) {
		if v.Resource == "docpages" && v.Name == "export-to-worksuite" {
			exportVerb = v
		}
	}
	rec = httptest.NewRecorder()
	exportVerb.Handle(
		rec,
		httptest.NewRequest(http.MethodPost, "/docpages/guide/export-to-worksuite", bytes.NewBufferString(`{"input":{}}`)),
		testCall("team1", "docpages/export-to-worksuite", "guide", client, &rest.Config{Host: "https://example.invalid"}),
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback, got %d: %s", rec.Code, rec.Body.String())
	}
	if verbCalled {
		t.Fatal("Worksuite create-document verb called despite caller RBAC denial")
	}
	var expEnv struct {
		Result WorksuiteExportResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &expEnv); err != nil {
		t.Fatal(err)
	}
	if expEnv.Result.Available || expEnv.Result.Created || !strings.Contains(expEnv.Result.PreviewMarkdown, "# Guide") {
		t.Fatalf("unexpected denied-worksuite fallback: %+v", expEnv.Result)
	}

	// 3. Also deny documents create while allowing documentlibraries subresource create-document.
	var sawSubresource bool
	checkResourceAccess = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		if attrs.Group == worksuiteLibsGV.Group && attrs.Resource == "documentlibraries" && attrs.Subresource == "create-document" && attrs.Verb == "create" {
			sawSubresource = true
			return true, nil
		}
		if attrs.Group == worksuiteDocsGV.Group && attrs.Resource == "documents" && attrs.Verb == "create" {
			return false, nil
		}
		return true, nil
	}
	rec = httptest.NewRecorder()
	exportVerb.Handle(
		rec,
		httptest.NewRequest(http.MethodPost, "/docpages/guide/export-to-worksuite", bytes.NewBufferString(`{"input":{}}`)),
		testCall("team1", "docpages/export-to-worksuite", "guide", client, &rest.Config{Host: "https://example.invalid"}),
	)
	if !sawSubresource {
		t.Fatal("expected SAR check with Resource=documentlibraries and Subresource=create-document")
	}
	if verbCalled {
		t.Fatal("Worksuite create-document verb called despite documents create denial")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback when documents create denied, got %d", rec.Code)
	}

	// 4. Empty name rejected before checkResourceAccess on save/publish/get_page_revisions tools.
	var authChecked bool
	checkResourceAccess = func(context.Context, addon.Call, authorizationv1.ResourceAttributes) (bool, error) {
		authChecked = true
		return true, nil
	}
	for _, tl := range tools(nil) {
		if tl.Name == "save_wiki_revision" || tl.Name == "publish_wiki_page" || tl.Name == "get_page_revisions" {
			authChecked = false
			args := json.RawMessage(`{"name":"  ","bodyMarkdown":"x"}`)
			if tl.Name != "save_wiki_revision" {
				args = json.RawMessage(`{"name":"  "}`)
			}
			if _, err := tl.Handle(t.Context(), testCall("team1", "", "", client, nil), args); err == nil {
				t.Fatalf("tool %s accepted empty name", tl.Name)
			}
			if authChecked {
				t.Fatalf("tool %s called checkResourceAccess on empty name", tl.Name)
			}
		}
	}
}
