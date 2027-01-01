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
	"io"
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
	k8stesting "k8s.io/client-go/testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/helpdesk/migrations"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatalf("add helpdesk scheme: %v", err)
	}
	return s
}

func testGVRToListKind() map[schema.GroupVersionResource]string {
	return map[schema.GroupVersionResource]string{
		ticketsGVR:            "TicketList",
		queuesGVR:             "SupportQueueList",
		macrosGVR:             "ReplyMacroList",
		factoryPipelinesGVR:   "PipelineList",
		factoryWorkItemsGVR:   "WorkItemList",
		plannerBoardsGVR:      "BoardList",
		plannerIssuesGVR:      "IssueList",
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
	}
}

func TestDefinitionOptionalUsesAndSkills(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	if def.Skills == nil {
		t.Fatal("expected embedded Skills FS to be configured")
	}
	if _, err := def.Skills.Open("support-triage/SKILL.md"); err != nil {
		t.Fatalf("support-triage/SKILL.md missing from embedded Skills: %v", err)
	}
	if len(def.Spec.Requires) != 5 {
		t.Fatalf("expected 5 optional requirements, got %d", len(def.Spec.Requires))
	}
	seen := map[string]bool{}
	for _, req := range def.Spec.Requires {
		if !req.Optional {
			t.Errorf("requirement %q must have Optional: true", req.Name)
		}
		seen[req.Name] = true
	}
	for _, want := range []string{"factory", "planner", "worksuite", "code", "agents"} {
		if !seen[want] {
			t.Errorf("missing optional requirement %q", want)
		}
	}
	if len(def.Uses) != 5 {
		t.Fatalf("expected 5 Uses entries, got %d", len(def.Uses))
	}
	if _, err := def.Generate(); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}
}

func TestGatherIntegrationsGracefulWhenUnavailable(t *testing.T) {
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind())
	client.PrependReactor("list", "pipelines", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: factoryPipelinesGVR}
	})
	client.PrependReactor("list", "boards", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(plannerBoardsGVR.GroupResource(), "", nil)
	})
	client.PrependReactor("list", "issues", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(plannerIssuesGVR.GroupResource(), "", nil)
	})
	client.PrependReactor("list", "documents", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(worksuiteDocumentsGVR.GroupResource(), "")
	})
	client.PrependReactor("list", "documentlibraries", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(worksuiteLibrariesGVR.GroupResource(), "")
	})
	client.PrependReactor("list", "repositories", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(codeRepositoriesGVR.GroupResource(), "")
	})
	client.PrependReactor("list", "pullrequests", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(codePullRequestsGVR.GroupResource(), "")
	})
	client.PrependReactor("list", "agents", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &meta.NoResourceMatchError{PartialResource: agentsAgentsGVR}
	})

	call := addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-test"},
		Workspace: client,
	}
	res := gatherIntegrations(context.Background(), call)
	if res.Factory.Available || res.Planner.Available || res.Worksuite.Available || res.Code.Available || res.Agents.Available {
		t.Fatalf("expected all integrations unavailable, got %+v", res)
	}
	if res.Factory.Reason == "" || res.Planner.Reason == "" || res.Worksuite.Reason == "" {
		t.Fatalf("expected reasons for unavailable integrations, got %+v", res)
	}
}

