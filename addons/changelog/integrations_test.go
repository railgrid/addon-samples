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
	"k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	changelogv1alpha1 "github.com/railgrid/addon-samples/addons/changelog/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/changelog/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func allowAll(t *testing.T) {
	t.Helper()
	prev := checkResourceAccess
	checkResourceAccess = func(context.Context, addon.Call, authorizationv1.ResourceAttributes) (bool, error) {
		return true, nil
	}
	t.Cleanup(func() { checkResourceAccess = prev })
}

func denyAll(t *testing.T) {
	t.Helper()
	prev := checkResourceAccess
	checkResourceAccess = func(context.Context, addon.Call, authorizationv1.ResourceAttributes) (bool, error) {
		return false, nil
	}
	t.Cleanup(func() { checkResourceAccess = prev })
}

func newFakeWorkspace(objs ...runtime.Object) *fake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	_ = changelogv1alpha1.AddToScheme(scheme)
	listKinds := map[schema.GroupVersionResource]string{
		releaseNotesGVR: "ReleaseNoteList",
		productAreasGVR: "ProductAreaList",
		codeReposGVR:    "RepositoryList",
		codePRsGVR:      "PullRequestList",
		factoryPipesGVR: "PipelineList",
		factoryItemsGVR: "WorkItemList",
		worksuiteDocsGV: "DocumentList",
		worksuiteLibsGV: "DocumentLibraryList",
		agentsGVR:       "AgentList",
		agentRunsGVR:    "RunList",
	}
	return fake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds, objs...)
}

func findEndpoint(t *testing.T, def addon.Addon, name string) addon.Endpoint {
	t.Helper()
	for _, ep := range def.Endpoints {
		if ep.Name == name {
			return ep
		}
	}
	t.Fatalf("endpoint %q not found", name)
	return addon.Endpoint{}
}

func findVerb(t *testing.T, def addon.Addon, resource, name string) addon.Verb {
	t.Helper()
	for _, v := range def.Verbs {
		if v.Resource == resource && v.Name == name {
			return v
		}
	}
	t.Fatalf("verb %s/%s not found", resource, name)
	return addon.Verb{}
}

func findTool(t *testing.T, def addon.Addon, name string) addon.Tool {
	t.Helper()
	for _, tl := range def.Tools {
		if tl.Name == name {
			return tl
		}
	}
	t.Fatalf("tool %q not found", name)
	return addon.Tool{}
}

func TestEmbeddedSkillManifest(t *testing.T) {
	data, err := fs.ReadFile(skills(), "release-comms/SKILL.md")
	if err != nil {
		t.Fatalf("reading embedded skill: %v", err)
	}
	content := string(data)
	for _, want := range []string{"name: release-comms", "changelog", "releases", "product", "comms", "publish_announcement_doc", "draft_release_from_prs"} {
		if !strings.Contains(content, want) {
			t.Errorf("embedded SKILL.md missing %q", want)
		}
	}
}

