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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/migrations"
	"github.com/railgrid/addon-samples/addons/onboarding/onboarding"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestIntegrationsDegradesGracefully(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = onboardingv1alpha1.AddToScheme(scheme)
	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		infraTemplatesGVR:     "TemplateList",
		infraInstancesGVR:     "InstanceList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		plannerBoardsGVR:      "BoardList",
		plannerIssuesGVR:      "IssueList",
		agentsAgentsGVR:       "AgentList",
	})
	dyn.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		gvr := action.GetResource()
		if gvr.Group == "code.railgrid.ai" {
			return true, nil, apierrors.NewForbidden(gvr.GroupResource(), "", nil)
		}
		return true, nil, apierrors.NewNotFound(gvr.GroupResource(), "")
	})
	call := addon.Call{Workspace: dyn}
	call.Cluster = "ws-degraded"

	out := buildIntegrations(t.Context(), call)
	for _, key := range []string{"infrastructure", "code", "worksuite", "planner", "agents"} {
		entry, ok := out[key].(map[string]any)
		if !ok {
			t.Fatalf("missing integration %q", key)
		}
		if entry["available"] != false {
			t.Fatalf("expected %s available=false, got %v", key, entry["available"])
		}
	}
}

func TestIntegrationsPopulatedCounts(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = onboardingv1alpha1.AddToScheme(scheme)
	tpl := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "infrastructure.railgrid.ai/v1alpha1",
		"kind":       "Template",
		"metadata":   map[string]any{"name": "simple-webapp"},
		"spec":       map[string]any{"displayName": "Simple Webapp"},
	}}
	repo := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "code.railgrid.ai/v1alpha1",
		"kind":       "Repository",
		"metadata":   map[string]any{"name": "railgrid"},
		"spec":       map[string]any{"defaultBranch": "main"},
	}}
	pr := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "code.railgrid.ai/v1alpha1",
		"kind":       "PullRequest",
		"metadata":   map[string]any{"name": "pr-99"},
		"spec":       map[string]any{"title": "Add SSO docs", "repositoryRef": "railgrid"},
		"status":     map[string]any{"phase": "merged", "htmlURL": "https://code.example.dev/railgrid/pull/99"},
	}}
	doc := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "worksuite.railgrid.ai/v1alpha1",
		"kind":       "Document",
		"metadata":   map[string]any{"name": "doc-abc"},
		"spec":       map[string]any{"title": "Engineering Handbook"},
	}}
	agent := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "agents.ai.railgrid.ai/v1alpha1",
		"kind":       "Agent",
		"metadata":   map[string]any{"name": "workspace-assistant"},
		"spec":       map[string]any{"displayName": "Workspace Assistant"},
	}}

	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		infraTemplatesGVR:     "TemplateList",
		infraInstancesGVR:     "InstanceList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		plannerBoardsGVR:      "BoardList",
		plannerIssuesGVR:      "IssueList",
		agentsAgentsGVR:       "AgentList",
	}, tpl, repo, pr, doc, agent)

	call := addon.Call{Workspace: dyn}
	call.Cluster = "ws-pop"
	out := buildIntegrations(t.Context(), call)

	if out["infrastructure"].(map[string]any)["templateCount"] != 1 {
		t.Fatalf("expected 1 infra template, got %v", out["infrastructure"])
	}
	codeMap := out["code"].(map[string]any)
	if codeMap["repositoryCount"] != 1 || codeMap["pullRequestCount"] != 1 {
		t.Fatalf("expected 1 code repo and 1 PR, got %v", codeMap)
	}
	prs := codeMap["pullRequests"].([]map[string]any)
	if prs[0]["state"] != "merged" || prs[0]["url"] != "https://code.example.dev/railgrid/pull/99" {
		t.Fatalf("expected status.phase/status.htmlURL fallback, got %v", prs[0])
	}
	ws := out["worksuite"].(map[string]any)
	if ws["documentCount"] != 1 {
		t.Fatalf("expected 1 worksuite doc, got %v", ws)
	}
	// Virtual default library should be surfaced when 0 DocumentLibrary CRs exist.
	libs := ws["libraries"].([]map[string]any)
	if len(libs) != 1 || libs[0]["name"] != "default" {
		t.Fatalf("expected virtual default library fallback, got %v", libs)
	}
	if out["agents"].(map[string]any)["agentCount"] != 1 {
		t.Fatalf("expected 1 agent, got %v", out["agents"])
	}
}

