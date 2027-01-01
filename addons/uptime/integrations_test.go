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
	"errors"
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
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/uptime"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
)

func withAccess(t *testing.T, allow bool) {
	t.Helper()
	orig := mayAccess
	origSub := mayAccessSubresource
	t.Cleanup(func() {
		mayAccess = orig
		mayAccessSubresource = origSub
	})
	mayAccessSubresource = func(_ context.Context, _ addon.Call, gvr schema.GroupVersionResource, subresource, verb, _ string) error {
		if !allow {
			target := gvr.Resource
			if subresource != "" {
				target += "/" + subresource
			}
			return errors.New("forbidden: caller may not " + verb + " " + target + " in this workspace")
		}
		return nil
	}
	mayAccess = func(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, verb, name string) error {
		return mayAccessSubresource(ctx, call, gvr, "", verb, name)
	}
	_ = authorizationv1.ResourceAttributes{}
}

func withAccessFunc(t *testing.T, fn func(gvr schema.GroupVersionResource, subresource, verb string) bool) {
	t.Helper()
	orig := mayAccess
	origSub := mayAccessSubresource
	t.Cleanup(func() {
		mayAccess = orig
		mayAccessSubresource = origSub
	})
	mayAccessSubresource = func(_ context.Context, _ addon.Call, gvr schema.GroupVersionResource, subresource, verb, _ string) error {
		if !fn(gvr, subresource, verb) {
			target := gvr.Resource
			if subresource != "" {
				target += "/" + subresource
			}
			return errors.New("forbidden: caller may not " + verb + " " + target + " in this workspace")
		}
		return nil
	}
	mayAccess = func(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, verb, name string) error {
		return mayAccessSubresource(ctx, call, gvr, "", verb, name)
	}
}

func newTestDynamicClient(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	_ = uptimev1alpha1.AddToScheme(scheme)
	listKinds := map[schema.GroupVersionResource]string{
		monitorsGVR:           "UptimeMonitorList",
		policiesGVR:           "AlertPolicyList",
		windowsGVR:            "MaintenanceWindowList",
		edgesClustersGVR:      "KubernetesClusterList",
		edgesServersGVR:       "LinuxServerList",
		infraInstancesGVR:     "InstanceList",
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		factoryPipelinesGVR:   "PipelineList",
		factoryWorkItemsGVR:   "WorkItemList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds, objs...)
}

func testMonitorUnstructured(name, uid, displayName string) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": uptimev1alpha1.GroupName + "/" + uptimev1alpha1.Version,
			"kind":       "UptimeMonitor",
			"metadata": map[string]any{
				"name": name,
				"uid":  uid,
			},
			"spec": map[string]any{
				"displayName": displayName,
				"checkType":   "http",
				"target":      "https://api.example.com/healthz",
				"region":      "us-east-1",
			},
			"status": map[string]any{
				"state":        "degraded",
				"uptime30d":    "99.42%",
				"p50LatencyMs": int64(48),
				"p95LatencyMs": int64(310),
			},
		},
	}
}

func TestSkillEmbeddedWithTags(t *testing.T) {
	data, err := fs.ReadFile(skills(), "uptime-sre/SKILL.md")
	if err != nil {
		t.Fatalf("read embedded skill: %v", err)
	}
	text := string(data)
	for _, needle := range []string{"name: uptime-sre", "tags: [uptime, sre, monitoring, sla]"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("SKILL.md missing %q", needle)
		}
	}
}