func TestGatherIntegrationsLiveAndVirtualWorksuiteDefault(t *testing.T) {
	pipeline := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "Pipeline",
			"metadata":   map[string]any{"name": "railgrid-e7uwh0"},
			"spec":       map[string]any{"displayName": "Railgrid Main", "repositoryRef": "addon-helpdesk"},
			"status":     map[string]any{"ready": true},
		},
	}
	issue := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "planner.providers.railgrid.ai/v1alpha1",
			"kind":       "Issue",
			"metadata":   map[string]any{"name": "iss-eng-42"},
			"spec": map[string]any{
				"board":          "eng-board",
				"title":          "Fix OIDC redirect loop",
				"statusCategory": "inProgress",
				"source":         map[string]any{"kind": "linear", "id": "42", "key": "ENG-42", "url": "https://linear.app/issue/ENG-42"},
			},
		},
	}
	repo := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1",
			"kind":       "Repository",
			"metadata":   map[string]any{"name": "addon-helpdesk"},
			"spec":       map[string]any{"name": "addon-helpdesk", "owner": "railgrid/addon-samples", "defaultBranch": "main"},
		},
	}
	agent := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "agents.ai.railgrid.ai/v1alpha1",
			"kind":       "Agent",
			"metadata":   map[string]any{"name": "workspace-assistant"},
			"spec":       map[string]any{"displayName": "Workspace Assistant"},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/list-documents" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"items":[{"name":"doc-1","title":"SSO Runbook"}]}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), pipeline, issue, repo, agent)
	res := gatherIntegrations(context.Background(), addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-live"},
		Workspace: client,
		Config:    &rest.Config{Host: srv.URL},
	})
	if !res.Factory.Available || res.Factory.PipelineCount != 1 || res.Factory.Pipelines[0].Name != "railgrid-e7uwh0" {
		t.Fatalf("unexpected factory status: %+v", res.Factory)
	}
	if !res.Planner.Available || res.Planner.IssueCount != 1 || res.Planner.Issues[0].Key != "ENG-42" {
		t.Fatalf("unexpected planner status: %+v", res.Planner)
	}
	if !res.Worksuite.Available || res.Worksuite.DocumentCount != 1 || res.Worksuite.Documents[0].Name != "doc-1" {
		t.Fatalf("expected virtual default library fallback to discover doc-1, got %+v", res.Worksuite)
	}
	if !res.Code.Available || res.Code.RepositoryCount != 1 {
		t.Fatalf("unexpected code status: %+v", res.Code)
	}
	if !res.Agents.Available || res.Agents.AgentCount != 1 {
		t.Fatalf("unexpected agents status: %+v", res.Agents)
	}
}

func TestPerformEscalateFactoryForcesDraftState(t *testing.T) {
	tkt := &v1alpha1.Ticket{
		ObjectMeta: metav1.ObjectMeta{Name: "tkt-oidc", UID: "uid-1"},
		Spec: v1alpha1.TicketSpec{
			QueueRef:       "platform-support",
			Subject:        "OIDC redirect loop",
			Description:    "302 loop on /auth/callback",
			RequesterEmail: "claire@northstar.dev",
			RequesterName:  "Claire Vance",
			Priority:       v1alpha1.TicketPriorityUrgent,
			Status:         v1alpha1.TicketStatusOpen,
		},
	}
	pipeline := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "Pipeline",
			"metadata":   map[string]any{"name": "railgrid-e7uwh0"},
		},
	}
	uTkt, err := toUnstructured(tkt, "Ticket")
	if err != nil {
		t.Fatalf("toUnstructured: %v", err)
	}

	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), uTkt, pipeline)
	res, err := performEscalateFactory(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: client,
	}, "tkt-oidc", escalateFactoryRequest{
		PipelineRef:       "railgrid-e7uwh0",
		ReproductionSteps: "1. Rotate secret\n2. Log in via Okta",
	})
	if err != nil {
		t.Fatalf("performEscalateFactory: %v", err)
	}
	if res.State != "Draft" {
		t.Fatalf("res.State = %q, want Draft", res.State)
	}
	created, err := client.Resource(factoryWorkItemsGVR).Get(context.Background(), res.WorkItem, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get created WorkItem: %v", err)
	}
	if got := nestedString(created, "spec", "state"); got != "Draft" {
		t.Fatalf("WorkItem spec.state = %q, want Draft", got)
	}
	if desc := nestedString(created, "spec", "description"); !strings.Contains(desc, "claire@northstar.dev") || !strings.Contains(desc, "Rotate secret") {
		t.Fatalf("WorkItem description missing context: %s", desc)
	}
	if res.Ticket.FactoryWorkItem != res.WorkItem || res.Ticket.FactoryPipeline != "railgrid-e7uwh0" {
		t.Fatalf("ticket annotations not projected onto InboxItem: %+v", res.Ticket)
	}
}

