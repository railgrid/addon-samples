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

package appsclient

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

func TestEnsureStudioCreatesOnceAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		StudiosGVR: "StudioList",
	})

	if err := EnsureStudio(ctx, dyn); err != nil {
		t.Fatalf("EnsureStudio create failed: %v", err)
	}
	obj, err := dyn.Resource(StudiosGVR).Get(ctx, "studio", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected Studio %q to exist: %v", "studio", err)
	}
	if obj.GetAPIVersion() != AppsGroup+"/"+AppsVersion || obj.GetKind() != "Studio" {
		t.Fatalf("unexpected Studio GVK: %s %s", obj.GetAPIVersion(), obj.GetKind())
	}

	// Second call must succeed without error.
	if err := EnsureStudio(ctx, dyn); err != nil {
		t.Fatalf("EnsureStudio idempotent call failed: %v", err)
	}
	list, err := dyn.Resource(StudiosGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list Studios failed: %v", err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("expected 1 Studio, got %d", len(list.Items))
	}
}
