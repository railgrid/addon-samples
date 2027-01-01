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
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func TestTheAddonInstalls(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if _, err := def.Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}

	// Verify all 6 platform requirements are declared Optional: true.
	if len(def.Spec.Requires) != 6 {
		t.Fatalf("expected 6 optional platform requirements, got %d", len(def.Spec.Requires))
	}
	for _, req := range def.Spec.Requires {
		if !req.Optional {
			t.Fatalf("requirement %q must have Optional: true", req.Name)
		}
	}

	// Verify embedded skill package exists.
	if def.Skills == nil {
		t.Fatalf("expected Addon.Skills to be configured")
	}
	data, err := fs.ReadFile(def.Skills, "experiment-analysis/SKILL.md")
	if err != nil {
		t.Fatalf("reading embedded skill: %v", err)
	}
	if !strings.Contains(string(data), "name: experiment-analysis") {
		t.Fatalf("unexpected skill content")
	}
}

func newFakeWorkspaceClient(objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	_ = experimentsv1alpha1.AddToScheme(scheme)
	listKinds := map[schema.GroupVersionResource]string{
		experimentsRes:    "ExperimentList",
		metricsRes:        "MetricDefinitionList",
		semanticModelsGVR: "SemanticModelList",
		warehousesGVR:     "WarehouseList",
		warehouseTblsGVR:  "TableList",
		worksuiteDocsGVR:  "DocumentList",
		worksuiteLibsGVR:  "DocumentLibraryList",
		codeReposGVR:      "RepositoryList",
		codePRsGVR:        "PullRequestList",
		factoryPipesGVR:   "PipelineList",
		factoryItemsGVR:   "WorkItemList",
		agentsGVR:         "AgentList",
		agentRunsGVR:      "RunList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds, objects...)
}

func sampleUnstructuredExp() *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": experimentsv1alpha1.SchemeGroupVersion.String(),
			"kind":       "Experiment",
			"metadata": map[string]any{
				"name": "checkout-v2",
				"uid":  "uid-checkout-v2",
			},
			"spec": map[string]any{
				"displayName":          "One-Click Checkout",
				"hypothesis":           "Inline drawer boosts checkout completion.",
				"owner":                "growth",
				"primaryMetricRef":     "checkout-conversion",
				"repositoryRef":        "addon-experiments",
				"featureFlagKey":       "ff_one_click_checkout",
				"state":                "running",
				"trafficAllocationPct": int64(100),
				"variants": []any{
					map[string]any{"key": "control", "name": "Control", "weight": int64(50), "isControl": true},
					map[string]any{"key": "drawer", "name": "Inline Drawer", "weight": int64(50)},
				},
			},
		},
	}
}