func TestPerformPublishKBDocUsesVirtualDefaultLibrary(t *testing.T) {
	tkt := &v1alpha1.Ticket{
		ObjectMeta: metav1.ObjectMeta{Name: "tkt-oidc", UID: "uid-1"},
		Spec: v1alpha1.TicketSpec{
			QueueRef:       "platform-support",
			Subject:        "OIDC redirect loop",
			Description:    "302 loop on /auth/callback",
			RequesterEmail: "claire@northstar.dev",
			Priority:       v1alpha1.TicketPriorityUrgent,
			Status:         v1alpha1.TicketStatusResolved,
		},
	}
	uTkt, _ := toUnstructured(tkt, "Ticket")
	var gotPath string
	var gotInput map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		var env struct {
			Input map[string]any `json:"input"`
		}
		_ = json.Unmarshal(body, &env)
		gotInput = env.Input
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"document":{"name":"kb-tkt-oidc-abc123","title":"KB: OIDC redirect loop"}}}`))
	}))
	defer srv.Close()

	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), uTkt)
	res, err := performPublishKBDoc(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: client,
		Config:    &rest.Config{Host: srv.URL},
	}, "tkt-oidc", publishKBDocRequest{
		RootCause:  "PKCE verifier cookie SameSite mismatch",
		Resolution: "Set SameSite=None; Secure on callback cookie",
	})
	if err != nil {
		t.Fatalf("performPublishKBDoc: %v", err)
	}
	if gotPath != "/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document" {
		t.Fatalf("unexpected verbcall path: %s", gotPath)
	}
	if md, _ := gotInput["markdown"].(string); !strings.Contains(md, "PKCE verifier cookie") {
		t.Fatalf("markdown missing root cause: %s", md)
	}
	if res.Document != "kb-tkt-oidc-abc123" || res.Library != "default" || !res.Available || res.Ticket.WorksuiteDoc != "kb-tkt-oidc-abc123" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestPerformPublishKBDocUnavailableReturnsPreview(t *testing.T) {
	tkt := &v1alpha1.Ticket{
		ObjectMeta: metav1.ObjectMeta{Name: "tkt-oidc", UID: "uid-1"},
		Spec: v1alpha1.TicketSpec{
			QueueRef:       "platform-support",
			Subject:        "OIDC redirect loop",
			Description:    "302 loop on /auth/callback",
			RequesterEmail: "claire@northstar.dev",
			Priority:       v1alpha1.TicketPriorityUrgent,
			Status:         v1alpha1.TicketStatusResolved,
		},
	}
	uTkt, _ := toUnstructured(tkt, "Ticket")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"kind":"Status","code":403}`, http.StatusForbidden)
	}))
	defer srv.Close()

	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), uTkt)
	res, err := performPublishKBDoc(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: client,
		Config:    &rest.Config{Host: srv.URL},
	}, "tkt-oidc", publishKBDocRequest{
		RootCause:  "Cookie SameSite mismatch",
		Resolution: "Set SameSite=None; Secure",
	})
	if err != nil {
		t.Fatalf("expected graceful available=false result, got error: %v", err)
	}
	if res.Available || res.Reason == "" || !strings.Contains(res.PreviewMarkdown, "Cookie SameSite mismatch") {
		t.Fatalf("unexpected fallback result: %+v", res)
	}
}

