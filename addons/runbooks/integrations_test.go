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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/runbooks/migrations"
	"github.com/railgrid/addon-samples/addons/runbooks/runbooks"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := runbooksv1alpha1.AddToScheme(s); err != nil {
		t.Fatalf("add runbooks scheme: %v", err)
	}
	return s
}

func testGVRToListKind() map[schema.GroupVersionResource]string {
	return map[schema.GroupVersionResource]string{
		runbooksGVR:           "RunbookList",
		executionsGVR:         "RunbookExecutionList",
		edgesKubernetesGVR:    "KubernetesClusterList",
		edgesLinuxGVR:         "LinuxServerList",
		edgesMacOSGVR:         "MacOSServerList",
		edgesWindowsGVR:       "WindowsServerList",
		infraInstancesGVR:     "InstanceList",
		infraTemplatesGVR:     "TemplateList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		factoryPipelinesGVR:   "PipelineList",
		factoryWorkItemsGVR:   "WorkItemList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
	}
}

func testRunbookUnstructured(name string) *unstructured.Unstructured {
	rb := &runbooksv1alpha1.Runbook{
		TypeMeta: metav1.TypeMeta{
			APIVersion: runbooksv1alpha1.SchemeGroupVersion.String(),
			Kind:       "Runbook",
		},
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: runbooksv1alpha1.RunbookSpec{
			Title:            "PostgreSQL Primary Failover",
			Service:          "payments-db",
			Owner:            "data-platform",
			Severity:         runbooksv1alpha1.SeveritySev1,
			Category:         runbooksv1alpha1.CategoryDatabase,
			EstimatedMinutes: 20,
			Active:           true,
			Version:          1,
			Steps: []runbooksv1alpha1.RunbookStep{
				{
					ID:              "check-lag",
					Title:           "Check Patroni replication lag",
					Command:         "patronictl list payments-prod",
					OwnerRole:       "SRE",
					ExpectedMinutes: 3,
					RollbackNote:    "Read-only check",
				},
				{
					ID:               "promote-standby",
					Title:            "Promote synchronous standby",
					Command:          "patronictl failover payments-prod --force",
					OwnerRole:        "DBA Lead",
					ExpectedMinutes:  7,
					RequiresApproval: true,
					RollbackNote:     "Re-init old primary as standby",
				},
			},
		},
	}
	m, _ := runtime.DefaultUnstructuredConverter.ToUnstructured(rb)
	return &unstructured.Unstructured{Object: m}
}

func testExecutionUnstructured(name, runbookRef string, uid types.UID) *unstructured.Unstructured {
	now := metav1.NewTime(time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))
	ex := &runbooksv1alpha1.RunbookExecution{
		TypeMeta: metav1.TypeMeta{
			APIVersion: runbooksv1alpha1.SchemeGroupVersion.String(),
			Kind:       "RunbookExecution",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			UID:  uid,
			Annotations: map[string]string{
				annotationTargetKind: "kubernetescluster",
				annotationTargetName: "prod-us-east-1",
			},
		},
		Spec: runbooksv1alpha1.RunbookExecutionSpec{
			RunbookRef:  runbookRef,
			Title:       "Payments DB incident failover",
			IncidentRef: "INC-2026-404",
			TriggeredBy: "priya.nair",
			Environment: runbooksv1alpha1.EnvProd,
			State:       runbooksv1alpha1.ExecutionStateCompleted,
			Summary:     "Failover completed with zero data loss.",
			StartedAt:   &now,
		},
	}
	m, _ := runtime.DefaultUnstructuredConverter.ToUnstructured(ex)
	return &unstructured.Unstructured{Object: m}
}