func TestOptionalUsesMatchRequires(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	reqMap := map[string]bool{}
	for _, req := range def.Spec.Requires {
		reqMap[req.Name] = req.Optional
	}
	for _, u := range def.Uses {
		opt, ok := reqMap[u.Addon]
		if !ok {
			t.Fatalf("Uses entry %q missing from Spec.Requires", u.Addon)
		}
		if !opt {
			t.Fatalf("Spec.Requires entry %q must have Optional: true", u.Addon)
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
		{"not found", apierrors.NewNotFound(codePRsGVR.GroupResource(), "pr-1"), true},
		{"forbidden", apierrors.NewForbidden(codePRsGVR.GroupResource(), "pr-1", errors.New("denied")), true},
		{"unauthorized", apierrors.NewUnauthorized("no token"), true},
		{"method unsupported", apierrors.NewMethodNotSupported(codePRsGVR.GroupResource(), "list"), true},
		{"no match", &meta.NoResourceMatchError{PartialResource: codePRsGVR}, true},
		{"verbcall 403", &verbcall.Error{Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"}, true},
		{"verbcall 404", &verbcall.Error{Status: http.StatusNotFound, Code: "NotFound", Message: "missing"}, true},
		{"verbcall 405", &verbcall.Error{Status: http.StatusMethodNotAllowed, Code: "MethodNotAllowed", Message: "nope"}, true},
		{"verbcall 500", &verbcall.Error{Status: http.StatusInternalServerError, Code: "Internal", Message: "boom"}, false},
		{"generic db err", errors.New("connection refused"), false},
	}
	for _, tc := range cases {
		if got := isOptionalAPIUnavailable(tc.err); got != tc.want {
			t.Errorf("%s: isOptionalAPIUnavailable = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func makeTestCall(cluster, name string, ws *fake.FakeDynamicClient, cfg *rest.Config) addon.Call {
	var c addon.Call
	c.Cluster = cluster
	c.Name = name
	if ws != nil {
		c.Workspace = ws
	}
	c.Config = cfg
	return c
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	def := definition(nil)
	ep := findEndpoint(t, def, "integrations")

	// Denied caller receives 403.
	denyAll(t)
	rec := httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), makeTestCall("ws", "", nil, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied caller got %d, want 403", rec.Code)
	}

	// Nil workspace degrades cleanly to HTTP 200 with all available: false.
	allowAll(t)
	rec = httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), makeTestCall("ws", "", nil, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("nil workspace got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result IntegrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"code", "factory", "worksuite", "agents"} {
		st, ok := env.Result.Integrations[name]
		if !ok || st.Available {
			t.Fatalf("expected %s to be present and available:false, got %+v", name, st)
		}
	}

	// Connected code + forbidden worksuite degrades partially.
	client := newFakeWorkspace()
	_ = client.Tracker().Create(codeReposGVR, &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1",
			"kind":       "Repository",
			"metadata":   map[string]any{"name": "acme-app"},
			"spec":       map[string]any{"owner": "acme", "name": "app", "defaultBranch": "main"},
		},
	}, "")
	_ = client.Tracker().Create(codePRsGVR, &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1",
			"kind":       "PullRequest",
			"metadata":   map[string]any{"name": "pr-42"},
			"spec":       map[string]any{"title": "feat: add RSS syndication", "repositoryRef": "acme-app", "branch": "feat/rss"},
			"status":     map[string]any{"phase": "merged", "number": int64(42)},
		},
	}, "")
	client.PrependReactor("list", "documents", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(worksuiteDocsGV.GroupResource(), "", errors.New("forbidden"))
	})

	rec = httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), makeTestCall("ws", "", client, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("mixed integrations got %d, want 200", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Result.Integrations["code"].Available || env.Result.Integrations["code"].Count != 1 || env.Result.Integrations["code"].SecondaryCount != 1 {
		t.Fatalf("unexpected code status: %+v", env.Result.Integrations["code"])
	}
	if env.Result.Integrations["worksuite"].Available {
		t.Fatalf("expected forbidden worksuite to degrade to available:false")
	}
}

func TestPublishAnnouncementDocVerbAndFallback(t *testing.T) {
	def := definition(nil)
	verb := findVerb(t, def, releaseNotesGVR.Resource, "publish-announcement-doc")

	rn := &changelogv1alpha1.ReleaseNote{
		TypeMeta:   metav1.TypeMeta{APIVersion: changelogv1alpha1.SchemeGroupVersion.String(), Kind: "ReleaseNote"},
		ObjectMeta: metav1.ObjectMeta{Name: "v2-7-0-launch", UID: "uid-270"},
		Spec: changelogv1alpha1.ReleaseNoteSpec{
			Title:        "Code PR Automation",
			Summary:      "Turn merged pull requests into polished release notes.",
			BodyMarkdown: "### Highlights\n- One-click PR picker.",
			Version:      "v2.7.0",
			Category:     changelogv1alpha1.CategoryNew,
			State:        changelogv1alpha1.StatePublished,
			Audience:     changelogv1alpha1.AudiencePublic,
		},
	}
	client := newFakeWorkspace(rn)
	var preGetLib bool
	client.PrependReactor("get", "documentlibraries", func(k8stesting.Action) (bool, runtime.Object, error) {
		preGetLib = true
		return true, nil, apierrors.NewNotFound(worksuiteLibsGV.GroupResource(), "default")
	})

	// Denied caller gets 403.
	denyAll(t)
	rec := httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), makeTestCall("ws", "v2-7-0-launch", client, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied got %d, want 403", rec.Code)
	}

	// Nil call.Config returns HTTP 200 fallback with previewMarkdown.
	allowAll(t)
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), makeTestCall("ws", "v2-7-0-launch", client, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("nil config got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result AnnouncementDocResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Result.Available || env.Result.Created || !strings.Contains(env.Result.PreviewMarkdown, "Code PR Automation") {
		t.Fatalf("unexpected fallback result: %+v", env.Result)
	}

	// Successful Worksuite verb call hits documentlibraries/default/create-document directly.
	prevCall := callVerb
	t.Cleanup(func() { callVerb = prevCall })
	var calledLib, calledVerb string
	callVerb = func(_ context.Context, _ *rest.Config, gvr schema.GroupVersionResource, name, verbName string, input, out any) error {
		if gvr != worksuiteLibsGV {
			t.Fatalf("unexpected GVR: %v", gvr)
		}
		calledLib = name
		calledVerb = verbName
		raw, _ := json.Marshal(map[string]any{
			"document": map[string]any{"name": "launch-v2-7-0-abcd", "title": "Launch Announcement: v2.7.0 — Code PR Automation", "uid": "doc-1"},
		})
		return json.Unmarshal(raw, out)
	}

	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{"notes":"Notify beta list"}}`)), makeTestCall("ws", "v2-7-0-launch", client, &rest.Config{Host: "https://example.invalid"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("success got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if preGetLib {
		t.Fatal("must NEVER pre-GET documentlibraries/default")
	}
	if calledLib != "default" || calledVerb != "create-document" {
		t.Fatalf("called %s/%s, want default/create-document", calledLib, calledVerb)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Result.Available || !env.Result.Created || env.Result.Document == nil || env.Result.Document.Name != "launch-v2-7-0-abcd" {
		t.Fatalf("unexpected success result: %+v", env.Result)
	}

	// Non-unavailable verbcall.Error (500) maps to 502 BadGateway, never 503.
	callVerb = func(context.Context, *rest.Config, schema.GroupVersionResource, string, string, any, any) error {
		return &verbcall.Error{Status: http.StatusInternalServerError, Code: "Internal", Message: "upstream boom"}
	}
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), makeTestCall("ws", "v2-7-0-launch", client, &rest.Config{Host: "https://example.invalid"}))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("upstream 500 got %d, want 502: %s", rec.Code, rec.Body.String())
	}

	// Worksuite 403 verbcall.Error degrades cleanly to HTTP 200 fallback.
	callVerb = func(context.Context, *rest.Config, schema.GroupVersionResource, string, string, any, any) error {
		return &verbcall.Error{Status: http.StatusForbidden, Code: "Forbidden", Message: "not allowed"}
	}
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), makeTestCall("ws", "v2-7-0-launch", client, &rest.Config{Host: "https://example.invalid"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("worksuite 403 got %d, want 200 fallback", rec.Code)
	}
}

func TestDraftReleaseFromPRsAndTools(t *testing.T) {
	allowAll(t)
	prs := []PullRequestDraftItem{
		{Name: "pr-1", Title: "feat: live adoption charts", RepositoryRef: "web-app", Number: "101"},
		{Name: "pr-2", Title: "fix: CSV quoting edge case", RepositoryRef: "web-app", Number: "102"},
		{Name: "pr-3", Title: "security: enforce RLS WITH CHECK", RepositoryRef: "api-srv", Number: "204"},
	}
	rn, md, err := buildReleaseDraftFromPRs(prs, DraftFromPRsInput{Version: "v2.8.0", ProductAreaRef: "core"}, "maya")
	if err != nil {
		t.Fatalf("buildReleaseDraftFromPRs failed: %v", err)
	}
	if rn.Spec.Category != changelogv1alpha1.CategorySecurity {
		t.Fatalf("expected highest category security, got %s", rn.Spec.Category)
	}
	if rn.Spec.State != changelogv1alpha1.StateDraft {
		t.Fatalf("expected draft state, got %s", rn.Spec.State)
	}
	for _, want := range []string{"#### New Features", "#### Fixes", "#### Security", "(#101)", "(#204)"} {
		if !strings.Contains(md, want) {
			t.Errorf("generated markdown missing %q:\n%s", want, md)
		}
	}

	// Test MCP tools end-to-end against fake workspace.
	client := newFakeWorkspace()
	_ = client.Tracker().Create(codePRsGVR, &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "code.railgrid.ai/v1alpha1",
			"kind":       "PullRequest",
			"metadata":   map[string]any{"name": "pr-7"},
			"spec":       map[string]any{"title": "feat: webhook retries", "repositoryRef": "api-srv"},
			"status":     map[string]any{"phase": "merged", "number": int64(7)},
		},
	}, "")
	def := definition(nil)
	call := makeTestCall("ws", "", client, nil)

	listTool := findTool(t, def, "list_workspace_prs")
	rawOut, err := listTool.Handle(t.Context(), call, json.RawMessage(`{"state":"merged"}`))
	if err != nil {
		t.Fatalf("list_workspace_prs failed: %v", err)
	}
	outMap := rawOut.(map[string]any)
	if outMap["available"] != true || outMap["total"] != 1 {
		t.Fatalf("unexpected list_workspace_prs output: %+v", outMap)
	}

	draftTool := findTool(t, def, "draft_release_from_prs")
	createdOut, err := draftTool.Handle(t.Context(), call, json.RawMessage(`{"prNames":["pr-7"],"version":"v2.9.0"}`))
	if err != nil {
		t.Fatalf("draft_release_from_prs failed: %v", err)
	}
	if createdOut.(map[string]any)["created"] != true {
		t.Fatalf("expected created:true, got %+v", createdOut)
	}
}

func TestWriteActionErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"verbcall 400", &verbcall.Error{Status: 400, Message: "bad"}, 400},
		{"verbcall 404", &verbcall.Error{Status: 404, Message: "missing"}, 404},
		{"verbcall 403", &verbcall.Error{Status: 403, Message: "no"}, 403},
		{"verbcall 500", &verbcall.Error{Status: 500, Message: "boom"}, 502},
		{"k8s bad request", apierrors.NewBadRequest("bad query"), 400},
		{"k8s not found", apierrors.NewNotFound(releaseNotesGVR.GroupResource(), "x"), 404},
		{"k8s conflict", apierrors.NewConflict(releaseNotesGVR.GroupResource(), "x", errors.New("stale")), 409},
		{"generic db error", errors.New("pq: password authentication failed for user secret"), http.StatusServiceUnavailable},
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		writeActionError(rec, req, tc.err)
		if rec.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, rec.Code, tc.want)
		}
		if tc.name == "generic db error" && strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("generic db error leaked raw SQL text: %s", rec.Body.String())
		}
	}
}

func TestConfusedDeputyExternalRBACDenied(t *testing.T) {
	prevAccess := checkResourceAccess
	t.Cleanup(func() { checkResourceAccess = prevAccess })

	// Allow only changelog.samples.railgrid.ai; deny all optional platform add-ons.
	checkResourceAccess = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		return attrs.Group == changelogv1alpha1.GroupName, nil
	}

	rn := &changelogv1alpha1.ReleaseNote{
		TypeMeta:   metav1.TypeMeta{APIVersion: changelogv1alpha1.SchemeGroupVersion.String(), Kind: "ReleaseNote"},
		ObjectMeta: metav1.ObjectMeta{Name: "v2-7-0-launch", UID: "uid-270"},
		Spec: changelogv1alpha1.ReleaseNoteSpec{
			Title: "Code PR Automation",
			State: changelogv1alpha1.StatePublished,
		},
	}
	client := newFakeWorkspace(rn)
	var codeListed bool
	client.PrependReactor("list", "repositories", func(k8stesting.Action) (bool, runtime.Object, error) {
		codeListed = true
		return true, nil, nil
	})
	client.PrependReactor("list", "pullrequests", func(k8stesting.Action) (bool, runtime.Object, error) {
		codeListed = true
		return true, nil, nil
	})

	def := definition(nil)
	call := makeTestCall("ws", "v2-7-0-launch", client, &rest.Config{Host: "https://example.invalid"})

	// 1. GET /integrations degrades every external platform add-on without listing upstream.
	ep := findEndpoint(t, def, "integrations")
	rec := httptest.NewRecorder()
	ep.Handle(rec, httptest.NewRequest(http.MethodGet, "/integrations", nil), call)
	if rec.Code != http.StatusOK {
		t.Fatalf("integrations got %d, want 200", rec.Code)
	}
	if codeListed {
		t.Fatal("confused-deputy read: listed code repos/PRs despite caller lacking permission")
	}
	var env struct {
		Result IntegrationsResponse `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"code", "factory", "worksuite", "agents"} {
		st := env.Result.Integrations[name]
		if st.Available {
			t.Errorf("expected %s to degrade to available:false when caller lacks RBAC", name)
		}
	}

	// 2. list_workspace_prs degrades to available:false without touching client.
	listTool := findTool(t, def, "list_workspace_prs")
	rawOut, err := listTool.Handle(t.Context(), call, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("list_workspace_prs returned error instead of graceful degradation: %v", err)
	}
	if rawOut.(map[string]any)["available"] != false || codeListed {
		t.Fatalf("expected available:false and zero upstream calls, got %+v (codeListed=%v)", rawOut, codeListed)
	}

	// 3. publish-announcement-doc degrades to HTTP 200 previewMarkdown WITHOUT calling callVerb.
	prevCall := callVerb
	t.Cleanup(func() { callVerb = prevCall })
	var verbCalled bool
	callVerb = func(context.Context, *rest.Config, schema.GroupVersionResource, string, string, any, any) error {
		verbCalled = true
		return nil
	}
	verb := findVerb(t, def, releaseNotesGVR.Resource, "publish-announcement-doc")
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), call)
	if rec.Code != http.StatusOK {
		t.Fatalf("publish-announcement-doc denied got %d, want 200 fallback", rec.Code)
	}
	if verbCalled {
		t.Fatal("confused-deputy write: invoked Worksuite create-document despite caller lacking permission")
	}
	var docEnv struct {
		Result AnnouncementDocResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &docEnv); err != nil {
		t.Fatal(err)
	}
	if docEnv.Result.Available || docEnv.Result.Created || !strings.Contains(docEnv.Result.PreviewMarkdown, "Code PR Automation") {
		t.Fatalf("unexpected denied fallback result: %+v", docEnv.Result)
	}

	// 4. Denying only worksuite documents create (allowing create-document subresource) still blocks callVerb.
	checkResourceAccess = func(_ context.Context, _ addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
		if attrs.Group == changelogv1alpha1.GroupName {
			return true, nil
		}
		return attrs.Group == worksuiteLibsGV.Group && attrs.Resource == "documentlibraries" && attrs.Subresource == "create-document", nil
	}
	rec = httptest.NewRecorder()
	verb.Handle(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{}}`)), call)
	if rec.Code != http.StatusOK || verbCalled {
		t.Fatalf("partial Worksuite RBAC still invoked verb (code=%d verbCalled=%v)", rec.Code, verbCalled)
	}
}