func TestIsPlatformUnavailable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"notfound", apierrors.NewNotFound(edgesClustersGVR.GroupResource(), "c1"), true},
		{"forbidden", apierrors.NewForbidden(edgesClustersGVR.GroupResource(), "c1", errors.New("nope")), true},
		{"unauthorized", apierrors.NewUnauthorized("denied"), true},
		{"methodnotallowed", apierrors.NewMethodNotSupported(edgesClustersGVR.GroupResource(), "POST"), true},
		{"nomatch", &meta.NoResourceMatchError{PartialResource: edgesClustersGVR}, true},
		{"verbcall403", &verbcall.Error{Verb: "create-document", Status: 403, Code: "Forbidden", Message: "denied"}, true},
		{"verbcall404", &verbcall.Error{Verb: "create-document", Status: 404, Code: "NotFound", Message: "missing"}, true},
		{"verbcall405", &verbcall.Error{Verb: "create-document", Status: 405, Code: "MethodNotAllowed", Message: "no"}, true},
		{"verbcall500", &verbcall.Error{Verb: "create-document", Status: 500, Code: "Internal", Message: "boom"}, false},
		{"internal", errors.New("database crashed"), false},
	}
	for _, tc := range cases {
		if got := isPlatformUnavailable(tc.err); got != tc.want {
			t.Errorf("%s: isPlatformUnavailable = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestWriteMappedErrorNeverReturns503(t *testing.T) {
	rec := httptest.NewRecorder()
	writeMappedError(rec, &verbcall.Error{Verb: "create-document", Status: http.StatusUnprocessableEntity, Code: "BadDoc", Message: "too short"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("verbcall error status = %d, want 422", rec.Code)
	}
	rec2 := httptest.NewRecorder()
	writeMappedError(rec2, apierrors.NewInvalid(schema.GroupKind{Group: factoryWorkItemsGVR.Group, Kind: "WorkItem"}, "wi", nil))
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("invalid error status = %d, want 400", rec2.Code)
	}
	rec3 := httptest.NewRecorder()
	writeMappedError(rec3, &verbcall.Error{Verb: "create-document", Status: http.StatusInternalServerError, Code: "Boom", Message: "upstream panic"})
	if rec3.Code != http.StatusBadGateway {
		t.Fatalf("verbcall 500 status = %d, want 502", rec3.Code)
	}
	rec4 := httptest.NewRecorder()
	writeMappedError(rec4, &verbcall.Error{Verb: "create-document", Status: http.StatusServiceUnavailable, Code: "Unavailable", Message: "down"})
	if rec4.Code != http.StatusBadGateway {
		t.Fatalf("verbcall 503 status = %d, want 502", rec4.Code)
	}
}

func TestConfusedDeputyRBACDeniedOnOptionalIntegrations(t *testing.T) {
	// Caller may list/update uptime monitors, but MUST NOT access external platform add-ons.
	withAccessFunc(t, func(gvr schema.GroupVersionResource, _, _ string) bool {
		return gvr.Group == uptimev1alpha1.GroupName
	})

	mon := testMonitorUnstructured("api-gateway", "uid-1", "API Gateway")
	clusterObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "edges.railgrid.ai/v1alpha1", "kind": "KubernetesCluster", "metadata": map[string]any{"name": "prod-edge"},
	}}
	instObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "infrastructure.railgrid.ai/v1alpha1", "kind": "Instance", "metadata": map[string]any{"name": "vm-1"},
	}}
	pipeObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "factory.providers.railgrid.ai/v1alpha1", "kind": "Pipeline", "metadata": map[string]any{"name": "core-sre"},
	}}
	dyn := newTestDynamicClient(mon, clusterObj, instObj, pipeObj)

	var upstreamCalled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalled = true
		http.Error(w, "must not be called", http.StatusInternalServerError)
	}))
	defer srv.Close()

	call := addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws1", Resource: "integrations"},
		Workspace: dyn,
		Config:    &rest.Config{Host: srv.URL},
	}

	// 1. gatherIntegrations must not disclose external resources.
	resp := gatherIntegrations(t.Context(), call)
	if resp.Edges.Available || resp.Infrastructure.Available || resp.Worksuite.Available || resp.Factory.Available || resp.Agents.Available {
		t.Fatalf("expected all optional integrations denied (available=false), got %+v", resp)
	}
	if upstreamCalled {
		t.Fatal("upstream Worksuite verbcall must not fire when caller lacks permission")
	}

	// 2. publish-sla-report degrades to available=false with previewMarkdown without calling Worksuite.
	pubRes, err := performPublishSLAReport(t.Context(), nil, call, "api-gateway", publishSLAReportRequest{Days: 30})
	if err != nil {
		t.Fatalf("performPublishSLAReport: %v", err)
	}
	if pubRes.Available || !strings.Contains(pubRes.PreviewMarkdown, "API Gateway") || upstreamCalled {
		t.Fatalf("expected graceful Worksuite RBAC denial with previewMarkdown, got %+v (upstreamCalled=%v)", pubRes, upstreamCalled)
	}

	// 3. create-remediation-workitem degrades to available=false with Draft manifest without calling Factory create.
	var createdWorkItem bool
	dyn.PrependReactor("create", "workitems", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		createdWorkItem = true
		return true, nil, errors.New("must not create workitem")
	})
	remRes, err := performCreateRemediationWorkItem(t.Context(), nil, call, "api-gateway", createRemediationWorkItemRequest{PipelineRef: "core-sre"})
	if err != nil {
		t.Fatalf("performCreateRemediationWorkItem: %v", err)
	}
	if remRes.Available || !strings.Contains(remRes.ManifestYAML, `state: "Draft"`) || createdWorkItem {
		t.Fatalf("expected graceful Factory RBAC denial with Draft YAML, got %+v (createdWorkItem=%v)", remRes, createdWorkItem)
	}
}