func TestGatherIntegrationsAllConnected(t *testing.T) {
	objs := []runtime.Object{
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "edges.railgrid.ai/v1alpha1", "kind": "KubernetesCluster",
			"metadata": map[string]any{"name": "prod-us-east-1"},
			"status":   map[string]any{"phase": "Ready", "connected": true, "hostname": "k8s-east-01", "agentVersion": "v0.4.35"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "edges.railgrid.ai/v1alpha1", "kind": "LinuxServer",
			"metadata": map[string]any{"name": "pg-standby-west-2"},
			"status":   map[string]any{"phase": "Ready", "connected": true, "hostname": "pg-west-2.internal"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "edges.railgrid.ai/v1alpha1", "kind": "MacOSServer",
			"metadata": map[string]any{"name": "mac-build-01"},
			"status":   map[string]any{"phase": "Disconnected", "connected": false},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "edges.railgrid.ai/v1alpha1", "kind": "WindowsServer",
			"metadata": map[string]any{"name": "win-ad-01"},
			"status":   map[string]any{"phase": "Ready", "connected": true},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "infrastructure.railgrid.ai/v1alpha1", "kind": "Instance",
			"metadata": map[string]any{"name": "payments-pg-prod"},
			"spec":     map[string]any{"template": "postgresql-ha"},
			"status":   map[string]any{"phase": "Ready", "url": "postgres://payments-pg-prod.internal:5432"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "infrastructure.railgrid.ai/v1alpha1", "kind": "Template",
			"metadata": map[string]any{"name": "postgresql-ha"},
			"spec":     map[string]any{"displayName": "PostgreSQL HA", "category": "Databases", "version": "16.4.0"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "Repository",
			"metadata": map[string]any{"name": "payments-infra"},
			"spec":     map[string]any{"owner": "acme", "name": "payments-infra", "defaultBranch": "main"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1", "kind": "PullRequest",
			"metadata": map[string]any{"name": "pr-412"},
			"spec":     map[string]any{"repositoryRef": "payments-infra", "title": "Tune Patroni failover timeout", "branch": "fix/patroni"},
			"status":   map[string]any{"number": int64(412), "phase": "Open"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "worksuite.railgrid.ai/v1alpha1", "kind": "Document",
			"metadata": map[string]any{"name": "sre-audit-01"},
			"spec":     map[string]any{"title": "Q4 DR Failover Audit"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1", "kind": "Pipeline",
			"metadata": map[string]any{"name": "sre-automation"},
			"spec":     map[string]any{"displayName": "SRE Automation", "repositoryRef": "payments-infra"},
			"status":   map[string]any{"ready": true},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1", "kind": "WorkItem",
			"metadata": map[string]any{"name": "wi-1"},
			"spec":     map[string]any{"title": "Automate DNS weight shift", "pipelineRef": "sre-automation", "state": "Draft"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1", "kind": "Agent",
			"metadata": map[string]any{"name": "sre-responder"},
			"spec":     map[string]any{"displayName": "SRE Incident Responder"},
		}},
	}

	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), objs...)
	resp := gatherIntegrations(context.Background(), addon.Call{Workspace: client})

	if !resp.Edges.Available || resp.Edges.TotalCount != 4 || resp.Edges.ConnectedCount != 3 {
		t.Fatalf("unexpected edges integration: %+v", resp.Edges)
	}
	if resp.Edges.KubernetesCount != 1 || resp.Edges.LinuxCount != 1 || resp.Edges.MacOSCount != 1 || resp.Edges.WindowsCount != 1 {
		t.Fatalf("unexpected edges counts: %+v", resp.Edges)
	}
	if !resp.Infrastructure.Available || resp.Infrastructure.InstanceCount != 1 || resp.Infrastructure.TemplateCount != 1 || resp.Infrastructure.ReadyCount != 1 {
		t.Fatalf("unexpected infrastructure integration: %+v", resp.Infrastructure)
	}
	if !resp.Code.Available || resp.Code.RepositoryCount != 1 || resp.Code.PullRequestCount != 1 {
		t.Fatalf("unexpected code integration: %+v", resp.Code)
	}
	if !resp.Worksuite.Available || resp.Worksuite.DocumentCount != 1 {
		t.Fatalf("unexpected worksuite integration: %+v", resp.Worksuite)
	}
	if !resp.Factory.Available || resp.Factory.PipelineCount != 1 || resp.Factory.WorkItemCount != 1 {
		t.Fatalf("unexpected factory integration: %+v", resp.Factory)
	}
	if !resp.Agents.Available || resp.Agents.AgentCount != 1 {
		t.Fatalf("unexpected agents integration: %+v", resp.Agents)
	}
}

func TestGatherIntegrationsGracefulDegradationWhenAbsent(t *testing.T) {
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind())
	for _, res := range []string{"kubernetesclusters", "linuxservers", "macosservers", "windowsservers"} {
		r := res
		client.PrependReactor("list", r, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, &meta.NoResourceMatchError{PartialResource: schema.GroupVersionResource{Group: "edges.railgrid.ai", Version: "v1alpha1", Resource: r}}
		})
	}
	for _, res := range []string{"instances", "templates"} {
		r := res
		client.PrependReactor("list", r, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "infrastructure.railgrid.ai", Resource: r}, "", nil)
		})
	}
	for _, res := range []string{"repositories", "pullrequests"} {
		r := res
		client.PrependReactor("list", r, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "code.railgrid.ai", Resource: r}, "")
		})
	}
	for _, res := range []string{"documents", "documentlibraries"} {
		r := res
		client.PrependReactor("list", r, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "worksuite.railgrid.ai", Resource: r}, "")
		})
	}
	client.PrependReactor("list", "pipelines", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewUnauthorized("unauthorized")
	})
	client.PrependReactor("list", "agents", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewMethodNotSupported(agentsAgentsGVR.GroupResource(), "list")
	})

	resp := gatherIntegrations(context.Background(), addon.Call{Workspace: client, Config: nil})
	if resp.Edges.Available || resp.Infrastructure.Available || resp.Code.Available || resp.Worksuite.Available || resp.Factory.Available || resp.Agents.Available {
		t.Fatalf("expected all 6 optional integrations unavailable, got %+v", resp)
	}
	if resp.Edges.Reason == "" || resp.Infrastructure.Reason == "" || resp.Factory.Reason == "" {
		t.Fatalf("expected descriptive unavailable reasons, got %+v", resp)
	}

	// Nil workspace must also degrade cleanly without panicking.
	nilResp := gatherIntegrations(context.Background(), addon.Call{})
	if nilResp.Edges.Available || nilResp.Infrastructure.Available || nilResp.Worksuite.Available {
		t.Fatalf("expected unavailable for nil workspace: %+v", nilResp)
	}
}