func TestProbeIntegrationsGracefulDegradation(t *testing.T) {
	repo := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1",
			"kind":       "Repository",
			"metadata":   map[string]any{"name": "addon-experiments"},
			"spec":       map[string]any{"owner": "railgrid/addon-samples", "name": "addon-experiments", "defaultBranch": "main"},
		},
	}
	pipe := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "Pipeline",
			"metadata":   map[string]any{"name": "railgrid-e7uwh0"},
			"spec":       map[string]any{"displayName": "Railgrid Pipeline", "repositoryRef": "addon-experiments"},
			"status":     map[string]any{"ready": true},
		},
	}
	doc := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1",
			"kind":       "Document",
			"metadata":   map[string]any{"name": "doc-1"},
			"spec":       map[string]any{"title": "Q4 Experiment Plan"},
		},
	}
	ag := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1",
			"kind":       "Agent",
			"metadata":   map[string]any{"name": "workspace-assistant"},
			"spec":       map[string]any{"displayName": "Workspace Assistant"},
		},
	}

	client := newFakeWorkspaceClient(repo, pipe, doc, ag)
	// Simulate semantic-ai and data-warehouse NOT bound in cluster (404 NotFound / 403 Forbidden).
	client.PrependReactor("list", "semanticmodels", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "semantic-ai.railgrid.ai", Resource: "semanticmodels"}, "")
	})
	client.PrependReactor("list", "tables", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "data-warehouse.railgrid.ai", Resource: "tables"}, "", nil)
	})

	resp := probeIntegrations(context.Background(), addon.Call{Workspace: client})
	if resp.Integrations["semantic-ai"].Available {
		t.Fatalf("expected semantic-ai available=false when NotFound")
	}
	if resp.Integrations["data-warehouse"].Available {
		t.Fatalf("expected data-warehouse available=false when Forbidden")
	}
	if !resp.Integrations["code"].Available || resp.Integrations["code"].Count != 1 {
		t.Fatalf("expected code available=true count=1, got %+v", resp.Integrations["code"])
	}
	if !resp.Integrations["worksuite"].Available || resp.Integrations["worksuite"].Count != 1 {
		t.Fatalf("expected worksuite available=true count=1, got %+v", resp.Integrations["worksuite"])
	}
	if !resp.Integrations["factory"].Available || resp.Integrations["factory"].Count != 1 {
		t.Fatalf("expected factory available=true count=1, got %+v", resp.Integrations["factory"])
	}
	if !resp.Integrations["agents"].Available || resp.Integrations["agents"].Count != 1 {
		t.Fatalf("expected agents available=true count=1, got %+v", resp.Integrations["agents"])
	}
}

func TestSyncWarehouseMetricsUnboundReturnsPreviewSQL(t *testing.T) {
	expU := sampleUnstructuredExp()
	client := newFakeWorkspaceClient(expU)
	client.PrependReactor("list", "semanticmodels", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "semantic-ai.railgrid.ai", Resource: "semanticmodels"}, "")
	})
	client.PrependReactor("list", "tables", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "data-warehouse.railgrid.ai", Resource: "tables"}, "")
	})

	call := addon.Call{Workspace: client}
	exp, err := getExperiment(context.Background(), call, "checkout-v2")
	if err != nil {
		t.Fatal(err)
	}
	res, err := syncWarehouseMetrics(context.Background(), nil, call, exp, SyncWarehouseInput{})
	if err != nil {
		t.Fatalf("syncWarehouseMetrics failed unexpectedly: %v", err)
	}
	if res.Available || res.SemanticAvailable || res.WarehouseAvailable {
		t.Fatalf("expected available=false when optional add-ons unbound, got %+v", res)
	}
	if !strings.Contains(res.PreviewSQL, "SELECT") || !strings.Contains(res.PreviewSQL, "'checkout-v2'") {
		t.Fatalf("expected ready-to-run previewSQL, got: %s", res.PreviewSQL)
	}
}