func TestIntegrationsEndpointRBACAndGracefulDegradation(t *testing.T) {
	eps := endpoints(nil)
	var intEP addon.Endpoint
	for _, ep := range eps {
		if ep.Name == "integrations" {
			intEP = ep
			break
		}
	}
	if intEP.Handle == nil {
		t.Fatal("missing integrations endpoint")
	}

	// Denied caller gets 403.
	withAccess(t, false)
	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	rec := httptest.NewRecorder()
	intEP.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Cluster: "ws1", Resource: "integrations"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied status = %d, want 403", rec.Code)
	}

	// Absent platform APIs degrade gracefully to HTTP 200 available=false (never 500/503).
	withAccess(t, true)
	dyn := newTestDynamicClient()
	dyn.PrependReactor("list", "*", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: edgesClustersGVR}
	})
	rec2 := httptest.NewRecorder()
	intEP.Handle(rec2, httptest.NewRequest(http.MethodGet, "/integrations", nil), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws1", Resource: "integrations"},
		Workspace: dyn,
	})
	if rec2.Code != http.StatusOK {
		t.Fatalf("degraded integrations status = %d, want 200 (%s)", rec2.Code, rec2.Body.String())
	}
	var env struct {
		Result integrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Result.Edges.Available || env.Result.Infrastructure.Available || env.Result.Worksuite.Available || env.Result.Factory.Available || env.Result.Agents.Available {
		t.Fatalf("expected all integrations available=false, got %+v", env.Result)
	}
}

