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
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
)

func newTestDynamicClient(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	_ = vendorsv1alpha1.AddToScheme(scheme)
	listKinds := map[schema.GroupVersionResource]string{
		vendorsRes:         "VendorList",
		securityReviewsRes: "SecurityReviewList",
		worksuiteDocsGV:    "DocumentList",
		worksuiteLibsGV:    "DocumentLibraryList",
		codeReposGVR:       "RepositoryList",
		codePRsGVR:         "PullRequestList",
		agentsGVR:          "AgentList",
		agentRunsGVR:       "RunList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds, objs...)
}

func withAccess(t *testing.T, fn func(authorizationv1.ResourceAttributes) bool) {
	t.Helper()
	orig := checkResourceAccess
	checkResourceAccess = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		return fn(attrs), nil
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

func sampleVendorUnstructured(name, uid string) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": vendorsv1alpha1.SchemeGroupVersion.String(),
			"kind":       "Vendor",
			"metadata":   map[string]any{"name": name, "uid": uid},
			"spec": map[string]any{
				"displayName":        "Snowflake",
				"domain":             "snowflake.com",
				"category":           "data",
				"department":         "Data Platform",
				"status":             "active",
				"riskTier":           "critical",
				"dataClassification": "restricted",
				"annualSpendCents":   int64(18400000),
				"renewalDate":        "2027-01-25",
				"autoRenew":          true,
				"soc2ExpiresAt":      "2027-01-15",
				"dpaSigned":          true,
				"dpaExpiresAt":       "2027-08-01",
				"ssoEnabled":         true,
				"subprocessor":       true,
			},
		},
	}
}

func sampleReviewUnstructured(name, uid, vendorRef string) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": vendorsv1alpha1.SchemeGroupVersion.String(),
			"kind":       "SecurityReview",
			"metadata":   map[string]any{"name": name, "uid": uid},
			"spec": map[string]any{
				"vendorRef":     vendorRef,
				"title":         "Snowflake annual review",
				"reviewType":    "annual",
				"reviewerEmail": "sec@acme.example",
				"status":        "in_progress",
				"targetDate":    "2027-01-12",
				"summary":       "Annual SOC 2 Type II and DPA renewal check.",
			},
		},
	}
}

func TestEmbeddedSkillAndOptionalUses(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("definition.Generate failed: %v", err)
	}
	if len(def.Uses) != 3 {
		t.Fatalf("expected 3 optional Uses (worksuite, code, agents), got %d", len(def.Uses))
	}
	reqMap := map[string]bool{}
	for _, req := range def.Spec.Requires {
		reqMap[req.Name] = req.Optional
	}
	for _, use := range def.Uses {
		opt, ok := reqMap[use.Addon]
		if !ok || !opt {
			t.Fatalf("Use %q must have {Name: %q, Optional: true} in Spec.Requires", use.Addon, use.Addon)
		}
	}
	data, err := fs.ReadFile(def.Skills, "vendor-risk-ops/SKILL.md")
	if err != nil {
		t.Fatalf("embedded skill missing: %v", err)
	}
	content := string(data)
	for _, want := range []string{"name: vendor-risk-ops", "tags: [vendors, security, tprm, spend]", "publish_risk_memo"} {
		if !strings.Contains(content, want) {
			t.Fatalf("SKILL.md missing %q", want)
		}
	}
}