func TestIntegrationsEndpointRBACDenied(t *testing.T) {
	// Zero-value addon.Call has nil reviewer, so call.Allowed returns an error -> 403 Forbidden.
	eps := endpoints(nil)
	var intEP addon.Endpoint
	for _, ep := range eps {
		if ep.Name == "integrations" {
			intEP = ep
			break
		}
	}
	if intEP.Handle == nil {
		t.Fatal("integrations endpoint not registered")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	intEP.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Resource: "integrations"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when RBAC check fails, got %d: %s", rec.Code, rec.Body.String())
	}

	// POST must return 405 Method Not Allowed.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/integrations", nil)
	intEP.Handle(rec2, req2, addon.Call{Request: virtualworkspace.Request{Resource: "integrations"}})
	if rec2.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /integrations, got %d", rec2.Code)
	}
}

func TestPublishAuditDocDirectAndGracefulFallback(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team-sre")

	rbObj := testRunbookUnstructured("pg-failover")
	exObj := testExecutionUnstructured("pg-failover-run1", "pg-failover", types.UID("uid-audit-1"))
	_, err := runbooks.MaterializeSteps(ctx, ws, "uid-audit-1", "pg-failover-run1", "pg-failover", []runbooksv1alpha1.RunbookStep{
		{ID: "check-lag", Title: "Check Patroni replication lag", Command: "patronictl list", OwnerRole: "SRE", ExpectedMinutes: 3},
		{ID: "promote-standby", Title: "Promote standby", OwnerRole: "DBA", ExpectedMinutes: 7, RequiresApproval: true, RollbackNote: "Re-init old primary"},
	})
	if err != nil {
		t.Fatal(err)
	}

	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), rbObj, exObj)

	origCallVerb := callVerb
	t.Cleanup(func() { callVerb = origCallVerb })

	// Case 1: Worksuite returns 404/NoMatch on virtual documentlibraries/default/create-document -> HTTP 200 available=false + previewMarkdown.
	var calledLib, calledVerb string
	callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		calledLib = name
		calledVerb = verb
		return &verbcall.Error{Verb: verb, Status: http.StatusNotFound, Code: "NotFound", Message: "documentlibraries not found"}
	}
	res, err := doPublishAuditDoc(ctx, ws, addon.Call{Request: virtualworkspace.Request{Cluster: "team-sre"}, Workspace: client, Config: &rest.Config{Host: "https://kcp.local"}}, "pg-failover-run1", publishAuditDocInput{
		RootCause:       "Primary EBS volume stall",
		FollowUpActions: "- Automate Patroni health probe",
		IncludeCommands: true,
	})
	if err != nil {
		t.Fatalf("expected graceful fallback, got err: %v", err)
	}
	if res.Available {
		t.Fatalf("expected available=false on 404, got %+v", res)
	}
	if calledLib != "default" || calledVerb != "create-document" {
		t.Fatalf("expected direct call to documentlibraries/default/create-document, got %s/%s", calledLib, calledVerb)
	}
	if !strings.Contains(res.PreviewMarkdown, "Primary EBS volume stall") || !strings.Contains(res.PreviewMarkdown, "patronictl list") {
		t.Fatalf("expected previewMarkdown to contain root cause and step commands, got:\n%s", res.PreviewMarkdown)
	}

	// Case 2: Nil call.Config degrades cleanly to available=false + previewMarkdown.
	resNil, err := doPublishAuditDoc(ctx, ws, addon.Call{Request: virtualworkspace.Request{Cluster: "team-sre"}, Workspace: client, Config: nil}, "pg-failover-run1", publishAuditDocInput{})
	if err != nil || resNil.Available || resNil.PreviewMarkdown == "" {
		t.Fatalf("expected graceful nil config fallback, got res=%+v err=%v", resNil, err)
	}

	// Case 3: Worksuite returns 200 success -> annotates execution CR and returns available=true.
	callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		raw := `{"document":{"name":"audit-pg-failover-123","title":"Post-Execution Audit Report"}}`
		return json.Unmarshal([]byte(raw), out)
	}
	resOK, err := doPublishAuditDoc(ctx, ws, addon.Call{Request: virtualworkspace.Request{Cluster: "team-sre"}, Workspace: client, Config: &rest.Config{Host: "https://kcp.local"}}, "pg-failover-run1", publishAuditDocInput{})
	if err != nil {
		t.Fatalf("expected publish success, got err: %v", err)
	}
	if !resOK.Available || resOK.Document != "audit-pg-failover-123" {
		t.Fatalf("unexpected publish success result: %+v", resOK)
	}
	if resOK.Execution == nil || resOK.Execution.Annotations[annotationAuditDoc] != "audit-pg-failover-123" {
		t.Fatalf("expected execution annotated with audit doc ref, got %+v", resOK.Execution)
	}

	// Case 4: Non-availability 400 verbcall.Error maps to 400 (never 503 DatabaseUnavailable).
	callVerb = func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error {
		return &verbcall.Error{Verb: verb, Status: http.StatusBadRequest, Code: "InvalidMarkdown", Message: "title too long"}
	}
	_, errBad := doPublishAuditDoc(ctx, ws, addon.Call{Request: virtualworkspace.Request{Cluster: "team-sre"}, Workspace: client, Config: &rest.Config{Host: "https://kcp.local"}}, "pg-failover-run1", publishAuditDocInput{})
	rec := httptest.NewRecorder()
	handleDomainError(rec, httptest.NewRequest(http.MethodPost, "/", nil), errBad)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for 400 verbcall.Error, got %d: %s", rec.Code, rec.Body.String())
	}

	// Case 5: Upstream 500 verbcall.Error maps to 502 BadGateway (never 503 DatabaseUnavailable).
	rec502 := httptest.NewRecorder()
	handleDomainError(rec502, httptest.NewRequest(http.MethodPost, "/", nil), &verbcall.Error{Verb: "create-document", Status: 500, Code: "Internal", Message: "boom"})
	if rec502.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 BadGateway for 500 verbcall.Error, got %d: %s", rec502.Code, rec502.Body.String())
	}
}