func TestPublishSLAReportVirtualDirectAndFallback(t *testing.T) {
	mon := testMonitorUnstructured("api-gateway", "uid-1", "API Gateway")
	dyn := newTestDynamicClient(mon)
	vs := verbs(nil)
	var pubVerb addon.Verb
	for _, v := range vs {
		if v.Resource == "uptimemonitors" && v.Name == "publish-sla-report" {
			pubVerb = v
			break
		}
	}
	if pubVerb.Handle == nil {
		t.Fatal("missing publish-sla-report verb")
	}

	// RBAC check.
	withAccess(t, false)
	recDeny := httptest.NewRecorder()
	pubVerb.Handle(recDeny, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws1", Resource: "uptimemonitors", Name: "api-gateway", Verb: "publish-sla-report"},
		Workspace: dyn,
	})
	if recDeny.Code != http.StatusForbidden {
		t.Fatalf("denied status = %d, want 403", recDeny.Code)
	}

	// Nil config fallback -> HTTP 200 available=false with previewMarkdown.
	withAccess(t, true)
	recNil := httptest.NewRecorder()
	pubVerb.Handle(recNil, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{"days":30}}`)), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws1", Resource: "uptimemonitors", Name: "api-gateway", Verb: "publish-sla-report"},
		Workspace: dyn,
	})
	if recNil.Code != http.StatusOK {
		t.Fatalf("nil config status = %d, want 200 (%s)", recNil.Code, recNil.Body.String())
	}
	var nilEnv struct {
		Result publishSLAReportResult `json:"result"`
	}
	if err := json.Unmarshal(recNil.Body.Bytes(), &nilEnv); err != nil {
		t.Fatal(err)
	}
	if nilEnv.Result.Available || !strings.Contains(nilEnv.Result.PreviewMarkdown, "API Gateway") {
		t.Fatalf("expected available=false with previewMarkdown, got %+v", nilEnv.Result)
	}

	// Direct virtual create-document call — assert NO pre-GET on documentlibraries/default.
	var sawPreGet bool
	var sawCreate bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "documentlibraries/default") {
			sawPreGet = true
			http.Error(w, "unexpected pre-GET", http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/documentlibraries/default/create-document") {
			sawCreate = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"document":{"name":"sla-api-gateway-123","title":"SLA Report (30d): API Gateway"}}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	res, err := performPublishSLAReport(t.Context(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws1"},
		Workspace: dyn,
		Config:    &rest.Config{Host: srv.URL},
	}, "api-gateway", publishSLAReportRequest{Days: 30, Notes: "Strong reliability."})
	if err != nil {
		t.Fatalf("performPublishSLAReport: %v", err)
	}
	if sawPreGet {
		t.Fatal("must NOT pre-GET documentlibraries/default before create-document")
	}
	if !sawCreate || !res.Available || res.Document != "sla-api-gateway-123" {
		t.Fatalf("unexpected publish result: sawCreate=%v res=%+v", sawCreate, res)
	}
	updated, err := dyn.Resource(monitorsGVR).Get(t.Context(), "api-gateway", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if updated.GetAnnotations()[uptime.AnnotationSLADoc] != "sla-api-gateway-123" {
		t.Fatalf("expected annotation to record published doc, got %+v", updated.GetAnnotations())
	}
}

func TestCreateRemediationWorkItemForcesDraftAndHandlesSchemaLag(t *testing.T) {
	mon := testMonitorUnstructured("checkout-http", "uid-2", "Checkout Service")
	pipe := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "Pipeline",
			"metadata":   map[string]any{"name": "core-sre"},
			"spec":       map[string]any{"displayName": "Core SRE"},
		},
	}

	// 1. Always forces Draft state.
	withAccess(t, true)
	dyn := newTestDynamicClient(mon, pipe)
	var createdState string
	dyn.PrependReactor("create", "workitems", func(action k8stesting.Action) (bool, runtime.Object, error) {
		obj := action.(k8stesting.CreateAction).GetObject().(*unstructured.Unstructured)
		createdState, _, _ = unstructured.NestedString(obj.Object, "spec", "state")
		return false, nil, nil
	})
	res, err := performCreateRemediationWorkItem(t.Context(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws1"},
		Workspace: dyn,
	}, "checkout-http", createRemediationWorkItemRequest{Title: "Fix checkout tail latency"})
	if err != nil {
		t.Fatalf("performCreateRemediationWorkItem: %v", err)
	}
	if createdState != "Draft" || !res.Available || res.State != "Draft" {
		t.Fatalf("expected Draft WorkItem, got createdState=%q res=%+v", createdState, res)
	}

	// 2. Schema lag on Draft enum returns HTTP 200 available=false, schemaLag=true + copyable YAML/JSON.
	dynLag := newTestDynamicClient(mon, pipe)
	dynLag.PrependReactor("create", "workitems", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewBadRequest(`spec.state: Unsupported value: "Draft": supported values: "Active", "Paused", "Cancelled"`)
	})
	vs := verbs(nil)
	var remVerb addon.Verb
	for _, v := range vs {
		if v.Resource == "uptimemonitors" && v.Name == "create-remediation-workitem" {
			remVerb = v
			break
		}
	}
	rec := httptest.NewRecorder()
	remVerb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws1", Resource: "uptimemonitors", Name: "checkout-http", Verb: "create-remediation-workitem"},
		Workspace: dynLag,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("schema lag status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var env struct {
		Result createRemediationWorkItemResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || !env.Result.SchemaLag || !strings.Contains(env.Result.ManifestYAML, `state: "Draft"`) || !strings.Contains(env.Result.ManifestJSON, `"state": "Draft"`) {
		t.Fatalf("unexpected schema lag result: %+v", env.Result)
	}
}

func TestChecksEndpointRejectsMismatchedUID(t *testing.T) {
	withAccess(t, true)
	mon := testMonitorUnstructured("api-gateway", string(types.UID("real-uid")), "API Gateway")
	dyn := newTestDynamicClient(mon)
	var checksEP addon.Endpoint
	for _, ep := range endpoints(nil) {
		if ep.Name == "checks" {
			checksEP = ep
			break
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/checks?monitor=api-gateway&monitorUID=other-uid", nil)
	rec := httptest.NewRecorder()
	checksEP.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Cluster: "ws1", Resource: "checks"}, Workspace: dyn})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mismatched monitor/UID status = %d, want 400", rec.Code)
	}
}

func TestNewToolsEnforceRBAC(t *testing.T) {
	withAccess(t, false)
	ts := tools(nil)
	for _, name := range []string{"get_integrations", "publish_sla_report", "create_remediation_workitem"} {
		var found *addon.Tool
		for i := range ts {
			if ts[i].Name == name {
				found = &ts[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("missing MCP tool %q", name)
		}
		args := json.RawMessage(`{"monitor":"api-gateway"}`)
		if name == "get_integrations" {
			args = json.RawMessage(`{}`)
		}
		if _, err := found.Handle(t.Context(), addon.Call{Request: virtualworkspace.Request{Cluster: "ws1"}}, args); err == nil {
			t.Fatalf("expected MCP tool %q to deny unauthorized caller", name)
		}
	}
}