func TestIsOptionalAPIUnavailable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"not found", apierrors.NewNotFound(worksuiteDocsGV.GroupResource(), "doc"), true},
		{"forbidden", apierrors.NewForbidden(codeReposGVR.GroupResource(), "", nil), true},
		{"unauthorized", apierrors.NewUnauthorized("nope"), true},
		{"method unsupported", apierrors.NewMethodNotSupported(agentsGVR.GroupResource(), "POST"), true},
		{"no match", &meta.NoResourceMatchError{PartialResource: worksuiteDocsGV}, true},
		{"verbcall 401", &verbcall.Error{Status: 401, Code: "Unauthorized"}, true},
		{"verbcall 403", &verbcall.Error{Status: 403, Code: "Forbidden"}, true},
		{"verbcall 404", &verbcall.Error{Status: 404, Code: "NotFound"}, true},
		{"verbcall 405", &verbcall.Error{Status: 405, Code: "MethodNotAllowed"}, true},
		{"verbcall 500", &verbcall.Error{Status: 500, Code: "InternalError", Message: "boom"}, false},
		{"no client config", errors.New("create-document: no client config"), true},
	}
	for _, tc := range cases {
		if got := isOptionalAPIUnavailable(tc.err); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	dyn := newTestDynamicClient()
	dyn.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		gvr := action.GetResource()
		switch gvr.Group {
		case "worksuite.railgrid.ai":
			return true, nil, &meta.NoResourceMatchError{PartialResource: gvr}
		case "code.railgrid.ai":
			return true, nil, apierrors.NewForbidden(gvr.GroupResource(), "", nil)
		default:
			return true, nil, apierrors.NewNotFound(gvr.GroupResource(), "")
		}
	})

	var integEp addon.Endpoint
	for _, ep := range endpoints(nil) {
		if ep.Name == "integrations" {
			integEp = ep
		}
	}
	if integEp.Handle == nil {
		t.Fatal("missing integrations endpoint")
	}

	withAccess(t, func(authorizationv1.ResourceAttributes) bool { return false })
	rec := httptest.NewRecorder()
	integEp.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), testCall("ws1", "", dyn, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when denied, got %d: %s", rec.Code, rec.Body.String())
	}

	withAccess(t, func(authorizationv1.ResourceAttributes) bool { return true })
	rec = httptest.NewRecorder()
	integEp.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), testCall("ws1", "", dyn, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on degraded integrations, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result IntegrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Result.Order) != 3 {
		t.Fatalf("expected 3 integrations, got %v", env.Result.Order)
	}
	for _, k := range env.Result.Order {
		st := env.Result.Integrations[k]
		if st.Available {
			t.Fatalf("expected %s unavailable", k)
		}
		if st.Reason == "" {
			t.Fatalf("expected %s reason", k)
		}
	}
}

func TestIntegrationsProbeConnected(t *testing.T) {
	dyn := newTestDynamicClient(
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "Document",
			"metadata": map[string]any{"name": "memo-1"},
			"spec":     map[string]any{"title": "Q4 Risk Memo"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "Repository",
			"metadata": map[string]any{"name": "sec-repo"},
			"spec":     map[string]any{"owner": "acme", "name": "security"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "PullRequest",
			"metadata": map[string]any{"name": "pr-7"},
			"spec":     map[string]any{"title": "Add vendor SSO checklist", "repositoryRef": "sec-repo", "branch": "feat/sso"},
			"status":   map[string]any{"phase": "open", "number": int64(7)},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1", "kind": "Agent",
			"metadata": map[string]any{"name": "tprm-analyst"},
			"spec":     map[string]any{"displayName": "TPRM Analyst"},
		}},
	)
	withAccess(t, func(authorizationv1.ResourceAttributes) bool { return true })
	resp := probeIntegrations(t.Context(), testCall("ws1", "", dyn, nil))
	for _, k := range []string{"worksuite", "code", "agents"} {
		if !resp.Integrations[k].Available {
			t.Fatalf("expected %s available, got %+v", k, resp.Integrations[k])
		}
	}
	if resp.Integrations["code"].SecondaryCount != 1 {
		t.Fatalf("expected 1 PR in code, got %d", resp.Integrations["code"].SecondaryCount)
	}

	// Confused-deputy guard: caller denied external GVRs must NOT receive external resources.
	listedExternal := false
	dyn.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		g := action.GetResource().Group
		if g != vendorsv1alpha1.GroupName {
			listedExternal = true
		}
		return false, nil, nil
	})
	withAccess(t, func(attrs authorizationv1.ResourceAttributes) bool {
		return attrs.Group == vendorsv1alpha1.GroupName
	})
	deniedResp := probeIntegrations(t.Context(), testCall("ws1", "", dyn, nil))
	for _, k := range []string{"worksuite", "code", "agents"} {
		if deniedResp.Integrations[k].Available || deniedResp.Integrations[k].Count != 0 {
			t.Fatalf("confused deputy: expected %s unavailable when caller lacks RBAC, got %+v", k, deniedResp.Integrations[k])
		}
	}
	if listedExternal {
		t.Fatalf("confused deputy: call.Workspace.List was invoked for external GVR despite caller RBAC denial")
	}
}

