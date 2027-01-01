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
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	ktesting "k8s.io/client-go/testing"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/migrations"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
)

func newTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := statusv1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func testListKinds() map[schema.GroupVersionResource]string {
	return map[schema.GroupVersionResource]string{
		serviceComponentsGVR:  "ServiceComponentList",
		statusIncidentsGVR:    "StatusIncidentList",
		maintenanceWindowsGVR: "MaintenanceWindowList",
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
}

func TestDefinitionUsesOptionalRequiresAndSkills(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("Generate() failed (check validateUses): %v", err)
	}
	reqByName := map[string]bool{}
	for _, r := range def.Spec.Requires {
		reqByName[r.Name] = r.Optional
	}
	for _, want := range []string{"edges", "infrastructure", "worksuite", "factory", "agents"} {
		opt, ok := reqByName[want]
		if !ok {
			t.Fatalf("Spec.Requires missing %q", want)
		}
		if !opt {
			t.Fatalf("Spec.Requires[%q] must be Optional: true", want)
		}
	}
	data, err := fs.ReadFile(def.Skills, "incident-comms/SKILL.md")
	if err != nil {
		t.Fatalf("embedded skill missing: %v", err)
	}
	text := string(data)
	for _, want := range []string{"name: incident-comms", "tags: [statuspage, incidents, uptime, sre]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("SKILL.md missing %q", want)
		}
	}
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	var handler func(http.ResponseWriter, *http.Request, addon.Call)
	for _, ep := range def.Endpoints {
		if ep.Name == "integrations" {
			handler = ep.Handle
			break
		}
	}
	if handler == nil {
		t.Fatal("missing integrations endpoint")
	}

	// 1. Endpoint fails closed (403) when caller is not authorized (nil reviewer)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	handler(rec, req, addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthorized caller status = %d, want 403", rec.Code)
	}

	// 2. Method not allowed (POST -> 405)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/integrations", nil)
	handler(rec, req, addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /integrations status = %d, want 405", rec.Code)
	}

	// 3. Nil Workspace -> all available=false without panic/error
	gotNil := gatherIntegrations(context.Background(), addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}})
	if gotNil.Edges.Available || gotNil.Infrastructure.Available || gotNil.Worksuite.Available || gotNil.Factory.Available || gotNil.Agents.Available {
		t.Fatalf("expected all integrations unavailable with nil workspace: %+v", gotNil)
	}

	// 4. Optional platform errors (NoMatch / Forbidden / NotFound) degrade cleanly
	fcErr := fake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(t), testListKinds())
	fcErr.PrependReactor("list", "kubernetesclusters", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: edgesClustersGVR}
	})
	fcErr.PrependReactor("list", "linuxservers", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: edgesServersGVR}
	})
	fcErr.PrependReactor("list", "instances", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(infraInstancesGVR.GroupResource(), "", nil)
	})
	fcErr.PrependReactor("list", "documents", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(worksuiteDocumentsGVR.GroupResource(), "")
	})
	fcErr.PrependReactor("list", "documentlibraries", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(worksuiteLibrariesGVR.GroupResource(), "")
	})
	fcErr.PrependReactor("list", "pipelines", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: factoryPipelinesGVR}
	})
	fcErr.PrependReactor("list", "agents", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(agentsAgentsGVR.GroupResource(), "")
	})
	gotErr := gatherIntegrations(context.Background(), addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}, Workspace: fcErr})
	if gotErr.Edges.Available || gotErr.Infrastructure.Available || gotErr.Worksuite.Available || gotErr.Factory.Available || gotErr.Agents.Available {
		t.Fatalf("expected all integrations unavailable on platform errors: %+v", gotErr)
	}

	// 5. Populated platform objects -> all available=true with counts
	fc := fake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(t), testListKinds(),
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "edges.railgrid.ai/v1alpha1", "kind": "KubernetesCluster",
			"metadata": map[string]any{"name": "prod-us-east"},
			"status":   map[string]any{"connected": true, "phase": "Connected", "hostname": "k8s-east-1"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "edges.railgrid.ai/v1alpha1", "kind": "LinuxServer",
			"metadata": map[string]any{"name": "webhook-node-02"},
			"status":   map[string]any{"connected": false, "phase": "Disconnected"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "infrastructure.railgrid.ai/v1alpha1", "kind": "Instance",
			"metadata": map[string]any{"name": "pg-primary-app"},
			"spec":     map[string]any{"template": "postgres-ha"},
			"status":   map[string]any{"phase": "Ready", "railgridNetworkPhase": "Ready"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "Document",
			"metadata": map[string]any{"name": "pm-prior"},
			"spec":     map[string]any{"title": "Prior Postmortem"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1", "kind": "Pipeline",
			"metadata": map[string]any{"name": "core-platform"},
			"spec":     map[string]any{"displayName": "Core Platform"},
			"status":   map[string]any{"ready": true},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1", "kind": "Agent",
			"metadata": map[string]any{"name": "sre-copilot"},
			"spec":     map[string]any{"displayName": "SRE Copilot"},
		}},
	)
	got := gatherIntegrations(context.Background(), addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}, Workspace: fc})
	if !got.Edges.Available || got.Edges.ClusterCount != 1 || got.Edges.ServerCount != 1 || got.Edges.ConnectedCount != 1 || got.Edges.DisconnectedCnt != 1 {
		t.Fatalf("unexpected edges summary: %+v", got.Edges)
	}
	if !got.Infrastructure.Available || got.Infrastructure.InstanceCount != 1 || got.Infrastructure.ReadyCount != 1 {
		t.Fatalf("unexpected infra summary: %+v", got.Infrastructure)
	}
	if !got.Worksuite.Available || got.Worksuite.DocumentCount != 1 {
		t.Fatalf("unexpected worksuite summary: %+v", got.Worksuite)
	}
	if !got.Factory.Available || got.Factory.PipelineCount != 1 {
		t.Fatalf("unexpected factory summary: %+v", got.Factory)
	}
	if !got.Agents.Available || got.Agents.AgentCount != 1 {
		t.Fatalf("unexpected agents summary: %+v", got.Agents)
	}
}

