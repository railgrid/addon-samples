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
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/approvals/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
)

func newTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := approvalsv1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func newFakeDyn(t *testing.T, objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	t.Helper()
	gvrToListKind := map[schema.GroupVersionResource]string{
		approvalPolicies:      "ApprovalPolicyList",
		approvalRequests:      "ApprovalRequestList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		worksuiteDocumentsGVR: "DocumentList",
		factoryPipelinesGVR:   "PipelineList",
		factoryWorkItemsGVR:   "WorkItemList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(t), gvrToListKind, objects...)
}

func withAllowed(t *testing.T, fn func(ctx context.Context, attrs authorizationv1.ResourceAttributes) (bool, error)) {
	t.Helper()
	orig := checkAllowed
	checkAllowed = func(ctx context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		return fn(ctx, attrs)
	}
	t.Cleanup(func() { checkAllowed = orig })
}

func allowAll(_ context.Context, _ authorizationv1.ResourceAttributes) (bool, error) { return true, nil }
func denyAll(_ context.Context, _ authorizationv1.ResourceAttributes) (bool, error)  { return false, nil }

func makeCall(cluster, resource, name string, dyn dynamic.Interface, cfg *rest.Config) addon.Call {
	return addon.Call{
		Request: virtualworkspace.Request{
			Cluster:  cluster,
			Resource: resource,
			Name:     name,
		},
		Workspace: dyn,
		Config:    cfg,
	}
}

func makeTestUnstructured(gvr schema.GroupVersionResource, kind, name string, spec map[string]any, status map[string]any) *unstructured.Unstructured {
	obj := map[string]any{
		"apiVersion": gvr.Group + "/" + gvr.Version,
		"kind":       kind,
		"metadata": map[string]any{
			"name": name,
			"uid":  "uid-" + name,
		},
	}
	if spec != nil {
		obj["spec"] = spec
	}
	if status != nil {
		obj["status"] = status
	}
	return &unstructured.Unstructured{Object: obj}
}

func TestDefinitionUsesRequiresAndEmbeddedSkill(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}
	reqByName := map[string]bool{}
	for _, r := range def.Spec.Requires {
		reqByName[r.Name] = r.Optional
	}
	for _, u := range def.Uses {
		opt, ok := reqByName[u.Addon]
		if !ok {
			t.Fatalf("Uses entry %q missing from Spec.Requires", u.Addon)
		}
		if !opt {
			t.Fatalf("Uses entry %q must have Optional: true in Spec.Requires", u.Addon)
		}
		if u.Group == def.Group {
			t.Fatalf("Uses group %q collides with add-on group", u.Group)
		}
	}

	raw, err := fs.ReadFile(def.Skills, "approval-ops/SKILL.md")
	if err != nil {
		t.Fatalf("embedded skill missing: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "tags: [approvals, governance, workflow, audit]") {
		t.Fatalf("skill frontmatter missing expected tags: %s", text)
	}
}

func TestSafeDNSNameLengthAndUniqueness(t *testing.T) {
	long := strings.Repeat("Very-Long-Approval-Request-Name-", 5)
	a := safeDNSName("approval-audit", long)
	b := safeDNSName("approval-audit", long)
	if len(a) > 63 {
		t.Fatalf("doc name exceeded 63 chars (%d): %s", len(a), a)
	}
	if a == b {
		t.Fatalf("expected unique suffixes for same-day republish, got identical %q", a)
	}
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	def := definition(db)
	var ep addon.Endpoint
	for _, e := range def.Endpoints {
		if e.Name == "integrations" {
			ep = e
			break
		}
	}
	if ep.Handle == nil {
		t.Fatal("integrations endpoint missing")
	}

	// 1. RBAC denied -> 403
	{
		withAllowed(t, denyAll)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
		ep.Handle(rr, req, makeCall("ws-1", "integrations", "", newFakeDyn(t), nil))
		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 when denied, got %d: %s", rr.Code, rr.Body.String())
		}
	}

	// 2. All optional platform add-ons connected
	{
		withAllowed(t, allowAll)
		dyn := newFakeDyn(t,
			makeTestUnstructured(worksuiteLibrariesGVR, "DocumentLibrary", "default", map[string]any{"displayName": "Workspace Docs"}, nil),
			makeTestUnstructured(worksuiteDocumentsGVR, "Document", "doc-1", map[string]any{"title": "Q4 Policy", "libraryRef": "default"}, nil),
			makeTestUnstructured(factoryPipelinesGVR, "Pipeline", "pipe-main", map[string]any{"displayName": "Main Pipeline", "repositoryRef": "repo-1"}, map[string]any{"ready": true}),
			makeTestUnstructured(factoryWorkItemsGVR, "WorkItem", "wi-1", map[string]any{"title": "Follow-up", "pipelineRef": "pipe-main", "state": "Draft"}, nil),
			makeTestUnstructured(codeRepositoriesGVR, "Repository", "repo-1", map[string]any{"name": "core", "owner": "acme"}, nil),
			makeTestUnstructured(codePullRequestsGVR, "PullRequest", "pr-1", map[string]any{"title": "Tighten RBAC", "state": "open", "repositoryRef": "repo-1"}, nil),
			makeTestUnstructured(agentsAgentsGVR, "Agent", "gov-agent", map[string]any{"displayName": "Governance Copilot"}, nil),
			makeTestUnstructured(agentsRunsGVR, "Run", "run-1", nil, nil),
		)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
		ep.Handle(rr, req, makeCall("ws-1", "integrations", "", dyn, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 connected, got %d: %s", rr.Code, rr.Body.String())
		}
		var env struct {
			Result integrationsResponse `json:"result"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if !env.Result.Worksuite.Available || env.Result.Worksuite.DocumentCount != 1 {
			t.Fatalf("unexpected worksuite: %+v", env.Result.Worksuite)
		}
		if !env.Result.Factory.Available || env.Result.Factory.PipelineCount != 1 || env.Result.Factory.WorkItemCount != 1 {
			t.Fatalf("unexpected factory: %+v", env.Result.Factory)
		}
		if !env.Result.Code.Available || env.Result.Code.RepoCount != 1 || env.Result.Code.PRCount != 1 {
			t.Fatalf("unexpected code: %+v", env.Result.Code)
		}
		if !env.Result.Agents.Available || env.Result.Agents.AgentCount != 1 || env.Result.Agents.RunCount != 1 {
			t.Fatalf("unexpected agents: %+v", env.Result.Agents)
		}
	}

	// 3. Unbound / Forbidden / NoMatchError degrade to available=false (HTTP 200, never 500)
	{
		withAllowed(t, allowAll)
		dyn := newFakeDyn(t)
		dyn.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, &meta.NoKindMatchError{GroupKind: schema.GroupKind{Group: action.GetResource().Group, Kind: action.GetResource().Resource}}
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
		ep.Handle(rr, req, makeCall("ws-1", "integrations", "", dyn, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 degraded, got %d: %s", rr.Code, rr.Body.String())
		}
		var env struct {
			Result integrationsResponse `json:"result"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if env.Result.Worksuite.Available || env.Result.Factory.Available || env.Result.Code.Available || env.Result.Agents.Available {
			t.Fatalf("expected all unavailable on NoKindMatchError: %+v", env.Result)
		}
	}
}

func seedTestRequestAndPolicy(t *testing.T) dynamic.Interface {
	t.Helper()
	pol := makeTestUnstructured(approvalPolicies, "ApprovalPolicy", "saas-procurement", map[string]any{
		"displayName": "SaaS Procurement",
		"category":    "purchase",
		"slaHours":    int64(24),
		"stages": []any{
			map[string]any{"key": "mgr", "label": "Manager Review", "approvers": []any{"alice@co.io"}, "quorum": int64(1)},
		},
	}, nil)
	req := makeTestUnstructured(approvalRequests, "ApprovalRequest", "datadog-renewal", map[string]any{
		"title":             "Datadog Enterprise Renewal",
		"category":          "purchase",
		"policyRef":         "saas-procurement",
		"requester":         "dev@co.io",
		"team":              "Platform",
		"amountCents":       int64(4800000),
		"currency":          "USD",
		"priority":          "high",
		"state":             "pending",
		"currentStageIndex": int64(0),
		"submittedAt":       "2026-12-28T00:00:00Z",
		"dueAt":             "2026-12-30T00:00:00Z",
	}, nil)
	return newFakeDyn(t, pol, req)
}

func findVerb(t *testing.T, def addon.Addon, name string) addon.Verb {
	t.Helper()
	for _, v := range def.Verbs {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("verb %q not found", name)
	return addon.Verb{}
}

func TestPublishAuditDocDirectAndFallbacks(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	def := definition(db)
	verb := findVerb(t, def, "publish-audit-doc")
	origCallVerb := callVerb
	t.Cleanup(func() { callVerb = origCallVerb })

	// 1. RBAC denied -> 403
	{
		withAllowed(t, denyAll)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/publish-audit-doc", bytes.NewBufferString(`{"input":{}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", seedTestRequestAndPolicy(t), nil))
		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rr.Code)
		}
	}

	// 2. Direct virtual documentlibraries/default/create-document (no pre-GET) + annotation
	{
		withAllowed(t, allowAll)
		dyn := seedTestRequestAndPolicy(t)
		var getDefaultCalled bool
		dyn.(*dynamicfake.FakeDynamicClient).PrependReactor("get", "documentlibraries", func(action k8stesting.Action) (bool, runtime.Object, error) {
			if ga, ok := action.(k8stesting.GetAction); ok && ga.GetName() == "default" {
				getDefaultCalled = true
			}
			return false, nil, nil
		})
		var calledName, calledVerb string
		callVerb = func(_ context.Context, _ *rest.Config, gvr schema.GroupVersionResource, name, v string, input, out any) error {
			if gvr != worksuiteLibrariesGVR {
				t.Fatalf("unexpected gvr: %v", gvr)
			}
			calledName = name
			calledVerb = v
			body := input.(map[string]any)
			if len(body["name"].(string)) > 63 {
				t.Fatalf("doc name > 63 chars: %s", body["name"])
			}
			raw, _ := json.Marshal(map[string]any{"document": map[string]any{"name": body["name"], "title": body["title"]}})
			return json.Unmarshal(raw, out)
		}

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/publish-audit-doc", bytes.NewBufferString(`{"input":{"executiveSummary":"Ready for Q4 audit."}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", dyn, &rest.Config{Host: "https://example.invalid"}))
		if getDefaultCalled {
			t.Fatal("must NEVER pre-GET documentlibraries/default")
		}
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
		}
		if calledName != "default" || calledVerb != "create-document" {
			t.Fatalf("expected default/create-document, got %s/%s", calledName, calledVerb)
		}
		var env struct {
			Result publishAuditDocResult `json:"result"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if !env.Result.Available || env.Result.Library != "default" || !strings.Contains(env.Result.PreviewMarkdown, "Datadog Enterprise Renewal") {
			t.Fatalf("unexpected result: %+v", env.Result)
		}
		if env.Result.Request == nil || env.Result.Request.Annotations[annotationAuditDoc] == "" {
			t.Fatalf("expected audit doc annotation on updated request: %+v", env.Result.Request)
		}
	}

	// 3. nil Config -> HTTP 200 available=false + previewMarkdown
	{
		withAllowed(t, allowAll)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/publish-audit-doc", bytes.NewBufferString(`{"input":{}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", seedTestRequestAndPolicy(t), nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 fallback, got %d", rr.Code)
		}
		var env struct {
			Result publishAuditDocResult `json:"result"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if env.Result.Available || env.Result.PreviewMarkdown == "" {
			t.Fatalf("expected unavailable fallback with previewMarkdown: %+v", env.Result)
		}
	}

	// 4. 403 verbcall.Error -> HTTP 200 available=false
	{
		withAllowed(t, allowAll)
		callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, _, _ string, _, _ any) error {
			return &verbcall.Error{Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"}
		}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/publish-audit-doc", bytes.NewBufferString(`{"input":{}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", seedTestRequestAndPolicy(t), &rest.Config{Host: "https://example.invalid"}))
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 on 403 Worksuite, got %d: %s", rr.Code, rr.Body.String())
		}
	}

	// 5. Non-availability verbcall.Error (422) maps to 422, NEVER 503 DatabaseUnavailable
	{
		withAllowed(t, allowAll)
		callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, _, _ string, _, _ any) error {
			return &verbcall.Error{Status: http.StatusUnprocessableEntity, Code: "Invalid", Message: "bad markdown"}
		}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/publish-audit-doc", bytes.NewBufferString(`{"input":{}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", seedTestRequestAndPolicy(t), &rest.Config{Host: "https://example.invalid"}))
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for Invalid verbcall.Error, got %d: %s", rr.Code, rr.Body.String())
		}
	}
}

