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
	"strings"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/monitors"
)

func TestMCPToolsExcludeApproveAndEnforceAuth(t *testing.T) {
	store := &fakeMonitorStore{
		items: []monitors.Monitor{{ID: "m1", Name: "API 5xx", State: "Alert", Service: "api-gateway"}},
		overview: &monitors.Overview{
			Counts: monitors.StateCounts{Total: 1, Alert: 1},
		},
	}
	allowAll := func(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
		return true, nil
	}
	list := toolsWithDeps(nil, store, allowAll)
	names := map[string]addon.Tool{}
	for _, tool := range list {
		if strings.Contains(strings.ToLower(tool.Name), "approve") {
			t.Fatalf("MCP must not expose approve tool, found %q", tool.Name)
		}
		names[tool.Name] = tool
	}
	for _, want := range []string{"query_telemetry", "list_firing_monitors", "draft_silence_request"} {
		if _, ok := names[want]; !ok {
			t.Fatalf("missing expected MCP tool %q", want)
		}
	}

	// draft_silence_request creates PendingApproval object.
	scheme := runtime.NewScheme()
	_ = obsv1alpha1.AddToScheme(scheme)
	dyn := dynamicfake.NewSimpleDynamicClient(scheme)
	call := addon.Call{Workspace: dyn}
	res, err := names["draft_silence_request"].Handle(t.Context(), call, json.RawMessage(`{"sourceRef":"demo","monitorID":"mon-api-5xx","reason":"deploy"}`))
	if err != nil {
		t.Fatalf("draft_silence_request: %v", err)
	}
	out := res.(map[string]any)
	if out["phase"] != obsv1alpha1.SilencePhasePendingApproval {
		t.Fatalf("expected PendingApproval, got %+v", out)
	}

	// Denied caller is rejected.
	denyAll := func(_ context.Context, _ addon.Call, _ authorizationv1.ResourceAttributes) (bool, error) {
		return false, nil
	}
	denied := toolsWithDeps(nil, store, denyAll)
	for _, tool := range denied {
		if tool.Name == "list_firing_monitors" {
			if _, err := tool.Handle(t.Context(), addon.Call{}, nil); err == nil {
				t.Fatalf("expected denied caller to fail list_firing_monitors")
			}
		}
	}
}