func TestPublishReadoutVirtualDefaultLibraryAndUnboundFallback(t *testing.T) {
	expU := sampleUnstructuredExp()
	client := newFakeWorkspaceClient(expU)

	var gotPath string
	var gotTitle string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		var env struct {
			Input struct {
				Name     string `json:"name"`
				Title    string `json:"title"`
				Markdown string `json:"markdown"`
			} `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&env)
		gotTitle = env.Input.Title
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": map[string]any{
				"document": map[string]any{
					"name":  env.Input.Name,
					"title": env.Input.Title,
				},
			},
		})
	}))
	defer srv.Close()

	call := addon.Call{
		Workspace: client,
		Config:    &rest.Config{Host: srv.URL},
	}
	exp, err := getExperiment(context.Background(), call, "checkout-v2")
	if err != nil {
		t.Fatal(err)
	}
	// 0 DocumentLibrary CRs exist in fake client -> MUST route directly to virtual "default" library!
	res, err := publishExperimentReadout(context.Background(), nil, call, exp, PublishReadoutInput{
		Notes: "Validated across web and mobile cohorts.",
	})
	if err != nil {
		t.Fatalf("publishExperimentReadout failed: %v", err)
	}
	if !res.Available || res.Library != "default" || res.DocumentRef == "" {
		t.Fatalf("unexpected publish readout result: %+v", res)
	}
	if !strings.HasSuffix(gotPath, "/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document") {
		t.Fatalf("unexpected worksuite path: %s", gotPath)
	}
	if !strings.Contains(gotTitle, "One-Click Checkout") || !strings.Contains(res.Markdown, "SRM") {
		t.Fatalf("readout missing title/SRM markdown: title=%q", gotTitle)
	}
	// Verify experiment CR was updated with LinkedDocumentRef.
	updated, err := getExperiment(context.Background(), call, "checkout-v2")
	if err != nil || updated.Spec.LinkedDocumentRef != res.DocumentRef {
		t.Fatalf("linkedDocumentRef not saved: got %q want %q (err=%v)", updated.Spec.LinkedDocumentRef, res.DocumentRef, err)
	}

	// Now verify unbound fallback returns available=false with compiled Markdown (never 500).
	unboundClient := newFakeWorkspaceClient(sampleUnstructuredExp())
	unboundClient.PrependReactor("list", "documentlibraries", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "worksuite.railgrid.ai", Resource: "documentlibraries"}, "")
	})
	unboundCall := addon.Call{Workspace: unboundClient}
	exp2, _ := getExperiment(context.Background(), unboundCall, "checkout-v2")
	res2, err := publishExperimentReadout(context.Background(), nil, unboundCall, exp2, PublishReadoutInput{})
	if err != nil {
		t.Fatalf("unbound publish readout returned error: %v", err)
	}
	if res2.Available || res2.Markdown == "" {
		t.Fatalf("expected available=false with markdown fallback, got %+v", res2)
	}
}

func TestCreateRolloutWorkItemAlwaysDraft(t *testing.T) {
	expU := sampleUnstructuredExp()
	pipe := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "Pipeline",
			"metadata":   map[string]any{"name": "railgrid-e7uwh0"},
			"spec":       map[string]any{"displayName": "Railgrid Pipeline", "repositoryRef": "addon-experiments"},
		},
	}
	client := newFakeWorkspaceClient(expU, pipe)
	call := addon.Call{Workspace: client}
	exp, err := getExperiment(context.Background(), call, "checkout-v2")
	if err != nil {
		t.Fatal(err)
	}

	res, err := createRolloutWorkItem(context.Background(), nil, call, exp, CreateRolloutWorkItemInput{
		WinningVariant: "drawer",
		Action:         "rollout",
	})
	if err != nil {
		t.Fatalf("createRolloutWorkItem failed: %v", err)
	}
	if !res.Available || !res.Created || res.State != "Draft" || res.PipelineRef != "railgrid-e7uwh0" {
		t.Fatalf("unexpected rollout workitem result: %+v", res)
	}

	// Verify actual stored Factory WorkItem CR has state == "Draft" (NEVER "Active").
	createdWI, err := client.Resource(factoryItemsGVR).Get(context.Background(), res.WorkItemRef, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("fetching created WorkItem: %v", err)
	}
	state, _, _ := unstructured.NestedString(createdWI.Object, "spec", "state")
	if state != "Draft" {
		t.Fatalf("WorkItem spec.state = %q, MUST ALWAYS be Draft", state)
	}
	criteria, _, _ := unstructured.NestedStringSlice(createdWI.Object, "spec", "acceptanceCriteria")
	if len(criteria) < 3 {
		t.Fatalf("expected acceptance criteria checklist, got %v", criteria)
	}
	updated, _ := getExperiment(context.Background(), call, "checkout-v2")
	if updated.Spec.LinkedWorkItemRef != res.WorkItemRef {
		t.Fatalf("linkedWorkItemRef = %q, want %q", updated.Spec.LinkedWorkItemRef, res.WorkItemRef)
	}
}

func TestSuffixedDNSNamePreservesRandomSuffix(t *testing.T) {
	longExp := strings.Repeat("a", 60)
	a := suffixedDNSName("exp-rollout-", longExp)
	b := suffixedDNSName("exp-rollout-", longExp)
	if len(a) > 63 || len(b) > 63 {
		t.Fatalf("name exceeds 63 chars: len(a)=%d len(b)=%d", len(a), len(b))
	}
	if a == b {
		t.Fatalf("long experiment name lost random suffix uniqueness: %q == %q", a, b)
	}
	parts := strings.Split(a, "-")
	if last := parts[len(parts)-1]; len(last) != 8 {
		t.Fatalf("expected 8-char random hex suffix, got %q in %q", last, a)
	}
}

func TestFailUpstreamErrorMapsK8sAndVerbcallStatuses(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name: "k8s Invalid maps to 422",
			err: apierrors.NewInvalid(
				schema.GroupKind{Group: "factory.providers.railgrid.ai", Kind: "WorkItem"},
				"wi-1",
				field.ErrorList{field.NotSupported(field.NewPath("spec", "state"), "Draft", []string{"Active", "Cancelled"})},
			),
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "InvalidResource",
		},
		{
			name:       "k8s BadRequest maps to 400",
			err:        apierrors.NewBadRequest("invalid spec"),
			wantStatus: http.StatusBadRequest,
			wantCode:   "BadRequest",
		},
		{
			name:       "verbcall 403 preserves 403",
			err:        &verbcall.Error{Verb: "create-document", Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"},
			wantStatus: http.StatusForbidden,
			wantCode:   "Forbidden",
		},
		{
			name:       "verbcall 500 maps to 502",
			err:        &verbcall.Error{Verb: "execute-sql", Status: http.StatusInternalServerError, Code: "BackendError", Message: "boom"},
			wantStatus: http.StatusBadGateway,
			wantCode:   "BackendError",
		},
		{
			name:       "generic error maps to 502",
			err:        errors.New("upstream transport failure"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "WorkItemFailed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			failUpstreamError(rec, "WorkItemFailed", tc.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("response is not JSON: %v", err)
			}
			if body.Error.Code != tc.wantCode {
				t.Fatalf("error.code = %q, want %q", body.Error.Code, tc.wantCode)
			}
		})
	}
}

func TestCreateRolloutWorkItemDraftEnumRemediation(t *testing.T) {
	expU := sampleUnstructuredExp()
	pipe := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "Pipeline",
			"metadata":   map[string]any{"name": "railgrid-e7uwh0"},
			"spec":       map[string]any{"displayName": "Railgrid Pipeline", "repositoryRef": "addon-experiments"},
		},
	}
	client := newFakeWorkspaceClient(expU, pipe)
	client.PrependReactor("create", "workitems", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewInvalid(
			schema.GroupKind{Group: "factory.providers.railgrid.ai", Kind: "WorkItem"},
			"exp-rollout",
			field.ErrorList{field.NotSupported(field.NewPath("spec", "state"), "Draft", []string{"Active", "Cancelled"})},
		)
	})

	call := addon.Call{Workspace: client}
	exp, err := getExperiment(context.Background(), call, "checkout-v2")
	if err != nil {
		t.Fatal(err)
	}
	res, err := createRolloutWorkItem(context.Background(), nil, call, exp, CreateRolloutWorkItemInput{
		WinningVariant: "drawer",
		Action:         "rollout",
	})
	if err != nil {
		t.Fatalf("expected structured remediation response instead of error, got: %v", err)
	}
	if !res.Available || res.Created || !res.SchemaLag || res.State != "Draft" {
		t.Fatalf("unexpected remediation result: %+v", res)
	}
	if res.Remediation == "" || !strings.Contains(res.PayloadYAML, "state: Draft") || !strings.Contains(res.PayloadJSON, `"state": "Draft"`) {
		t.Fatalf("expected Draft YAML/JSON payloads and remediation guidance, got: %+v", res)
	}
	if strings.Contains(res.PayloadYAML, "state: Active") || strings.Contains(res.PayloadJSON, `"state": "Active"`) {
		t.Fatalf("payload must NEVER contain state: Active")
	}
}
