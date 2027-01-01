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

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
)

func newTestDynamicClient(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	_ = feedbackv1alpha1.AddToScheme(scheme)
	listKinds := map[schema.GroupVersionResource]string{
		featureRequestsGVR: "FeatureRequestList",
		feedbackBoardsGVR:  "FeedbackBoardList",
		changelogGVR:       "ChangelogEntryList",
		factoryPipesGVR:    "PipelineList",
		factoryItemsGVR:    "WorkItemList",
		plannerBoardsGV:    "BoardList",
		plannerIssuesGV:    "IssueList",
		worksuiteDocsGV:    "DocumentList",
		worksuiteLibsGV:    "DocumentLibraryList",
		codeReposGVR:       "RepositoryList",
		codePRsGVR:         "PullRequestList",
		agentsGVR:          "AgentList",
		agentRunsGVR:       "RunList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds, objs...)
}

func withAccess(t *testing.T, allowed bool) {
	t.Helper()
	orig := checkResourceAccess
	checkResourceAccess = func(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
		return allowed, nil
	}
	t.Cleanup(func() { checkResourceAccess = orig })
}

func testCall(cluster, name string, dyn *dynamicfake.FakeDynamicClient, cfg *rest.Config) addon.Call {
	return addon.Call{
		Request:   virtualworkspace.Request{Cluster: cluster, Name: name},
		Workspace: dyn,
		Config:    cfg,
	}
}

func sampleRequestUnstructured(name, uid string) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": feedbackv1alpha1.SchemeGroupVersion.String(),
			"kind":       "FeatureRequest",
			"metadata": map[string]any{
				"name": name,
				"uid":  uid,
			},
			"spec": map[string]any{
				"boardRef":      "core-platform",
				"title":         "SAML SSO & SCIM",
				"description":   "Enterprise directory sync for Okta and Entra ID.",
				"status":        "planned",
				"category":      "security",
				"targetQuarter": "Q1 2027",
				"tags":          []any{"enterprise", "sso"},
			},
			"status": map[string]any{
				"voteCount":      int64(4),
				"commentCount":   int64(2),
				"impactARRCents": int64(57500000),
				"priorityScore":  "159.9",
			},
		},
	}
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	dyn := newTestDynamicClient()
	dyn.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		gvr := action.GetResource()
		if gvr.Group == "worksuite.railgrid.ai" {
			return true, nil, &meta.NoResourceMatchError{PartialResource: gvr}
		}
		if gvr.Group == "factory.providers.railgrid.ai" {
			return true, nil, apierrors.NewForbidden(gvr.GroupResource(), "", nil)
		}
		if gvr.Group == "planner.providers.railgrid.ai" {
			return true, nil, apierrors.NewUnauthorized("unauthenticated")
		}
		return true, nil, apierrors.NewNotFound(gvr.GroupResource(), "")
	})

	eps := endpoints(nil)
	var integEp addon.Endpoint
	for _, ep := range eps {
		if ep.Name == "integrations" {
			integEp = ep
		}
	}
	if integEp.Handle == nil {
		t.Fatal("missing integrations endpoint")
	}

	// RBAC denied -> 403
	withAccess(t, false)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	integEp.Handle(rec, req, testCall("ws1", "", dyn, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when denied, got %d: %s", rec.Code, rec.Body.String())
	}

	// RBAC allowed -> 200 with all 5 integrations cleanly degraded
	withAccess(t, true)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/integrations", nil)
	integEp.Handle(rec, req, testCall("ws1", "", dyn, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on degraded integrations, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result IntegrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Result.Order) != 5 {
		t.Fatalf("expected 5 integrations in order, got %v", env.Result.Order)
	}
	for _, key := range env.Result.Order {
		st := env.Result.Integrations[key]
		if st.Available {
			t.Fatalf("expected %s to degrade to available=false", key)
		}
		if st.Reason == "" {
			t.Fatalf("expected %s to include a non-empty reason", key)
		}
	}
}

func TestIntegrationsProbeConnected(t *testing.T) {
	dyn := newTestDynamicClient(
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "Document",
			"metadata": map[string]any{"name": "prd-sso"},
			"spec":     map[string]any{"title": "SSO Spec"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1", "kind": "Pipeline",
			"metadata": map[string]any{"name": "core-pipe"},
			"spec":     map[string]any{"displayName": "Core Repo", "repositoryRef": "railgrid-core"},
			"status":   map[string]any{"ready": true},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "planner.providers.railgrid.ai/v1alpha1", "kind": "Board",
			"metadata": map[string]any{"name": "eng-board"},
			"status":   map[string]any{"name": "Engineering", "key": "ENG", "ready": true},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "planner.providers.railgrid.ai/v1alpha1", "kind": "Issue",
			"metadata": map[string]any{"name": "eng-42"},
			"spec":     map[string]any{"title": "Implement SAML SSO", "board": "eng-board", "statusCategory": "inProgress", "source": map[string]any{"key": "ENG-42", "kind": "linear", "id": "42"}},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "Repository",
			"metadata": map[string]any{"name": "railgrid-core"},
			"spec":     map[string]any{"owner": "acme", "name": "core"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "PullRequest",
			"metadata": map[string]any{"name": "pr-101"},
			"spec":     map[string]any{"title": "feat: saml sso callback", "repositoryRef": "railgrid-core", "branch": "feat/saml-sso"},
			"status":   map[string]any{"phase": "open", "number": int64(101)},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1", "kind": "Agent",
			"metadata": map[string]any{"name": "strategist"},
			"spec":     map[string]any{"displayName": "Product Strategist"},
		}},
	)
	resp := probeIntegrations(t.Context(), testCall("ws1", "", dyn, nil))
	for _, key := range []string{"worksuite", "factory", "planner", "code", "agents"} {
		if !resp.Integrations[key].Available {
			t.Fatalf("expected %s available=true, got %+v", key, resp.Integrations[key])
		}
	}
	if resp.Integrations["planner"].SecondaryCount != 1 {
		t.Fatalf("expected 1 planner issue, got %d", resp.Integrations["planner"].SecondaryCount)
	}
	if resp.Integrations["code"].SecondaryCount != 1 {
		t.Fatalf("expected 1 code PR, got %d", resp.Integrations["code"].SecondaryCount)
	}
}

func TestCreatePRDDocVirtualContractAndFallback(t *testing.T) {
	orig := callVerb
	defer func() { callVerb = orig }()

	dyn := newTestDynamicClient(sampleRequestUnstructured("saml-sso", "uid-1"))
	var preGetDefault bool
	dyn.PrependReactor("get", "documentlibraries", func(action k8stesting.Action) (bool, runtime.Object, error) {
		preGetDefault = true
		return true, nil, apierrors.NewNotFound(worksuiteLibsGV.GroupResource(), "default")
	})

	vs := verbs(nil)
	var prdVerb addon.Verb
	for _, v := range vs {
		if v.Name == "create-prd-doc" {
			prdVerb = v
		}
	}

	// 1. RBAC denied -> 403
	withAccess(t, false)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/create-prd-doc", bytes.NewBufferString(`{"input":{}}`))
	prdVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when denied, got %d", rec.Code)
	}

	// 2. nil call.Config -> HTTP 200 {available:false, previewMarkdown}
	withAccess(t, true)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/create-prd-doc", bytes.NewBufferString(`{"input":{}}`))
	prdVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on nil Config, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result WorksuitePRDResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || !strings.Contains(env.Result.PreviewMarkdown, "# PRD: SAML SSO & SCIM") {
		t.Fatalf("unexpected fallback result: %+v", env.Result)
	}

	// 3. *verbcall.Error 403 -> HTTP 200 {available:false, previewMarkdown}
	callVerb = func(_ context.Context, _ *rest.Config, gvr schema.GroupVersionResource, name, verb string, _, _ any) error {
		if gvr.Resource != "documentlibraries" || name != "default" || verb != "create-document" {
			t.Fatalf("unexpected verbcall target: %v %s/%s", gvr, name, verb)
		}
		return &verbcall.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "denied"}
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/create-prd-doc", bytes.NewBufferString(`{"input":{}}`))
	prdVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn, &rest.Config{}))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on 403 verbcall, got %d", rec.Code)
	}
	if preGetDefault {
		t.Fatal("must NEVER pre-GET documentlibraries/default")
	}

	// 4. Success -> HTTP 200 {available:true, created:true}
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, _, _ string, _, out any) error {
		raw, _ := json.Marshal(map[string]any{"document": map[string]any{"name": "prd-saml-sso-1234", "title": "PRD: SAML SSO & SCIM", "uid": "doc-uid"}})
		return json.Unmarshal(raw, out)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/create-prd-doc", bytes.NewBufferString(`{"input":{}}`))
	prdVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn, &rest.Config{}))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on success, got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Result.Available || !env.Result.Created || env.Result.Document == nil || env.Result.Document.Name != "prd-saml-sso-1234" {
		t.Fatalf("unexpected success result: %+v", env.Result)
	}

	// 5. Non-optional *verbcall.Error (500) maps cleanly via errors.As (never 503 DatabaseUnavailable)
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, _, _ string, _, _ any) error {
		return &verbcall.Error{Status: http.StatusInternalServerError, Code: "upstream_boom", Message: "boom"}
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/create-prd-doc", bytes.NewBufferString(`{"input":{}}`))
	prdVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn, &rest.Config{}))
	if rec.Code == http.StatusServiceUnavailable {
		t.Fatalf("must not map verbcall.Error to 503 DatabaseUnavailable, got %d", rec.Code)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 from verbcall.Error, got %d", rec.Code)
	}
}