func TestPublishPostmortemFallbackAndSuccess(t *testing.T) {
	inc := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": statusv1alpha1.SchemeGroupVersion.String(),
		"kind":       "StatusIncident",
		"metadata":   map[string]any{"name": "api-outage", "uid": "uid-1"},
		"spec": map[string]any{
			"title":              "API Gateway 502 spike",
			"impact":             "major",
			"status":             "resolved",
			"affectedComponents": []any{"api-gateway"},
			"postmortemSummary":  "Keep-alive timeout mismatch.",
		},
		"status": map[string]any{"durationMinutes": int64(22)},
	}}
	fc := fake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(t), testListKinds(), inc)

	// 1. Nil Config -> HTTP 200 graceful fallback with previewMarkdown (never pre-GETs documentlibraries/default)
	res, err := performPublishPostmortem(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: fc,
	}, "api-outage", publishPostmortemRequest{
		RootCause: "Keep-alive socket drained early during TLS reload.",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Available || res.Library != "default" || !strings.Contains(res.PreviewMarkdown, "API Gateway 502 spike") {
		t.Fatalf("unexpected fallback result: %+v", res)
	}

	// 2. Verbcall returns 404 -> HTTP 200 available=false with previewMarkdown
	ws404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			t.Errorf("must not pre-GET documentlibraries/default, got %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"NotFound","message":"not bound"}}`))
	}))
	defer ws404.Close()

	res404, err := performPublishPostmortem(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: fc,
		Config:    &rest.Config{Host: ws404.URL},
	}, "api-outage", publishPostmortemRequest{})
	if err != nil {
		t.Fatalf("404 fallback should return nil error, got %v", err)
	}
	if res404.Available || !strings.Contains(res404.PreviewMarkdown, "Preventive Action Items") {
		t.Fatalf("unexpected 404 fallback result: %+v", res404)
	}

	// 3. Verbcall succeeds -> annotates StatusIncident with postmortem-doc
	wsOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/documentlibraries/default/create-document") {
			t.Errorf("unexpected worksuite path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"document":{"name":"pm-api-outage-abc","title":"Postmortem: API Gateway 502 spike"}}}`))
	}))
	defer wsOK.Close()

	resOK, err := performPublishPostmortem(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: fc,
		Config:    &rest.Config{Host: wsOK.URL},
	}, "api-outage", publishPostmortemRequest{RootCause: "TLS reload drain bug"})
	if err != nil {
		t.Fatalf("success publish error: %v", err)
	}
	if !resOK.Available || resOK.Document != "pm-api-outage-abc" {
		t.Fatalf("unexpected publish success: %+v", resOK)
	}
	updated, err := fc.Resource(statusIncidentsGVR).Get(context.Background(), "api-outage", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if updated.GetAnnotations()[statuspage.AnnotationPostmortemDoc] != "pm-api-outage-abc" {
		t.Fatalf("expected postmortem annotation on incident, got %+v", updated.GetAnnotations())
	}
}

