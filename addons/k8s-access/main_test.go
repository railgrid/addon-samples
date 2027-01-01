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
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	accessv1alpha1 "github.com/railgrid/addon-samples/addons/k8s-access/apis/v1alpha1"
)

func TestTheAddonInstalls(t *testing.T) {
	if _, err := definition().Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
}

func TestEdgeUsesIncludesWriteVerbs(t *testing.T) {
	uses := edgeUses()
	if len(uses) != 1 || uses[0].Addon != "edges" {
		t.Fatalf("expected edges Use, got %+v", uses)
	}
	found := false
	for _, res := range uses[0].Resources {
		if res.Resource == "kubernetesclusters/k8s" {
			found = true
			if len(res.Verbs) < 5 {
				t.Fatalf("expected read+write verbs on kubernetesclusters/k8s, got %v", res.Verbs)
			}
		}
	}
	if !found {
		t.Fatalf("missing kubernetesclusters/k8s resource in edgeUses: %+v", uses[0].Resources)
	}
}

func toUnstructured(t *testing.T, obj any) *unstructured.Unstructured {
	t.Helper()
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		t.Fatalf("ToUnstructured: %v", err)
	}
	return &unstructured.Unstructured{Object: m}
}

func TestVerbTransitions(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := accessv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	policy := &accessv1alpha1.AccessPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: accessv1alpha1.SchemeGroupVersion.String(), Kind: "AccessPolicy"},
		ObjectMeta: metav1.ObjectMeta{Name: "staging-view"},
		Spec: accessv1alpha1.AccessPolicySpec{
			DisplayName:        "Staging View",
			ClusterRef:         "edge-1",
			Namespace:          "staging",
			RoleName:           "view",
			MaxDurationMinutes: 60,
			RiskLevel:          accessv1alpha1.RiskLevelLow,
		},
	}
	grant := &accessv1alpha1.AccessGrant{
		TypeMeta:   metav1.TypeMeta{APIVersion: accessv1alpha1.SchemeGroupVersion.String(), Kind: "AccessGrant"},
		ObjectMeta: metav1.ObjectMeta{Name: "req-1"},
		Spec: accessv1alpha1.AccessGrantSpec{
			PolicyRef:       "staging-view",
			Subject:         "alice@example.com",
			DurationMinutes: 30,
		},
	}
	tooLong := &accessv1alpha1.AccessGrant{
		TypeMeta:   metav1.TypeMeta{APIVersion: accessv1alpha1.SchemeGroupVersion.String(), Kind: "AccessGrant"},
		ObjectMeta: metav1.ObjectMeta{Name: "req-too-long"},
		Spec: accessv1alpha1.AccessGrantSpec{
			PolicyRef:       "staging-view",
			Subject:         "bob@example.com",
			DurationMinutes: 120,
		},
	}
	ws := dynamicfake.NewSimpleDynamicClient(scheme, toUnstructured(t, policy), toUnstructured(t, grant), toUnstructured(t, tooLong))
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	// Approve rejects over-max duration.
	if _, err := approveGrant(ctx, ws, "req-too-long", "admin", "ok", now); err == nil {
		t.Fatalf("expected error approving grant exceeding policy max duration")
	}

	// Approve transitions Pending -> Active.
	approved, err := approveGrant(ctx, ws, "req-1", "admin@example.com", "Approved for debugging", now)
	if err != nil {
		t.Fatalf("approveGrant failed: %v", err)
	}
	if approved.Status.Phase != accessv1alpha1.GrantPhaseActive || approved.Status.ApprovedBy != "admin@example.com" {
		t.Fatalf("unexpected approved status: %+v", approved.Status)
	}
	if !approved.Status.ExpiresAt.Time.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("unexpected expiresAt: %v", approved.Status.ExpiresAt)
	}

	// Approving again is rejected.
	if _, err := approveGrant(ctx, ws, "req-1", "admin@example.com", "again", now); err == nil {
		t.Fatalf("expected conflict when approving already Active grant")
	}

	// Revoke transitions Active -> Revoked.
	revoked, err := revokeGrant(ctx, ws, "req-1", "secops@example.com", "Done early", now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("revokeGrant failed: %v", err)
	}
	if revoked.Status.Phase != accessv1alpha1.GrantPhaseRevoked || revoked.Status.RevokedBy != "secops@example.com" {
		t.Fatalf("unexpected revoked status: %+v", revoked.Status)
	}

	// Deny requires note.
	if _, err := denyGrant(ctx, ws, "req-too-long", "admin@example.com", "  ", now); err == nil {
		t.Fatalf("expected error when deny note is empty")
	}
	denied, err := denyGrant(ctx, ws, "req-too-long", "admin@example.com", "Duration too long", now)
	if err != nil {
		t.Fatalf("denyGrant failed: %v", err)
	}
	if denied.Status.Phase != accessv1alpha1.GrantPhaseDenied || denied.Status.DecisionNote != "Duration too long" {
		t.Fatalf("unexpected denied status: %+v", denied.Status)
	}
}
