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
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/authentication/user"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/internal/appsclient"
	"github.com/railgrid/addon-samples/addons/railframe/internal/render"
	"github.com/railgrid/addon-samples/addons/railframe/migrations"
)

func TestTheAddonInstalls(t *testing.T) {
	db := database.New(database.Options{Migrations: migrations.Files()})
	if _, err := definition(db, render.NewPlaywrightMCPRenderer()).Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
}

func TestParseEvaluateResult(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "playwright markdown string",
			in:   "### Result\n\"{\\\"frame\\\":12}\"\n### Ran Playwright code\n```js\n...\n```",
			want: `{"frame":12}`,
		},
		{
			name: "boolean literal",
			in:   "### Result\ntrue\n### Ran Playwright code\n",
			want: "true",
		},
		{
			name: "plain text",
			in:   "false",
			want: "false",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := render.ParseEvaluateResult(tc.in); got != tc.want {
				t.Fatalf("ParseEvaluateResult() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSampleFrames(t *testing.T) {
	cases := []struct {
		start, end, count int
		want              []int
	}{
		{0, 149, 6, []int{0, 29, 59, 89, 119, 149}},
		{0, 3, 10, []int{0, 1, 2, 3}},
		{10, 10, 4, []int{10}},
		{5, 2, 3, []int{5}},
		{0, 100, 1, []int{0}},
	}
	for _, tc := range cases {
		got := appsclient.SampleFrames(tc.start, tc.end, tc.count)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("SampleFrames(%d, %d, %d) = %v, want %v", tc.start, tc.end, tc.count, got, tc.want)
		}
	}
}

type mockRenderer struct {
	manifest *render.Manifest
	frame    *render.FrameResult
}

func (m *mockRenderer) InspectManifest(context.Context, *rest.Config, string, appsclient.PreviewTarget) (*render.Manifest, error) {
	return m.manifest, nil
}

func (m *mockRenderer) CaptureFrame(_ context.Context, _ *rest.Config, _ string, _ appsclient.PreviewTarget, _ string, frame int, _ string, w, h int, _ string) (*render.FrameResult, error) {
	if m.frame != nil {
		return m.frame, nil
	}
	return &render.FrameResult{Frame: frame, Width: w, Height: h, MediaType: "image/jpeg", Data: []byte{1, 2, 3}}, nil
}

func (m *mockRenderer) CaptureFrames(_ context.Context, _ *rest.Config, _ string, _ appsclient.PreviewTarget, _ string, frames []int, _ string, w, h int, _ string, onManifest func(*render.Manifest) error, onFrame func(render.FrameResult) error) error {
	if onManifest != nil && m.manifest != nil {
		if err := onManifest(m.manifest); err != nil {
			return err
		}
	}
	for _, f := range frames {
		if err := onFrame(render.FrameResult{Frame: f, Width: w, Height: h, MediaType: "image/jpeg", Data: []byte{1, 2, 3}}); err != nil {
			return err
		}
	}
	return nil
}

func TestStaticRootTSXParserAndSlugify(t *testing.T) {
	src := `
import { Composition, Folder, Still, RailframeRoot } from './railframe';
export const Root = () => (
  <RailframeRoot>
    <Folder name="Marketing">
      <Composition id="launch" title="Launch Video" component={Launch} durationInFrames={180} fps={60} width={1920} height={1080} />
      <Composition id="teaser" component={Teaser} durationInFrames={90} fps={30} width={1280} height={720} />
    </Folder>
    <Folder name="Storyboard">
      <Still id="sf01" title="Opening Frame" component={SF01} width={1920} height={1080} />
    </Folder>
  </RailframeRoot>
);`
	comps := ParseCompositionsFromRootTSX(src)
	if len(comps) != 3 {
		t.Fatalf("got %d compositions, want 3", len(comps))
	}
	if comps[0].ID != "launch" || comps[0].Title != "Launch Video" || comps[0].Folder != "Marketing" || comps[0].Kind != "composition" || comps[0].FPS != 60 || comps[0].Width != 1920 || comps[0].DurationInFrames != 180 {
		t.Fatalf("unexpected first composition: %+v", comps[0])
	}
	if comps[1].ID != "teaser" || comps[1].Title != "teaser" || comps[1].Folder != "Marketing" {
		t.Fatalf("unexpected second composition: %+v", comps[1])
	}
	if comps[2].ID != "sf01" || comps[2].Kind != "still" || comps[2].Folder != "Storyboard" || comps[2].DurationInFrames != 1 || comps[2].FPS != 1 {
		t.Fatalf("unexpected still entry: %+v", comps[2])
	}
	if got := slugifyProjectName("My Launch Reel 2026!"); got != "my-launch-reel-2026" {
		t.Fatalf("slugifyProjectName = %q, want my-launch-reel-2026", got)
	}
}

func TestEndpointsAndVerbsRequireRBAC(t *testing.T) {
	db := database.New(database.Options{Migrations: migrations.Files()})
	def := definition(db, &mockRenderer{})

	scheme := runtime.NewScheme()
	_ = railframev1alpha1.AddToScheme(scheme)
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		videoProjects: "VideoProjectList",
		renderJobs:    "RenderJobList",
	})

	call := addon.Call{
		Caller:    &user.DefaultInfo{Name: "alice"},
		Workspace: dyn,
	}

	// Without a reviewer in tests, RequireAllowed fails closed (ErrNoReviewer -> 502 on HTTP, error on tool).
	var rendersEP addon.Endpoint
	for _, ep := range def.Endpoints {
		if ep.Name == "renders" {
			rendersEP = ep
			break
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/renders", nil)
	rec := httptest.NewRecorder()
	rendersEP.Handle(rec, req, call)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("GET /renders without reviewer status = %d, want %d (body=%s)", rec.Code, http.StatusBadGateway, rec.Body.String())
	}

	// POST /renders rejects missing input envelope cleanly.
	reqBad := httptest.NewRequest(http.MethodPost, "/renders", strings.NewReader(`{"videoProject":"demo"}`))
	recBad := httptest.NewRecorder()
	rendersEP.Handle(recBad, reqBad, call)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("POST /renders without input envelope status = %d, want %d", recBad.Code, http.StatusBadRequest)
	}

	// capture-frame rejects GET with 405 MethodNotAllowed.
	var captureVerb addon.Verb
	for _, v := range def.Verbs {
		if v.Name == "capture-frame" {
			captureVerb = v
			break
		}
	}
	reqGet := httptest.NewRequest(http.MethodGet, "/capture-frame", nil)
	recGet := httptest.NewRecorder()
	captureVerb.Handle(recGet, reqGet, call)
	if recGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET capture-frame status = %d, want %d", recGet.Code, http.StatusMethodNotAllowed)
	}

	// Tool capture_frame validates frame >= 0 and checks RBAC.
	var captureTool addon.Tool
	for _, tl := range def.Tools {
		if tl.Name == "capture_frame" {
			captureTool = tl
			break
		}
	}
	rawArgs, _ := json.Marshal(map[string]any{"videoProject": "demo", "frame": 0})
	if _, err := captureTool.Handle(context.Background(), call, bytes.TrimSpace(rawArgs)); err == nil {
		t.Fatal("expected RBAC/reviewer check error from capture_frame tool without reviewer")
	}

	// set-preview-access rejects GET with 405 MethodNotAllowed.
	var previewVerb addon.Verb
	for _, v := range def.Verbs {
		if v.Name == "set-preview-access" {
			previewVerb = v
			break
		}
	}
	if previewVerb.Name == "" {
		t.Fatal("expected set-preview-access verb to be registered")
	}
	reqPreviewGet := httptest.NewRequest(http.MethodGet, "/set-preview-access", nil)
	recPreviewGet := httptest.NewRecorder()
	previewVerb.Handle(recPreviewGet, reqPreviewGet, call)
	if recPreviewGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET set-preview-access status = %d, want %d", recPreviewGet.Code, http.StatusMethodNotAllowed)
	}
}