func TestPublishRiskMemoVirtualContractAndRBAC(t *testing.T) {
	orig := callVerb
	defer func() { callVerb = orig }()

	dyn := newTestDynamicClient(
		sampleVendorUnstructured("snowflake-cloud", "v-uid-1"),
		sampleReviewUnstructured("sf-annual-1", "r-uid-1", "snowflake-cloud"),
	)
	var preGetDefault bool
	dyn.PrependReactor("get", "documentlibraries", func(action k8stesting.Action) (bool, runtime.Object, error) {
		preGetDefault = true
		return true, nil, apierrors.NewNotFound(worksuiteLibsGV.GroupResource(), "default")
	})

	var verb addon.Verb
	for _, v := range verbs(nil) {
		if v.Name == "publish-risk-memo" {
			verb = v
		}
	}
	if verb.Handle == nil {
		t.Fatal("missing publish-risk-memo verb")
	}

	// 1. Denied securityreviews get -> 403
	withAccess(t, func(authorizationv1.ResourceAttributes) bool { return false })
	rec := httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/securityreviews/sf-annual-1/publish-risk-memo", bytes.NewBufferString(`{"input":{}}`)), testCall("ws1", "sf-annual-1", dyn, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// 2. Allowed securityreviews get, DENIED parent vendor get -> no vendor spend leaked, HTTP 200 fallback
	withAccess(t, func(attrs authorizationv1.ResourceAttributes) bool {
		return attrs.Resource == securityReviewsRes.Resource
	})
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/securityreviews/sf-annual-1/publish-risk-memo", bytes.NewBufferString(`{"input":{}}`)), testCall("ws1", "sf-annual-1", dyn, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback with nil config, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result WorksuiteRiskMemoResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || env.Result.Created {
		t.Fatalf("expected unavailable fallback, got %+v", env.Result)
	}
	if strings.Contains(env.Result.PreviewMarkdown, "$184000.00") {
		t.Fatalf("IDOR: parent vendor spend leaked when vendor get was denied!")
	}
	if !strings.Contains(env.Result.PreviewMarkdown, "Snowflake annual review") {
		t.Fatalf("expected review title in previewMarkdown")
	}

	// 3. Allowed both, verbcall returns 403 -> HTTP 200 graceful fallback (never 500)
	withAccess(t, func(authorizationv1.ResourceAttributes) bool { return true })
	callVerb = func(ctx context.Context, cfg *rest.Config, gvr schema.GroupVersionResource, name, verbName string, input, out any) error {
		if gvr != worksuiteLibsGV || name != "default" || verbName != "create-document" {
			t.Fatalf("unexpected verbcall target: %s %s %s", gvr.String(), name, verbName)
		}
		return &verbcall.Error{Status: 403, Code: "Forbidden", Message: "addon cannot write documents"}
	}
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/securityreviews/sf-annual-1/publish-risk-memo", bytes.NewBufferString(`{"input":{"notes":"Board review"}}`)), testCall("ws1", "sf-annual-1", dyn, &rest.Config{Host: "https://example.invalid"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on 403 fallback, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || !strings.Contains(env.Result.PreviewMarkdown, "$184000.00") || !strings.Contains(env.Result.PreviewMarkdown, "Board review") {
		t.Fatalf("unexpected 403 fallback result: %+v", env.Result)
	}

	// 3.5. Caller allowed vendors/reviews, DENIED Worksuite create-document -> HTTP 200 fallback, callVerb NOT invoked
	verbCalled := false
	sawSubresourceSAR := false
	callVerb = func(ctx context.Context, cfg *rest.Config, gvr schema.GroupVersionResource, name, verbName string, input, out any) error {
		verbCalled = true
		return nil
	}
	withAccess(t, func(attrs authorizationv1.ResourceAttributes) bool {
		if attrs.Group == worksuiteLibsGV.Group && attrs.Resource == worksuiteLibsGV.Resource && attrs.Subresource == "create-document" {
			sawSubresourceSAR = true
		}
		return attrs.Group == vendorsv1alpha1.GroupName
	})
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/securityreviews/sf-annual-1/publish-risk-memo", bytes.NewBufferString(`{"input":{}}`)), testCall("ws1", "sf-annual-1", dyn, &rest.Config{Host: "https://example.invalid"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback when caller denied worksuite create, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || env.Result.Created || !strings.Contains(env.Result.PreviewMarkdown, "Snowflake annual review") {
		t.Fatalf("unexpected denied-worksuite fallback: %+v", env.Result)
	}
	if !sawSubresourceSAR {
		t.Fatalf("expected SubjectAccessReview with Resource=%q Subresource=%q", worksuiteLibsGV.Resource, "create-document")
	}
	if verbCalled {
		t.Fatalf("confused deputy: callVerb was invoked despite caller lacking Worksuite create RBAC")
	}

	// 4. Success calling virtual documentlibraries/default/create-document directly
	withAccess(t, func(authorizationv1.ResourceAttributes) bool { return true })
	callVerb = func(ctx context.Context, cfg *rest.Config, gvr schema.GroupVersionResource, name, verbName string, input, out any) error {
		raw := `{"document":{"name":"risk-memo-sf-annual-1-abc","title":"Risk Memo: Snowflake annual review","uid":"doc-uid-1"}}`
		return json.Unmarshal([]byte(raw), out)
	}
	rev := sampleReviewUnstructured("sf-annual-1", "r-uid-1", "snowflake-cloud")
	_ = rev
	res, err := publishRiskMemoToWorksuite(t.Context(), nil, testCall("ws1", "sf-annual-1", dyn, &rest.Config{Host: "https://example.invalid"}),
		func() *vendorsv1alpha1.SecurityReview {
			var r vendorsv1alpha1.SecurityReview
			_ = runtime.DefaultUnstructuredConverter.FromUnstructured(rev.Object, &r)
			return &r
		}(),
		func() *vendorsv1alpha1.Vendor {
			var v vendorsv1alpha1.Vendor
			_ = runtime.DefaultUnstructuredConverter.FromUnstructured(sampleVendorUnstructured("snowflake-cloud", "v-uid-1").Object, &v)
			return &v
		}(),
		PublishRiskMemoInput{}, time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if !res.Available || !res.Created || res.Document == nil || res.Document.Name != "risk-memo-sf-annual-1-abc" {
		t.Fatalf("unexpected publish success: %+v", res)
	}
	if preGetDefault {
		t.Fatalf("must NEVER pre-GET documentlibraries/default")
	}
}