func TestCreateFollowupWorkItemDraftOnlyAndSchemaLag(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	def := definition(db)
	verb := findVerb(t, def, "create-followup-workitem")
	withAllowed(t, allowAll)

	// 1. Zero pipelines -> HTTP 200 available=false without calling Create
	{
		dyn := seedTestRequestAndPolicy(t).(*dynamicfake.FakeDynamicClient)
		createCalled := false
		dyn.PrependReactor("create", "workitems", func(_ k8stesting.Action) (bool, runtime.Object, error) {
			createCalled = true
			return false, nil, nil
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/create-followup-workitem", bytes.NewBufferString(`{"input":{}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", dyn, nil))
		if createCalled {
			t.Fatal("must NOT create WorkItem when 0 pipelines exist")
		}
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
		}
		var env struct {
			Result createFollowupWorkItemResult `json:"result"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if env.Result.Available || env.Result.Created || env.Result.State != "Draft" || !strings.Contains(env.Result.ManifestYAML, "state: Draft") {
			t.Fatalf("unexpected zero-pipeline result: %+v", env.Result)
		}
	}

	// 2. Pipeline present -> creates WorkItem strictly in state: "Draft"
	{
		dyn := seedTestRequestAndPolicy(t).(*dynamicfake.FakeDynamicClient)
		_, _ = dyn.Resource(factoryPipelinesGVR).Create(t.Context(),
			makeTestUnstructured(factoryPipelinesGVR, "Pipeline", "platform-ops", map[string]any{"displayName": "Platform Ops"}, nil),
			metav1.CreateOptions{})
		var gotState string
		dyn.PrependReactor("create", "workitems", func(action k8stesting.Action) (bool, runtime.Object, error) {
			u := action.(k8stesting.CreateAction).GetObject().(*unstructured.Unstructured)
			gotState = nestedString(u, "spec", "state")
			return false, nil, nil
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/create-followup-workitem", bytes.NewBufferString(`{"input":{"notes":"Provision SSO group"}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", dyn, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
		}
		if gotState != "Draft" {
			t.Fatalf("WorkItem state MUST be Draft, got %q", gotState)
		}
		var env struct {
			Result createFollowupWorkItemResult `json:"result"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if !env.Result.Available || !env.Result.Created || env.Result.PipelineRef != "platform-ops" {
			t.Fatalf("unexpected created result: %+v", env.Result)
		}
	}

	// 3. Schema lag on Draft enum -> HTTP 200 schemaLag=true + YAML/JSON
	{
		dyn := seedTestRequestAndPolicy(t).(*dynamicfake.FakeDynamicClient)
		_, _ = dyn.Resource(factoryPipelinesGVR).Create(t.Context(),
			makeTestUnstructured(factoryPipelinesGVR, "Pipeline", "platform-ops", nil, nil),
			metav1.CreateOptions{})
		dyn.PrependReactor("create", "workitems", func(_ k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewBadRequest(`spec.state: Unsupported value: "Draft": supported values: "Active", "Paused"`)
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/create-followup-workitem", bytes.NewBufferString(`{"input":{}}`))
		verb.Handle(rr, req, makeCall("ws-1", "approvalrequests", "datadog-renewal", dyn, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 schemaLag, got %d: %s", rr.Code, rr.Body.String())
		}
		var env struct {
			Result createFollowupWorkItemResult `json:"result"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if env.Result.Available || !env.Result.SchemaLag || !strings.Contains(env.Result.ManifestYAML, "state: Draft") || !strings.Contains(env.Result.ManifestJSON, `"state": "Draft"`) {
			t.Fatalf("unexpected schemaLag result: %+v", env.Result)
		}
	}
}

func TestMCPToolsTrimAndRBAC(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	def := definition(db)
	toolMap := map[string]addon.Tool{}
	for _, tl := range def.Tools {
		toolMap[tl.Name] = tl
	}
	for _, expected := range []string{
		"list_pending_approvals",
		"get_approval_request",
		"create_approval_request",
		"decide_approval",
		"list_approval_policies",
		"get_approval_audit",
		"get_integrations",
		"publish_audit_doc",
		"create_followup_workitem",
	} {
		if _, ok := toolMap[expected]; !ok {
			t.Fatalf("missing MCP tool %q", expected)
		}
	}

	// Empty request name rejected before RBAC check
	withAllowed(t, denyAll)
	_, err := toolMap["publish_audit_doc"].Handle(t.Context(), makeCall("ws-1", "", "", seedTestRequestAndPolicy(t), nil), json.RawMessage(`{"request":"   "}`))
	if err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("expected required error before RBAC, got %v", err)
	}

	// Trimmed name passed to Allowed
	var checkedName string
	withAllowed(t, func(_ context.Context, attrs authorizationv1.ResourceAttributes) (bool, error) {
		checkedName = attrs.Name
		return false, nil
	})
	_, err = toolMap["create_followup_workitem"].Handle(t.Context(), makeCall("ws-1", "", "", seedTestRequestAndPolicy(t), nil), json.RawMessage(`{"request":"  datadog-renewal  "}`))
	if err == nil || checkedName != "datadog-renewal" {
		t.Fatalf("expected trimmed name 'datadog-renewal' in Allowed, got %q (err=%v)", checkedName, err)
	}

	// get_approval_request guards policy read with mayReadPolicies
	withAllowed(t, func(_ context.Context, attrs authorizationv1.ResourceAttributes) (bool, error) {
		if attrs.Resource == "approvalpolicies" {
			return false, nil
		}
		return true, nil
	})
	res, err := toolMap["get_approval_request"].Handle(t.Context(), makeCall("ws-1", "", "", seedTestRequestAndPolicy(t), nil), json.RawMessage(`{"name":"datadog-renewal"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m := res.(map[string]any)
	if pol, ok := m["policy"].(*approvalsv1alpha1.ApprovalPolicy); ok && pol != nil {
		t.Fatalf("policy spec leaked when approvalpolicies get was denied: %+v", pol)
	}
}

func TestConfusedDeputyRBACDeniedOnOptionalIntegrations(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	def := definition(db)
	origCallVerb := callVerb
	t.Cleanup(func() { callVerb = origCallVerb })

	// Caller can read/update approvals, but is DENIED every external platform group.
	withAllowed(t, func(_ context.Context, attrs authorizationv1.ResourceAttributes) (bool, error) {
		return attrs.Group == approvalsv1alpha1.GroupName, nil
	})

	// 1. GET /integrations degrades every external platform add-on to available=false.
	var ep addon.Endpoint
	for _, e := range def.Endpoints {
		if e.Name == "integrations" {
			ep = e
			break
		}
	}
	dyn := newFakeDyn(t,
		makeTestUnstructured(worksuiteLibrariesGVR, "DocumentLibrary", "default", nil, nil),
		makeTestUnstructured(worksuiteDocumentsGVR, "Document", "doc-secret", nil, nil),
		makeTestUnstructured(factoryPipelinesGVR, "Pipeline", "pipe-main", nil, nil),
		makeTestUnstructured(codeRepositoriesGVR, "Repository", "repo-secret", nil, nil),
		makeTestUnstructured(agentsAgentsGVR, "Agent", "agent-secret", nil, nil),
	)
	rr := httptest.NewRecorder()
	ep.Handle(rr, httptest.NewRequest(http.MethodGet, "/integrations", nil), makeCall("ws-1", "integrations", "", dyn, nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 degraded, got %d: %s", rr.Code, rr.Body.String())
	}
	var env struct {
		Result integrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Worksuite.Available || env.Result.Factory.Available || env.Result.Code.Available || env.Result.Agents.Available {
		t.Fatalf("expected all external add-ons unavailable when caller lacks external RBAC: %+v", env.Result)
	}

	// 2. publish-audit-doc MUST NOT call Worksuite verbcall when caller lacks create-document,
	// and MUST split Resource="documentlibraries" / Subresource="create-document" for Kubernetes SAR.
	var sawCreateDocSubresource bool
	withAllowed(t, func(_ context.Context, attrs authorizationv1.ResourceAttributes) (bool, error) {
		if attrs.Group == worksuiteLibrariesGVR.Group && attrs.Resource == "documentlibraries" && attrs.Subresource == "create-document" && attrs.Verb == "create" {
			sawCreateDocSubresource = true
		}
		return attrs.Group == approvalsv1alpha1.GroupName, nil
	})
	verbCalled := false
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, _, _ string, _, _ any) error {
		verbCalled = true
		return nil
	}
	pubVerb := findVerb(t, def, "publish-audit-doc")
	rrPub := httptest.NewRecorder()
	pubVerb.Handle(rrPub, httptest.NewRequest(http.MethodPost, "/publish-audit-doc", bytes.NewBufferString(`{"input":{}}`)),
		makeCall("ws-1", "approvalrequests", "datadog-renewal", seedTestRequestAndPolicy(t), &rest.Config{Host: "https://example.invalid"}))
	if !sawCreateDocSubresource {
		t.Fatal("expected SubjectAccessReview check with Resource=documentlibraries Subresource=create-document Verb=create")
	}
	if verbCalled {
		t.Fatal("confused deputy: callVerb executed despite caller lacking Worksuite create permission")
	}
	if rrPub.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback, got %d: %s", rrPub.Code, rrPub.Body.String())
	}
	var pubEnv struct {
		Result publishAuditDocResult `json:"result"`
	}
	_ = json.Unmarshal(rrPub.Body.Bytes(), &pubEnv)
	if pubEnv.Result.Available || pubEnv.Result.PreviewMarkdown == "" {
		t.Fatalf("expected available=false with previewMarkdown, got %+v", pubEnv.Result)
	}

	// 3. create-followup-workitem MUST NOT call Create when caller lacks Factory workitems create.
	dynWI := seedTestRequestAndPolicy(t).(*dynamicfake.FakeDynamicClient)
	createCalled := false
	dynWI.PrependReactor("create", "workitems", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		createCalled = true
		return false, nil, nil
	})
	wiVerb := findVerb(t, def, "create-followup-workitem")
	rrWI := httptest.NewRecorder()
	wiVerb.Handle(rrWI, httptest.NewRequest(http.MethodPost, "/create-followup-workitem", bytes.NewBufferString(`{"input":{"pipelineRef":"pipe-main"}}`)),
		makeCall("ws-1", "approvalrequests", "datadog-renewal", dynWI, nil))
	if createCalled {
		t.Fatal("confused deputy: Factory WorkItem Create executed despite caller lacking permission")
	}
	if rrWI.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback, got %d: %s", rrWI.Code, rrWI.Body.String())
	}
	var wiEnv struct {
		Result createFollowupWorkItemResult `json:"result"`
	}
	_ = json.Unmarshal(rrWI.Body.Bytes(), &wiEnv)
	if wiEnv.Result.Available || wiEnv.Result.Created || !strings.Contains(wiEnv.Result.ManifestYAML, "state: Draft") {
		t.Fatalf("expected available=false with Draft manifest, got %+v", wiEnv.Result)
	}

	// 4. queryInbox MUST NOT disclose policy display names/approvers when caller lacks approvalpolicies list.
	withAllowed(t, func(_ context.Context, attrs authorizationv1.ResourceAttributes) (bool, error) {
		if attrs.Resource == "approvalpolicies" {
			return false, nil
		}
		return attrs.Resource == "approvalrequests", nil
	})
	typedDyn := newFakeDyn(t,
		&approvalsv1alpha1.ApprovalPolicy{
			ObjectMeta: metav1.ObjectMeta{Name: "saas-procurement", UID: "uid-pol"},
			Spec: approvalsv1alpha1.ApprovalPolicySpec{
				DisplayName: "SaaS Procurement",
				Category:    "purchase",
				SLAHours:    24,
				Stages: []approvalsv1alpha1.PolicyStage{
					{Key: "mgr", Label: "Manager Review", Approvers: []string{"secret-approver@co.io"}, Quorum: 1},
				},
			},
		},
		&approvalsv1alpha1.ApprovalRequest{
			ObjectMeta: metav1.ObjectMeta{Name: "datadog-renewal", UID: "uid-req"},
			Spec: approvalsv1alpha1.ApprovalRequestSpec{
				Title: "Datadog Enterprise Renewal", Category: "purchase", PolicyRef: "saas-procurement",
				Requester: "dev@co.io", Priority: "high", State: "pending",
			},
		},
	)
	items, err := queryInbox(t.Context(), db, makeCall("ws-1", "inbox", "", typedDyn, nil), inboxFilter{})
	if err != nil {
		t.Fatalf("queryInbox failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 inbox item, got %d", len(items))
	}
	if items[0].PolicyDisplayName != "" || items[0].StageLabel != "" || len(items[0].StageApprovers) > 0 {
		t.Fatalf("policy details leaked into inbox when approvalpolicies list was denied: %+v", items[0])
	}
}