func TestAutomateStepWorkItemDraftOnlyAndSchemaLag(t *testing.T) {
	ctx := t.Context()
	rbObj := testRunbookUnstructured("pg-failover")
	pipeObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
		"kind":       "Pipeline",
		"metadata":   map[string]any{"name": "sre-automation"},
		"spec":       map[string]any{"displayName": "SRE Automation", "repositoryRef": "payments-infra"},
		"status":     map[string]any{"ready": true},
	}}

	// Case 1: Parent/child ownership check rejects stepId that doesn't belong to runbook.
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), rbObj, pipeObj)
	_, err := doAutomateStepWorkItem(ctx, addon.Call{Workspace: client}, "pg-failover", automateStepWorkItemInput{
		StepID: "foreign-step-id",
	})
	if !errors.Is(err, runbooks.ErrStepNotFound) {
		t.Fatalf("expected ErrStepNotFound for foreign stepId, got %v", err)
	}

	// Case 2: Successful creation strictly enforces spec.state == "Draft" (never "Active").
	var createdState string
	client.PrependReactor("create", "workitems", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ca := action.(k8stesting.CreateAction)
		u := ca.GetObject().(*unstructured.Unstructured)
		createdState = nestedString(u, "spec", "state")
		return false, nil, nil
	})
	res, err := doAutomateStepWorkItem(ctx, addon.Call{Workspace: client}, "pg-failover", automateStepWorkItemInput{
		StepID:     "check-lag",
		TargetKind: "kubernetescluster",
		TargetName: "prod-us-east-1",
	})
	if err != nil {
		t.Fatalf("automate step failed: %v", err)
	}
	if !res.Available || !res.Created || res.State != "Draft" || createdState != "Draft" {
		t.Fatalf("expected Draft WorkItem created, got res=%+v createdState=%q", res, createdState)
	}
	if !strings.Contains(res.ManifestYAML, "state: Draft") || !strings.Contains(res.ManifestJSON, `"state": "Draft"`) {
		t.Fatalf("expected Draft manifestYAML and manifestJSON")
	}
	if res.Runbook == nil || res.Runbook.Annotations[annotationFactoryWorkItem] != res.WorkItem {
		t.Fatalf("expected runbook annotated with factory workitem, got %+v", res.Runbook)
	}

	// Case 3: Factory CRD schema lag rejecting "Draft" returns HTTP 200 equivalent {available: false, schemaLag: true, manifestYAML, manifestJSON}.
	clientLag := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), rbObj, pipeObj)
	clientLag.PrependReactor("create", "workitems", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewBadRequest(`WorkItem.factory.providers.railgrid.ai "rb-auto" is invalid: spec.state: Unsupported value: "Draft": supported values: "Active", "Paused"`)
	})
	resLag, err := doAutomateStepWorkItem(ctx, addon.Call{Workspace: clientLag}, "pg-failover", automateStepWorkItemInput{
		StepID:      "promote-standby",
		PipelineRef: "sre-automation",
	})
	if err != nil {
		t.Fatalf("expected graceful schemaLag result, got err: %v", err)
	}
	if resLag.Available || !resLag.SchemaLag || resLag.State != "Draft" {
		t.Fatalf("expected available=false schemaLag=true state=Draft, got %+v", resLag)
	}
	if !strings.Contains(resLag.ManifestYAML, "state: Draft") || !strings.Contains(resLag.ManifestJSON, `"state": "Draft"`) {
		t.Fatalf("expected copyable Draft manifestYAML & manifestJSON on schemaLag")
	}

	// Case 4: Factory unbound (NoMatchError) degrades cleanly to available=false without 500.
	clientAbsent := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), rbObj)
	clientAbsent.PrependReactor("list", "pipelines", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: factoryPipelinesGVR}
	})
	resAbsent, err := doAutomateStepWorkItem(ctx, addon.Call{Workspace: clientAbsent}, "pg-failover", automateStepWorkItemInput{
		StepID: "check-lag",
	})
	if err != nil {
		t.Fatalf("expected graceful unavailable Factory result, got err: %v", err)
	}
	if resAbsent.Available || resAbsent.SchemaLag || resAbsent.ManifestYAML == "" {
		t.Fatalf("unexpected absent Factory result: %+v", resAbsent)
	}
}