func TestPerformEscalateFactoryDraftSchemaRejection(t *testing.T) {
	tkt := &v1alpha1.Ticket{
		ObjectMeta: metav1.ObjectMeta{Name: "tkt-oidc", UID: "uid-1"},
		Spec: v1alpha1.TicketSpec{
			QueueRef:       "platform-support",
			Subject:        "OIDC redirect loop",
			RequesterEmail: "claire@northstar.dev",
		},
	}
	uTkt, _ := toUnstructured(tkt, "Ticket")
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), uTkt)
	client.PrependReactor("create", "workitems", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewBadRequest(`WorkItem.factory.providers.railgrid.ai is invalid: spec.state: Unsupported value: "Draft": supported values: "Active", "Cancelled"`)
	})

	_, err := performEscalateFactory(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: client,
	}, "tkt-oidc", escalateFactoryRequest{PipelineRef: "railgrid-e7uwh0"})
	if err == nil {
		t.Fatal("expected error on Factory CRD Draft rejection")
	}
	rec := httptest.NewRecorder()
	writeCallError(rec, err)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "FactoryDraftSchemaUnsupported") {
		t.Fatalf("expected 400 FactoryDraftSchemaUnsupported, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPerformLinkPlannerHandlesAbsentBoardGracefully(t *testing.T) {
	tkt := &v1alpha1.Ticket{
		ObjectMeta: metav1.ObjectMeta{Name: "tkt-oidc", UID: "uid-1"},
		Spec: v1alpha1.TicketSpec{
			QueueRef:       "platform-support",
			Subject:        "OIDC redirect loop",
			RequesterEmail: "claire@northstar.dev",
		},
	}
	uTkt, _ := toUnstructured(tkt, "Ticket")
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), uTkt)
	res, err := performLinkPlanner(context.Background(), nil, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: client,
	}, "tkt-oidc", linkPlannerRequest{
		Issue:      "ENG-42",
		AddComment: true,
	})
	if err != nil {
		t.Fatalf("performLinkPlanner: %v", err)
	}
	if res.CommentPosted {
		t.Fatal("expected CommentPosted=false when no board configured")
	}
	if res.Ticket.PlannerIssue != "ENG-42" || res.CommentNote == "" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestResolveMessagesTicketUIDRejectsMismatch(t *testing.T) {
	tktA := &v1alpha1.Ticket{
		ObjectMeta: metav1.ObjectMeta{Name: "ticket-a", UID: "uid-a"},
		Spec: v1alpha1.TicketSpec{
			QueueRef:       "platform-support",
			Subject:        "Ticket A",
			RequesterEmail: "a@example.com",
		},
	}
	uA, err := toUnstructured(tktA, "Ticket")
	if err != nil {
		t.Fatalf("toUnstructured: %v", err)
	}
	client := fake.NewSimpleDynamicClientWithCustomListKinds(testScheme(t), testGVRToListKind(), uA)
	call := addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1"},
		Workspace: client,
	}

	// Matching ticketName alone resolves to canonical UID.
	got, err := resolveMessagesTicketUID(context.Background(), call, "ticket-a", "")
	if err != nil || got != "uid-a" {
		t.Fatalf("expected uid-a, got %q err=%v", got, err)
	}
	// Matching ticketName + matching UID succeeds.
	got, err = resolveMessagesTicketUID(context.Background(), call, "ticket-a", "uid-a")
	if err != nil || got != "uid-a" {
		t.Fatalf("expected uid-a on matching UID, got %q err=%v", got, err)
	}
	// Mismatched ticketName + another ticket's UID MUST fail with 400 TicketUIDMismatch.
	if _, err = resolveMessagesTicketUID(context.Background(), call, "ticket-a", "uid-b"); err == nil {
		t.Fatal("expected error for mismatched ticketUID, got nil")
	} else {
		rec := httptest.NewRecorder()
		writeCallError(rec, err)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "TicketUIDMismatch") {
			t.Fatalf("expected 400 TicketUIDMismatch, got %d: %s", rec.Code, rec.Body.String())
		}
	}
}