func TestPromoteToFactoryStrictDraftAndSchemaLag(t *testing.T) {
	pipe := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "Pipeline",
			"metadata":   map[string]any{"name": "core-pipe"},
			"spec":       map[string]any{"displayName": "Core Repo"},
		},
	}
	dyn := newTestDynamicClient(sampleRequestUnstructured("saml-sso", "uid-1"), pipe)

	var seenState string
	dyn.PrependReactor("create", "workitems", func(action k8stesting.Action) (bool, runtime.Object, error) {
		create := action.(k8stesting.CreateAction)
		obj := create.GetObject().(*unstructured.Unstructured)
		seenState, _, _ = unstructured.NestedString(obj.Object, "spec", "state")
		return false, obj, nil
	})

	vs := verbs(nil)
	var promoVerb addon.Verb
	for _, v := range vs {
		if v.Name == "promote-to-factory" {
			promoVerb = v
		}
	}

	// 1. RBAC denied -> 403
	withAccess(t, false)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/promote-to-factory", bytes.NewBufferString(`{"input":{}}`))
	promoVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when denied, got %d", rec.Code)
	}

	// 2. Success strictly enforces state == "Draft"
	withAccess(t, true)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/promote-to-factory", bytes.NewBufferString(`{"input":{}}`))
	promoVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on success, got %d: %s", rec.Code, rec.Body.String())
	}
	if seenState != "Draft" {
		t.Fatalf("Factory WorkItem MUST strictly force spec.state=Draft, got %q", seenState)
	}
	var env struct {
		Result PromoteFactoryResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Result.Created || env.Result.State != "Draft" || !strings.Contains(env.Result.ManifestYAML, "state: Draft") {
		t.Fatalf("unexpected promote result: %+v", env.Result)
	}

	// 3. Schema lag (BadRequest rejecting Draft) -> HTTP 200 {available:false, schemaLag:true, manifestYAML, manifestJSON}
	dyn2 := newTestDynamicClient(sampleRequestUnstructured("saml-sso", "uid-1"), pipe)
	dyn2.PrependReactor("create", "workitems", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewBadRequest(`WorkItem.factory.providers.railgrid.ai is invalid: spec.state: Unsupported value: "Draft": supported values: "Active", "Paused", "Cancelled"`)
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/featurerequests/saml-sso/promote-to-factory", bytes.NewBufferString(`{"input":{}}`))
	promoVerb.Handle(rec, req, testCall("ws1", "saml-sso", dyn2, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on schema lag, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || !env.Result.SchemaLag || env.Result.ManifestYAML == "" || env.Result.ManifestJSON == "" {
		t.Fatalf("expected available=false schemaLag=true with manifests, got %+v", env.Result)
	}
}

func TestCommentsAndVotesIDORGuard(t *testing.T) {
	withAccess(t, true)
	dyn := newTestDynamicClient(sampleRequestUnstructured("saml-sso", "uid-real"))
	eps := endpoints(nil)
	var commentsEp, votesEp addon.Endpoint
	for _, ep := range eps {
		if ep.Name == "comments" {
			commentsEp = ep
		}
		if ep.Name == "votes" {
			votesEp = ep
		}
	}

	for name, ep := range map[string]addon.Endpoint{"comments": commentsEp, "votes": votesEp} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/"+name+"?request=saml-sso&requestUID=uid-wrong", nil)
		ep.Handle(rec, req, testCall("ws1", "", dyn, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s expected 400 on mismatched requestUID, got %d: %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestNewMCPToolsRBAC(t *testing.T) {
	dyn := newTestDynamicClient(sampleRequestUnstructured("saml-sso", "uid-1"))
	toolMap := map[string]addon.Tool{}
	for _, tool := range tools(nil) {
		toolMap[tool.Name] = tool
	}
	for _, name := range []string{"get_integrations", "create_prd_doc", "promote_to_factory"} {
		tool, ok := toolMap[name]
		if !ok {
			t.Fatalf("missing MCP tool %q", name)
		}
		args := json.RawMessage(`{}`)
		if name != "get_integrations" {
			args = json.RawMessage(`{"request":"saml-sso"}`)
		}
		withAccess(t, false)
		if _, err := tool.Handle(t.Context(), testCall("ws1", "", dyn, nil), args); err == nil {
			t.Fatalf("MCP tool %q must fail when RBAC denied", name)
		}
		withAccess(t, true)
		res, err := tool.Handle(t.Context(), testCall("ws1", "", dyn, nil), args)
		if err != nil {
			t.Fatalf("MCP tool %q unexpectedly failed when allowed: %v", name, err)
		}
		if res == nil {
			t.Fatalf("MCP tool %q returned nil result", name)
		}
	}
}