func TestVerbsAndToolsRBACEnforced(t *testing.T) {
	// Zero-value addon.Call fails call.Allowed -> 403 on verbs and error on MCP tools.
	for _, v := range verbs(nil) {
		if v.Name != "publish-audit-doc" && v.Name != "automate-step-workitem" {
			continue
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/"+v.Name, strings.NewReader(`{"input":{}}`))
		v.Handle(rec, req, addon.Call{Request: virtualworkspace.Request{Resource: v.Resource, Name: "sample", Verb: v.Name}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("verb %s/%s: expected 403 Forbidden without RBAC, got %d: %s", v.Resource, v.Name, rec.Code, rec.Body.String())
		}
	}

	toolInputs := map[string]string{
		"get_integrations":       `{}`,
		"publish_audit_doc":      `{"execution":"exec-1"}`,
		"automate_step_workitem": `{"runbook":"rb-1"}`,
	}
	for _, tool := range tools(nil) {
		raw, ok := toolInputs[tool.Name]
		if !ok {
			continue
		}
		if _, err := tool.Handle(context.Background(), addon.Call{}, json.RawMessage(raw)); err == nil {
			t.Fatalf("MCP tool %s: expected authorization error on zero-value Call", tool.Name)
		}
	}
}

func TestLoadExecutionDetailGuardsParentRunbookRBAC(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("team-rbac")

	rbObj := testRunbookUnstructured("secret-runbook")
	exObj := testExecutionUnstructured("secret-exec-1", "secret-runbook", types.UID("uid-rbac-1"))
	_, err := runbooks.MaterializeSteps(ctx, ws, "uid-rbac-1", "secret-exec-1", "secret-runbook", []runbooksv1alpha1.RunbookStep{
		{ID: "s1", Title: "Check status", ExpectedMinutes: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), rbObj, exObj)

	// Zero-value reviewer denies checkAllowed(runbooksGVR, "secret-runbook", "get"),
	// so loadExecutionDetail must omit detail.Runbook rather than disclosing it.
	detail, err := loadExecutionDetail(ctx, ws, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "team-rbac"},
		Workspace: client,
	}, "secret-exec-1")
	if err != nil {
		t.Fatalf("loadExecutionDetail failed: %v", err)
	}
	if detail.Runbook != nil {
		t.Fatalf("expected parent Runbook to be omitted when caller lacks get on runbooks, got %+v", detail.Runbook)
	}
	if len(detail.Steps) != 1 {
		t.Fatalf("expected execution steps to still load gracefully, got %d", len(detail.Steps))
	}

	// Verify handleDomainError maps K8s Forbidden / BadRequest / NotFound accurately (never 503).
	for _, tc := range []struct {
		err  error
		want int
	}{
		{apierrors.NewForbidden(runbooksGVR.GroupResource(), "", nil), http.StatusForbidden},
		{apierrors.NewBadRequest("bad query"), http.StatusBadRequest},
		{apierrors.NewNotFound(runbooksGVR.GroupResource(), "missing"), http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		handleDomainError(rec, httptest.NewRequest(http.MethodGet, "/overview", nil), tc.err)
		if rec.Code != tc.want {
			t.Fatalf("handleDomainError(%v) = %d, want %d", tc.err, rec.Code, tc.want)
		}
	}
}


