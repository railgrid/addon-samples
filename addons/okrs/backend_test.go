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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/migrations"
)

func stubAllowed(t *testing.T, allow bool) {
	t.Helper()
	orig := checkAllowed
	checkAllowed = func(context.Context, addon.Call, authorizationv1.ResourceAttributes) (bool, error) {
		return allow, nil
	}
	t.Cleanup(func() { checkAllowed = orig })
}

func newTestScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	_ = okrv1alpha1.AddToScheme(s)
	return s
}

func newDynamicFakeWithGVR(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	gvrs := map[schema.GroupVersionResource]string{
		cyclesGVR:             "CycleList",
		objectivesGVR:         "ObjectiveList",
		keyResultsGVR:         "KeyResultList",
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		plannerBoardsGVR:      "BoardList",
		plannerIssuesGVR:      "IssueList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(newTestScheme(), gvrs, objs...)
}

func findEndpoint(t *testing.T, db *database.DB, name string) addon.Endpoint {
	t.Helper()
	for _, ep := range endpoints(db) {
		if ep.Name == name {
			return ep
		}
	}
	t.Fatalf("endpoint %q not found", name)
	return addon.Endpoint{}
}

func findVerb(t *testing.T, db *database.DB, resource, name string) addon.Verb {
	t.Helper()
	for _, v := range verbs(db) {
		if v.Resource == resource && v.Name == name {
			return v
		}
	}
	t.Fatalf("verb %s/%s not found", resource, name)
	return addon.Verb{}
}

func TestIntegrationsEndpointRBACGated(t *testing.T) {
	db := database.New(database.Options{Migrations: migrations.Files()})
	ep := findEndpoint(t, db, "integrations")
	stubAllowed(t, false)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	call := addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Resource: "integrations"},
		Workspace: newDynamicFakeWithGVR(),
	}
	ep.Handle(rec, req, call)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for denied /integrations, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestProbeIntegrationsConnectedAndAbsent(t *testing.T) {
	// Absent / nil client degrades cleanly.
	absent := probeIntegrations(t.Context(), nil)
	if absent.Worksuite.Available || absent.Planner.Available || absent.Code.Available || absent.Agents.Available {
		t.Fatalf("expected all integrations unavailable with nil client, got %+v", absent)
	}

	// Simulate NoMatchError / Forbidden on every resource.
	errClient := newDynamicFakeWithGVR()
	errClient.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		switch action.GetResource().Group {
		case worksuiteGroup:
			return true, nil, &meta.NoResourceMatchError{PartialResource: action.GetResource()}
		case plannerGroup:
			return true, nil, apierrors.NewForbidden(action.GetResource().GroupResource(), "", nil)
		case codeGroup:
			return true, nil, apierrors.NewNotFound(action.GetResource().GroupResource(), "")
		default:
			return true, nil, apierrors.NewMethodNotSupported(action.GetResource().GroupResource(), "list")
		}
	})
	degraded := probeIntegrations(t.Context(), errClient)
	if degraded.Worksuite.Available || degraded.Planner.Available || degraded.Code.Available || degraded.Agents.Available {
		t.Fatalf("expected graceful unavailable on errors, got %+v", degraded)
	}

	// Connected client with sample resources across all 4 platform add-ons.
	connClient := newDynamicFakeWithGVR(
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": worksuiteGroup + "/" + worksuiteVersion,
			"kind":       "Document",
			"metadata":   map[string]any{"name": "qbr-doc-1"},
			"spec":       map[string]any{"title": "Q4 Readout"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": plannerGroup + "/" + plannerVersion,
			"kind":       "Board",
			"metadata":   map[string]any{"name": "roadmap"},
			"spec":       map[string]any{"displayName": "Engineering Roadmap"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": plannerGroup + "/" + plannerVersion,
			"kind":       "Issue",
			"metadata":   map[string]any{"name": "iss-1"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": codeGroup + "/" + codeVersion,
			"kind":       "Repository",
			"metadata":   map[string]any{"name": "railgrid"},
			"spec":       map[string]any{"fullName": "railgrid/railgrid"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": codeGroup + "/" + codeVersion,
			"kind":       "PullRequest",
			"metadata":   map[string]any{"name": "pr-1"},
			"status":     map[string]any{"state": "open"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": codeGroup + "/" + codeVersion,
			"kind":       "PullRequest",
			"metadata":   map[string]any{"name": "pr-2"},
			"status":     map[string]any{"state": "merged"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": agentsGroup + "/" + agentsVersion,
			"kind":       "Agent",
			"metadata":   map[string]any{"name": "okr-coach"},
			"spec":       map[string]any{"displayName": "OKR Coach"},
		}},
	)
	connected := probeIntegrations(t.Context(), connClient)
	if !connected.Worksuite.Available || connected.Worksuite.Count != 1 {
		t.Fatalf("expected worksuite available count=1, got %+v", connected.Worksuite)
	}
	if !connected.Planner.Available || connected.Planner.Extra["issues"] != 1 {
		t.Fatalf("expected planner available issues=1, got %+v", connected.Planner)
	}
	if !connected.Code.Available || connected.Code.Extra["openPullRequests"] != 1 || connected.Code.Extra["mergedPullRequests"] != 1 {
		t.Fatalf("expected code PR stats 1/1, got %+v", connected.Code)
	}
	if !connected.Agents.Available || connected.Agents.Count != 1 {
		t.Fatalf("expected agents available count=1, got %+v", connected.Agents)
	}
}

func TestWorksuitePublishQBRVerbFallbackAndSuccess(t *testing.T) {
	db := database.New(database.Options{Migrations: migrations.Files()})
	v := findVerb(t, db, "cycles", "publish-qbr-doc")

	cycleObj := &okrv1alpha1.Cycle{
		TypeMeta:   metav1.TypeMeta{APIVersion: okrv1alpha1.GroupName + "/" + okrv1alpha1.Version, Kind: "Cycle"},
		ObjectMeta: metav1.ObjectMeta{Name: "q1-2027"},
		Spec: okrv1alpha1.CycleSpec{
			DisplayName: "Q1 2027",
			StartsAt:    "2027-01-01",
			EndsAt:      "2027-03-31",
			State:       okrv1alpha1.CycleStateActive,
		},
	}
	objObj := &okrv1alpha1.Objective{
		TypeMeta:   metav1.TypeMeta{APIVersion: okrv1alpha1.GroupName + "/" + okrv1alpha1.Version, Kind: "Objective"},
		ObjectMeta: metav1.ObjectMeta{Name: "obj-1"},
		Spec: okrv1alpha1.ObjectiveSpec{
			Title:    "Ship Reliability",
			CycleRef: "q1-2027",
			Level:    okrv1alpha1.ObjectiveLevelCompany,
			State:    okrv1alpha1.ObjectiveStateOnTrack,
		},
	}
	ws := newDynamicFakeWithGVR(cycleObj, objObj)

	// 1. Nil call.Config returns HTTP 200 available: false + previewMarkdown.
	stubAllowed(t, true)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cycles/q1-2027/publish-qbr-doc", bytes.NewBufferString(`{"input":{}}`))
	call := addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Resource: "cycles", Name: "q1-2027"},
		Workspace: ws,
	}
	v.Handle(rec, req, call)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with nil Config fallback, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result WorksuiteDocResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || !strings.Contains(env.Result.PreviewMarkdown, "QBR OKR Readout — Q1 2027") {
		t.Fatalf("unexpected fallback result: %+v", env.Result)
	}

	// 2. Inject verbCaller returning 403 *verbcall.Error -> HTTP 200 available: false.
	orig := callVerb
	t.Cleanup(func() { callVerb = orig })

	callVerb = func(_ context.Context, _ *rest.Config, gvr schema.GroupVersionResource, name, verb string, _, _ any) error {
		if gvr != worksuiteLibrariesGVR || name != "default" || verb != "create-document" {
			t.Fatalf("expected direct virtual documentlibraries/default/create-document call, got %v/%s/%s", gvr, name, verb)
		}
		return &verbcall.Error{Verb: verb, Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"}
	}
	call.Config = &rest.Config{Host: "https://example.invalid"}
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/cycles/q1-2027/publish-qbr-doc", bytes.NewBufferString(`{"input":{}}`))
	v.Handle(rec2, req2, call)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on Worksuite 403 fallback, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var env2 struct {
		Result WorksuiteDocResult `json:"result"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &env2); err != nil {
		t.Fatal(err)
	}
	if env2.Result.Available || env2.Result.Reason != "permission denied in this workspace" {
		t.Fatalf("expected clean permission denied fallback, got %+v", env2.Result)
	}

	// 3. Inject happy-path verbCaller -> HTTP 200 available: true with document ref.
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, name, verb string, input, out any) error {
		if name != "default" || verb != "create-document" {
			t.Fatalf("unexpected target %s/%s", name, verb)
		}
		raw, _ := json.Marshal(map[string]any{
			"document": map[string]any{"name": "okr-qbr-q1-2027", "title": "QBR OKR Readout — Q1 2027", "uid": "doc-uid-1"},
		})
		return json.Unmarshal(raw, out)
	}
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/cycles/q1-2027/publish-qbr-doc", bytes.NewBufferString(`{"input":{}}`))
	v.Handle(rec3, req3, call)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 on Worksuite success, got %d: %s", rec3.Code, rec3.Body.String())
	}
	var env3 struct {
		Result WorksuiteDocResult `json:"result"`
	}
	if err := json.Unmarshal(rec3.Body.Bytes(), &env3); err != nil {
		t.Fatal(err)
	}
	if !env3.Result.Available || env3.Result.Document == nil || env3.Result.Document.Name != "okr-qbr-q1-2027" {
		t.Fatalf("expected successful document ref, got %+v", env3.Result)
	}

	// 4. Denied RBAC returns 403.
	stubAllowed(t, false)
	rec4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodPost, "/cycles/q1-2027/publish-qbr-doc", bytes.NewBufferString(`{"input":{}}`))
	v.Handle(rec4, req4, call)
	if rec4.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when RBAC denied, got %d", rec4.Code)
	}
}

func TestWriteActionErrorMapsProperStatuses(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	cases := []struct {
		name     string
		err      error
		want     int
		wantCode string
	}{
		{"verbcall 422", &verbcall.Error{Verb: "op", Status: 422, Code: "Invalid", Message: "bad"}, 422, "Invalid"},
		{"verbcall invalid status", &verbcall.Error{Verb: "op", Status: 0, Code: "Upstream", Message: "err"}, http.StatusBadGateway, "Upstream"},
		{"verbcall empty code", &verbcall.Error{Verb: "op", Status: 502, Code: "", Message: "err"}, http.StatusBadGateway, "UpstreamError"},
		{"k8s bad request", apierrors.NewBadRequest("bad"), http.StatusBadRequest, "BadInput"},
		{"k8s forbidden", apierrors.NewForbidden(schema.GroupResource{Resource: "objectives"}, "o1", nil), http.StatusForbidden, "Forbidden"},
		{"k8s not found", apierrors.NewNotFound(schema.GroupResource{Resource: "objectives"}, "o1"), http.StatusNotFound, "NotFound"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeActionError(rec, req, tc.err)
			if rec.Code != tc.want {
				t.Fatalf("got HTTP %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
			if rec.Code == http.StatusServiceUnavailable {
				t.Fatalf("must never map caller/upstream error to 503 DatabaseUnavailable")
			}
			if !strings.Contains(rec.Body.String(), `"code":"`+tc.wantCode+`"`) {
				t.Fatalf("expected error code %q in %s", tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestQABackendHardeningFixes(t *testing.T) {
	// 1. safeWorksuiteDocName <= 63 chars and collision-free on same day.
	now := time.Date(2027, 2, 15, 12, 0, 0, 0, time.UTC)
	longName := strings.Repeat("very-long-cycle-name-", 6)
	d1 := safeWorksuiteDocName("okr-qbr", longName, now)
	d2 := safeWorksuiteDocName("okr-qbr", longName, now)
	if len(d1) > 63 || len(d2) > 63 {
		t.Fatalf("doc name exceeded 63 chars: %d / %d (%q)", len(d1), len(d2), d1)
	}
	if d1 == d2 {
		t.Fatalf("expected unique suffix on same-day republish, both got %q", d1)
	}

	// 2. GET /checkins rejects mismatched kr/objective pair with 400 BadInput.
	db := database.New(database.Options{Migrations: migrations.Files()})
	ep := findEndpoint(t, db, "checkins")
	stubAllowed(t, true)
	kr := &okrv1alpha1.KeyResult{
		TypeMeta:   metav1.TypeMeta{APIVersion: okrv1alpha1.GroupName + "/" + okrv1alpha1.Version, Kind: "KeyResult"},
		ObjectMeta: metav1.ObjectMeta{Name: "kr-1"},
		Spec:       okrv1alpha1.KeyResultSpec{Title: "KR", ObjectiveRef: "obj-a", CycleRef: "q1"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/checkins?kr=%20kr-1%20&objective=%20obj-b%20", nil)
	ep.Handle(rec, req, addon.Call{
		Request:   virtualworkspace.Request{Cluster: "ws-1", Resource: "checkins"},
		Workspace: newDynamicFakeWithGVR(kr),
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 BadInput on mismatched kr/objective, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. list_cycles checks objectives & keyresults list RBAC.
	var checked []string
	orig := checkAllowed
	checkAllowed = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		checked = append(checked, attrs.Resource+":"+attrs.Verb)
		return attrs.Resource == "cycles", nil
	}
	t.Cleanup(func() { checkAllowed = orig })
	for _, tl := range tools(db) {
		if tl.Name == "list_cycles" {
			if _, err := tl.Handle(t.Context(), addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}, Workspace: newDynamicFakeWithGVR()}, nil); err == nil {
				t.Fatalf("expected list_cycles to fail when objectives list is denied")
			}
		}
		if tl.Name == "publish_cycle_qbr_doc" {
			if _, err := tl.Handle(t.Context(), addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}}, []byte(`{"cycle":"  "}`)); err == nil || !strings.Contains(err.Error(), "cycle is required") {
				t.Fatalf("expected cycle is required error before RBAC check, got %v", err)
			}
		}
		if tl.Name == "publish_objective_qbr_doc" {
			if _, err := tl.Handle(t.Context(), addon.Call{Request: virtualworkspace.Request{Cluster: "ws-1"}}, []byte(`{"objective":"  "}`)); err == nil || !strings.Contains(err.Error(), "objective is required") {
				t.Fatalf("expected objective is required error before RBAC check, got %v", err)
			}
		}
	}
	if len(checked) < 2 || checked[1] != "objectives:list" {
		t.Fatalf("expected list_cycles to check objectives:list after cycles:list, got %v", checked)
	}
}