func TestCreateFollowupWorkItemDraftOnlyAndSchemaLag(t *testing.T) {
	inc := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": statusv1alpha1.SchemeGroupVersion.String(),
		"kind":       "StatusIncident",
		"metadata":   map[string]any{"name": "webhook-lag", "uid": "uid-2"},
		"spec": map[string]any{
			"title":              "Webhook worker lag",
			"impact":             "minor",
			"status":             "monitoring",
			"affectedComponents": []any{"webhooks-worker"},
		},
	}}
	pipe := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
		"kind":       "Pipeline",
		"metadata":   map[string]any{"name": "platform-pipe"},
	}}
	fc := fake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(t), testListKinds(), inc, pipe)

	// 1. Success strictly forces spec.state == "Draft"
	var gotState string
	fc.PrependReactor("create", "workitems", func(action ktesting.Action) (bool, runtime.Object, error) {
		ca := action.(ktesting.CreateAction)
		u := ca.GetObject().(*unstructured.Unstructured)
		gotState, _, _ = unstructured.NestedString(u.Object, "spec", "state")
		return false, nil, nil
	})
	res, err := performCreateFollowupWorkItem(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: fc,
	}, "webhook-lag", createFollowupWorkItemRequest{})
	if err != nil {
		t.Fatalf("create workitem failed: %v", err)
	}
	if !res.Available || res.State != "Draft" || gotState != "Draft" {
		t.Fatalf("expected Draft workitem, got res=%+v gotState=%q", res, gotState)
	}
	updated, err := fc.Resource(statusIncidentsGVR).Get(context.Background(), "webhook-lag", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if updated.GetAnnotations()[statuspage.AnnotationFactoryWorkItem] == "" {
		t.Fatalf("expected factory-workitem annotation, got %+v", updated.GetAnnotations())
	}

	// 2. Schema-lag Invalid error rejecting "Draft" -> HTTP 200 available=false schemaLag=true + copyable Draft YAML/JSON
	fcLag := fake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(t), testListKinds(), inc, pipe)
	fcLag.PrependReactor("create", "workitems", func(_ ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewBadRequest(`spec.state: Unsupported value: "Draft": supported values: "Active"`)
	})
	resLag, err := performCreateFollowupWorkItem(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: fcLag,
	}, "webhook-lag", createFollowupWorkItemRequest{})
	if err != nil {
		t.Fatalf("schema lag should return nil error, got %v", err)
	}
	if resLag.Available || !resLag.SchemaLag || !strings.Contains(resLag.ManifestYAML, `state: "Draft"`) || !strings.Contains(resLag.ManifestJSON, `"state": "Draft"`) {
		t.Fatalf("unexpected schemaLag response: %+v", resLag)
	}

	// 3. Factory bound with 0 pipelines -> HTTP 200 available=false without calling Create
	fcEmpty := fake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(t), testListKinds(), inc)
	createdCalled := false
	fcEmpty.PrependReactor("create", "workitems", func(_ ktesting.Action) (bool, runtime.Object, error) {
		createdCalled = true
		return false, nil, nil
	})
	resEmpty, err := performCreateFollowupWorkItem(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: fcEmpty,
	}, "webhook-lag", createFollowupWorkItemRequest{})
	if err != nil {
		t.Fatalf("zero-pipeline fallback should return nil error, got %v", err)
	}
	if createdCalled || resEmpty.Available || !strings.Contains(resEmpty.Reason, "no Factory Pipeline") {
		t.Fatalf("expected no Create when 0 pipelines, got called=%v res=%+v", createdCalled, resEmpty)
	}
}

func TestFailOpMapsVerbcallAndInvalidErrors(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/x", bytes.NewReader(nil))
	failOp(rec, req, &verbcall.Error{Status: http.StatusUnprocessableEntity, Code: "Bad", Message: "invalid payload"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("verbcall 422 mapped to %d, want 422", rec.Code)
	}

	rec = httptest.NewRecorder()
	failOp(rec, req, apierrors.NewBadRequest("bad field"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad request mapped to %d, want 400", rec.Code)
	}
}