func TestGenerateWelcomeDocAndProvisionSandbox(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	var calledPath string
	var calledBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calledPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&calledBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"document":{"name":"welcome-maya-123","title":"30-60-90 Day Plan: Maya"}}}`))
	}))
	defer srv.Close()

	plan := &onboardingv1alpha1.OnboardingPlan{
		TypeMeta:   metav1.TypeMeta{APIVersion: onboardingv1alpha1.SchemeGroupVersion.String(), Kind: "OnboardingPlan"},
		ObjectMeta: metav1.ObjectMeta{Name: "eng-plan", UID: types.UID("plan-1")},
		Spec: onboardingv1alpha1.OnboardingPlanSpec{
			DisplayName:  "Engineering Plan",
			Kind:         "employee",
			DurationDays: 90,
			Active:       true,
			Tasks: []onboardingv1alpha1.PlanTask{
				{ID: "first-pr", Title: "Ship first PR", Phase: "week_1", OwnerRole: "New Hire", DayOffset: 7, Required: true},
			},
		},
	}
	tpl := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "infrastructure.railgrid.ai/v1alpha1",
		"kind":       "Template",
		"metadata":   map[string]any{"name": "simple-webapp"},
	}}
	planObj, err := toUnstructured(plan)
	if err != nil {
		t.Fatalf("toUnstructured plan: %v", err)
	}
	scheme := runtime.NewScheme()
	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		plansGVR:              "OnboardingPlanList",
		journeysGVR:           "OnboardingJourneyList",
		infraTemplatesGVR:     "TemplateList",
		infraInstancesGVR:     "InstanceList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
	}, planObj, tpl)
	dyn.PrependReactor("create", "onboardingjourneys", func(action k8stesting.Action) (bool, runtime.Object, error) {
		u := action.(k8stesting.CreateAction).GetObject().(*unstructured.Unstructured)
		if u.GetUID() == "" {
			u.SetUID(types.UID("uid-" + u.GetName()))
		}
		return false, nil, nil
	})
	dyn.PrependReactor("create", "instances", func(action k8stesting.Action) (bool, runtime.Object, error) {
		u := action.(k8stesting.CreateAction).GetObject().(*unstructured.Unstructured)
		if u.GetName() == "" && u.GetGenerateName() != "" {
			u.SetName(u.GetGenerateName() + "ab12")
		}
		return false, nil, nil
	})

	call := addon.Call{
		Workspace: dyn,
		Config:    &rest.Config{Host: srv.URL},
	}
	call.Cluster = "ws-verbs-int"

	if _, _, _, err := executeStartJourney(ctx, db, call, "eng-plan", startJourneyInput{
		Name:        "maya-eng",
		SubjectName: "Maya Patel",
		StartDate:   "2026-04-01",
	}); err != nil {
		t.Fatalf("start journey: %v", err)
	}

	// Generate welcome doc via virtual default Worksuite library.
	docOut, statusCode, code, err := executeGenerateWelcomeDoc(ctx, db, call, "maya-eng", generateWelcomeDocInput{
		CustomNotes: "Welcome to Platform Engineering!",
	})
	if err != nil {
		t.Fatalf("generate-welcome-doc failed (%d %s): %v", statusCode, code, err)
	}
	if docOut["available"] != true || docOut["documentRef"] != "welcome-maya-123" {
		t.Fatalf("unexpected docOut: %v", docOut)
	}
	if !strings.HasSuffix(calledPath, "/documentlibraries/default/create-document") {
		t.Fatalf("expected virtual default library path, got %q", calledPath)
	}
	inputMap := calledBody["input"].(map[string]any)
	if !strings.Contains(inputMap["markdown"].(string), "Ship first PR") {
		t.Fatalf("expected checklist task in markdown, got %v", inputMap["markdown"])
	}

	// Provision sandbox explicitly.
	sbxOut, statusCode, code, err := executeProvisionSandbox(ctx, db, call, "maya-eng", provisionSandboxInput{
		Template: "simple-webapp",
	})
	if err != nil {
		t.Fatalf("provision-sandbox failed (%d %s): %v", statusCode, code, err)
	}
	if sbxOut["available"] != true {
		t.Fatalf("expected sandbox available=true, got %v", sbxOut)
	}
	instRef, _ := sbxOut["instanceRef"].(string)
	if !strings.HasPrefix(instRef, "ob-maya-eng-sbx-") {
		t.Fatalf("expected generateName prefix ob-maya-eng-sbx-, got %q", instRef)
	}

	// Missing template must return 404 NotFound cleanly.
	if _, sc, errCode, err := executeProvisionSandbox(ctx, db, call, "maya-eng", provisionSandboxInput{
		Template: "does-not-exist",
	}); err == nil || sc != http.StatusNotFound || errCode != "NotFound" {
		t.Fatalf("expected 404 NotFound for missing template, got %d %s %v", sc, errCode, err)
	}

	// Unbound Worksuite returns available:false with previewMarkdown.
	unboundCall := call
	unboundCall.Config = nil
	previewOut, _, _, err := executeGenerateWelcomeDoc(ctx, db, unboundCall, "maya-eng", generateWelcomeDocInput{})
	if err != nil {
		t.Fatalf("unbound generate-welcome-doc returned err: %v", err)
	}
	if previewOut["available"] != false || !strings.Contains(previewOut["previewMarkdown"].(string), "Maya Patel") {
		t.Fatalf("expected graceful previewMarkdown, got %v", previewOut)
	}

	// Check overview includes health, cohortBreakdown, and phaseBreakdown.
	ov, err := buildOverview(ctx, db, call, time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("buildOverview: %v", err)
	}
	if _, ok := ov["phaseBreakdown"].([]overviewPhaseSummary); !ok {
		t.Fatalf("expected phaseBreakdown in overview")
	}
	if cohorts, ok := ov["cohortBreakdown"].([]cohortSummary); !ok || len(cohorts) != 1 {
		t.Fatalf("expected 1 cohort in overview, got %v", ov["cohortBreakdown"])
	}
}

func TestJourneyHealthRules(t *testing.T) {
	if h := onboarding.JourneyHealth(onboarding.JourneyMetrics{}, "paused"); h != "blocked" {
		t.Fatalf("expected paused=blocked, got %q", h)
	}
	if h := onboarding.JourneyHealth(onboarding.JourneyMetrics{RequiredOverdue: 1, OverdueTasks: 1}, "active"); h != "blocked" {
		t.Fatalf("expected required overdue=blocked, got %q", h)
	}
	if h := onboarding.JourneyHealth(onboarding.JourneyMetrics{OverdueTasks: 2}, "active"); h != "blocked" {
		t.Fatalf("expected 2 overdue=blocked, got %q", h)
	}
	if h := onboarding.JourneyHealth(onboarding.JourneyMetrics{OverdueTasks: 1}, "active"); h != "at_risk" {
		t.Fatalf("expected 1 optional overdue=at_risk, got %q", h)
	}
	if h := onboarding.JourneyHealth(onboarding.JourneyMetrics{DueWithin7Days: 3, ProgressBps: 2000}, "active"); h != "at_risk" {
		t.Fatalf("expected heavy upcoming load=at_risk, got %q", h)
	}
	if h := onboarding.JourneyHealth(onboarding.JourneyMetrics{ProgressBps: 8000}, "active"); h != "on_track" {
		t.Fatalf("expected healthy=on_track, got %q", h)
	}
}