func TestHandleDomainErrorMapsVerbcallAndK8s(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"invalid", apierrors.NewInvalid(vendorsv1alpha1.SchemeGroupVersion.WithKind("Vendor").GroupKind(), "x", nil), http.StatusBadRequest},
		{"bad request", apierrors.NewBadRequest("bad"), http.StatusBadRequest},
		{"forbidden", apierrors.NewForbidden(vendorsRes.GroupResource(), "x", nil), http.StatusForbidden},
		{"unauthorized", apierrors.NewUnauthorized("unauth"), http.StatusUnauthorized},
		{"not found", apierrors.NewNotFound(vendorsRes.GroupResource(), "x"), http.StatusNotFound},
		{"conflict", apierrors.NewConflict(vendorsRes.GroupResource(), "x", errors.New("stale")), http.StatusConflict},
		{"verbcall 403", &verbcall.Error{Status: 403, Code: "Forbidden", Message: "nope"}, http.StatusForbidden},
		{"verbcall 400", &verbcall.Error{Status: 400, Code: "BadInput", Message: "invalid"}, http.StatusBadRequest},
		{"verbcall 500 -> 502", &verbcall.Error{Status: 500, Code: "Internal", Message: "boom"}, http.StatusBadGateway},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		handleDomainError(rec, req, tc.err)
		if rec.Code != tc.want {
			t.Errorf("%s: got HTTP %d, want %d (body: %s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
		if rec.Code == http.StatusServiceUnavailable {
			t.Errorf("%s: must NOT map to 503 DatabaseUnavailable", tc.name)
		}
	}
}
