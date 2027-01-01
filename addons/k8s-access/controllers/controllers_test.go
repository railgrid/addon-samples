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

package controllers

import (
	"context"
	"testing"
	"time"

	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	ctrlfake "sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	accessv1alpha1 "github.com/railgrid/addon-samples/addons/k8s-access/apis/v1alpha1"
)

func newTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := accessv1alpha1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return s
}

func TestGrantReconciler_NamespacedRoleBindingLifecycle(t *testing.T) {
	ctx := context.Background()
	scheme := newTestScheme(t)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	expires := now.Add(30 * time.Minute)

	policy := &accessv1alpha1.AccessPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "staging-edit", Generation: 1},
		Spec: accessv1alpha1.AccessPolicySpec{
			DisplayName:        "Staging Edit",
			ClusterRef:         "edge-staging",
			Namespace:          "app-staging",
			RoleName:           "edit",
			MaxDurationMinutes: 60,
			RiskLevel:          accessv1alpha1.RiskLevelMedium,
		},
	}
	grant := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "grant-alice",
			UID:        types.UID("uid-alice-1234"),
			Generation: 1,
		},
		Spec: accessv1alpha1.AccessGrantSpec{
			PolicyRef:       "staging-edit",
			Subject:         "alice@example.com",
			DurationMinutes: 30,
			Justification:   "Investigate pod crashloop",
		},
		Status: accessv1alpha1.AccessGrantStatus{
			Phase:      accessv1alpha1.GrantPhaseActive,
			ApprovedBy: "bob@example.com",
			ApprovedAt: &metav1.Time{Time: now},
			ExpiresAt:  &metav1.Time{Time: expires},
		},
	}

	wsClient := ctrlfake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&accessv1alpha1.AccessPolicy{}, &accessv1alpha1.AccessGrant{}).
		WithObjects(policy, grant).
		Build()

	edgeClient := kubefake.NewSimpleClientset()
	currentTime := now
	r := &AccessGrantReconciler{
		EdgeClient: func(_ *rest.Config, clusterName string) (kubernetes.Interface, error) {
			if clusterName != "edge-staging" {
				t.Fatalf("unexpected clusterName %q", clusterName)
			}
			return edgeClient, nil
		},
		Now: func() time.Time { return currentTime },
	}

	// First reconcile attaches the finalizer and requeues.
	res, err := r.ReconcileWithClient(ctx, wsClient, nil, grant.Name)
	if err != nil {
		t.Fatalf("first reconcile failed: %v", err)
	}
	if !res.Requeue {
		t.Fatalf("expected requeue after adding finalizer, got %+v", res)
	}

	// Second reconcile creates the RoleBinding and requeues after remaining TTL.
	res, err = r.ReconcileWithClient(ctx, wsClient, nil, grant.Name)
	if err != nil {
		t.Fatalf("second reconcile failed: %v", err)
	}
	if res.RequeueAfter != 30*time.Minute {
		t.Fatalf("expected RequeueAfter=30m, got %v", res.RequeueAfter)
	}

	var updated accessv1alpha1.AccessGrant
	if err := wsClient.Get(ctx, types.NamespacedName{Name: grant.Name}, &updated); err != nil {
		t.Fatalf("get grant: %v", err)
	}
	if updated.Status.BindingName == "" {
		t.Fatalf("expected BindingName to be populated")
	}
	rb, err := edgeClient.RbacV1().RoleBindings("app-staging").Get(ctx, updated.Status.BindingName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected RoleBinding %q to be created: %v", updated.Status.BindingName, err)
	}
	if rb.Labels[accessv1alpha1.GrantUIDLabel] != string(grant.UID) {
		t.Fatalf("expected label %s=%s, got %v", accessv1alpha1.GrantUIDLabel, grant.UID, rb.Labels)
	}
	if rb.RoleRef.Kind != "ClusterRole" || rb.RoleRef.Name != "edit" {
		t.Fatalf("unexpected RoleRef: %+v", rb.RoleRef)
	}
	if len(rb.Subjects) != 1 || rb.Subjects[0].Kind != rbacv1.UserKind || rb.Subjects[0].Name != "alice@example.com" {
		t.Fatalf("unexpected Subjects: %+v", rb.Subjects)
	}

	// Advance clock past expiration: RoleBinding must be auto-deleted and phase -> Expired.
	currentTime = expires.Add(time.Second)
	res, err = r.ReconcileWithClient(ctx, wsClient, nil, grant.Name)
	if err != nil {
		t.Fatalf("expiration reconcile failed: %v", err)
	}
	if res.RequeueAfter != 0 {
		t.Fatalf("expected no requeue after expiry, got %v", res.RequeueAfter)
	}
	if _, err := edgeClient.RbacV1().RoleBindings("app-staging").Get(ctx, updated.Status.BindingName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected RoleBinding to be deleted on expiration, got err=%v", err)
	}
	if err := wsClient.Get(ctx, types.NamespacedName{Name: grant.Name}, &updated); err != nil {
		t.Fatalf("get grant after expiry: %v", err)
	}
	if updated.Status.Phase != accessv1alpha1.GrantPhaseExpired {
		t.Fatalf("expected phase Expired, got %s", updated.Status.Phase)
	}
}

func TestGrantReconciler_ClusterRoleBindingAndManualRevoke(t *testing.T) {
	ctx := context.Background()
	scheme := newTestScheme(t)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	policy := &accessv1alpha1.AccessPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "prod-view", Generation: 1},
		Spec: accessv1alpha1.AccessPolicySpec{
			DisplayName:        "Prod Cluster View",
			ClusterRef:         "edge-prod",
			Namespace:          "", // empty = cluster-wide ClusterRoleBinding
			RoleName:           "view",
			MaxDurationMinutes: 60,
			RiskLevel:          accessv1alpha1.RiskLevelHigh,
		},
	}
	grant := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "grant-carol",
			UID:        types.UID("uid-carol-5678"),
			Generation: 1,
		},
		Spec: accessv1alpha1.AccessGrantSpec{
			PolicyRef:       "prod-view",
			Subject:         "carol@example.com",
			DurationMinutes: 45,
		},
		Status: accessv1alpha1.AccessGrantStatus{
			Phase:      accessv1alpha1.GrantPhaseActive,
			ApprovedBy: "secops@example.com",
			ApprovedAt: &metav1.Time{Time: now},
			ExpiresAt:  &metav1.Time{Time: now.Add(45 * time.Minute)},
		},
	}

	wsClient := ctrlfake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&accessv1alpha1.AccessPolicy{}, &accessv1alpha1.AccessGrant{}).
		WithObjects(policy, grant).
		Build()

	edgeClient := kubefake.NewSimpleClientset()
	r := &AccessGrantReconciler{
		EdgeClient: func(_ *rest.Config, _ string) (kubernetes.Interface, error) {
			return edgeClient, nil
		},
		Now: func() time.Time { return now },
	}

	// Add finalizer, then create ClusterRoleBinding.
	_, _ = r.ReconcileWithClient(ctx, wsClient, nil, grant.Name)
	if _, err := r.ReconcileWithClient(ctx, wsClient, nil, grant.Name); err != nil {
		t.Fatalf("create CRB reconcile failed: %v", err)
	}

	var updated accessv1alpha1.AccessGrant
	if err := wsClient.Get(ctx, types.NamespacedName{Name: grant.Name}, &updated); err != nil {
		t.Fatalf("get grant: %v", err)
	}
	crb, err := edgeClient.RbacV1().ClusterRoleBindings().Get(ctx, updated.Status.BindingName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected ClusterRoleBinding %q to be created: %v", updated.Status.BindingName, err)
	}
	if crb.Labels[accessv1alpha1.GrantUIDLabel] != string(grant.UID) {
		t.Fatalf("missing grant-uid label: %v", crb.Labels)
	}
	if crb.RoleRef.Kind != "ClusterRole" || crb.RoleRef.Name != "view" {
		t.Fatalf("unexpected RoleRef: %+v", crb.RoleRef)
	}

	// Simulate manual revoke verb transition.
	updated.Status.Phase = accessv1alpha1.GrantPhaseRevoked
	updated.Status.RevokedBy = "secops@example.com"
	updated.Status.DecisionNote = "Incident resolved early"
	if err := wsClient.Status().Update(ctx, &updated); err != nil {
		t.Fatalf("status update to Revoked failed: %v", err)
	}

	if _, err := r.ReconcileWithClient(ctx, wsClient, nil, grant.Name); err != nil {
		t.Fatalf("revoke reconcile failed: %v", err)
	}
	if _, err := edgeClient.RbacV1().ClusterRoleBindings().Get(ctx, updated.Status.BindingName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected ClusterRoleBinding deleted on revoke, got err=%v", err)
	}
	if err := wsClient.Get(ctx, types.NamespacedName{Name: grant.Name}, &updated); err != nil {
		t.Fatalf("get revoked grant: %v", err)
	}
	if updated.Status.Phase != accessv1alpha1.GrantPhaseRevoked {
		t.Fatalf("expected Revoked phase, got %s", updated.Status.Phase)
	}
	if updated.Status.RevokedAt == nil {
		t.Fatalf("expected revokedAt to be set")
	}
	cond := meta.FindStatusCondition(updated.Status.Conditions, accessv1alpha1.ConditionReady)
	if cond == nil || cond.Status != metav1.ConditionTrue || cond.Reason != "Revoked" {
		t.Fatalf("expected Ready=True (Revoked), got %+v", cond)
	}
}

func TestGrantReconciler_FinalizerDeletesBindingOnGrantDeletion(t *testing.T) {
	ctx := context.Background()
	scheme := newTestScheme(t)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	policy := &accessv1alpha1.AccessPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "dev-view"},
		Spec: accessv1alpha1.AccessPolicySpec{
			DisplayName:        "Dev View",
			ClusterRef:         "edge-dev",
			Namespace:          "dev",
			RoleName:           "view",
			MaxDurationMinutes: 60,
			RiskLevel:          accessv1alpha1.RiskLevelLow,
		},
	}
	grant := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "grant-delete",
			UID:        types.UID("uid-del-9999"),
			Generation: 1,
		},
		Spec: accessv1alpha1.AccessGrantSpec{
			PolicyRef:       "dev-view",
			Subject:         "dave@example.com",
			DurationMinutes: 15,
		},
		Status: accessv1alpha1.AccessGrantStatus{
			Phase:      accessv1alpha1.GrantPhaseActive,
			ApprovedBy: "admin@example.com",
			ApprovedAt: &metav1.Time{Time: now},
			ExpiresAt:  &metav1.Time{Time: now.Add(15 * time.Minute)},
		},
	}

	wsClient := ctrlfake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&accessv1alpha1.AccessPolicy{}, &accessv1alpha1.AccessGrant{}).
		WithObjects(policy, grant).
		Build()

	edgeClient := kubefake.NewSimpleClientset()
	r := &AccessGrantReconciler{
		EdgeClient: func(_ *rest.Config, _ string) (kubernetes.Interface, error) {
			return edgeClient, nil
		},
		Now: func() time.Time { return now },
	}

	_, _ = r.ReconcileWithClient(ctx, wsClient, nil, grant.Name)
	_, _ = r.ReconcileWithClient(ctx, wsClient, nil, grant.Name)

	var current accessv1alpha1.AccessGrant
	if err := wsClient.Get(ctx, types.NamespacedName{Name: grant.Name}, &current); err != nil {
		t.Fatalf("get grant: %v", err)
	}
	bindingName := current.Status.BindingName
	if !controllerutil.ContainsFinalizer(&current, accessv1alpha1.GrantFinalizer) {
		t.Fatalf("expected finalizer on grant")
	}

	if err := wsClient.Delete(ctx, &current); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	if _, err := r.ReconcileWithClient(ctx, wsClient, nil, grant.Name); err != nil {
		t.Fatalf("finalizer reconcile failed: %v", err)
	}
	if _, err := edgeClient.RbacV1().RoleBindings("dev").Get(ctx, bindingName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected RoleBinding deleted by finalizer, got err=%v", err)
	}
	err := wsClient.Get(ctx, types.NamespacedName{Name: grant.Name}, &current)
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected grant deleted after finalizer removed, got err=%v", err)
	}
}

func TestGrantReconciler_ValidationAndDefaultPending(t *testing.T) {
	ctx := context.Background()
	scheme := newTestScheme(t)

	policy := &accessv1alpha1.AccessPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "short-policy"},
		Spec: accessv1alpha1.AccessPolicySpec{
			DisplayName:        "Short",
			ClusterRef:         "edge-1",
			RoleName:           "view",
			MaxDurationMinutes: 30,
			RiskLevel:          accessv1alpha1.RiskLevelLow,
		},
	}
	overMax := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{Name: "grant-overmax", Generation: 1},
		Spec:       accessv1alpha1.AccessGrantSpec{PolicyRef: "short-policy", Subject: "u@e.com", DurationMinutes: 120},
	}
	missingPolicy := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{Name: "grant-missing-policy", Generation: 1},
		Spec:       accessv1alpha1.AccessGrantSpec{PolicyRef: "nope", Subject: "u@e.com", DurationMinutes: 10},
	}
	validPending := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{Name: "grant-pending", Generation: 1},
		Spec:       accessv1alpha1.AccessGrantSpec{PolicyRef: "short-policy", Subject: "u@e.com", DurationMinutes: 20},
	}

	wsClient := ctrlfake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&accessv1alpha1.AccessPolicy{}, &accessv1alpha1.AccessGrant{}).
		WithObjects(policy, overMax, missingPolicy, validPending).
		Build()

	r := &AccessGrantReconciler{EdgeClient: func(_ *rest.Config, _ string) (kubernetes.Interface, error) {
		return kubefake.NewSimpleClientset(), nil
	}}

	for _, name := range []string{"grant-overmax", "grant-missing-policy", "grant-pending"} {
		_, _ = r.ReconcileWithClient(ctx, wsClient, nil, name)
		if _, err := r.ReconcileWithClient(ctx, wsClient, nil, name); err != nil {
			t.Fatalf("reconcile %s failed: %v", name, err)
		}
	}

	var got accessv1alpha1.AccessGrant
	_ = wsClient.Get(ctx, types.NamespacedName{Name: "grant-overmax"}, &got)
	if c := meta.FindStatusCondition(got.Status.Conditions, accessv1alpha1.ConditionReady); c == nil || c.Status != metav1.ConditionFalse || c.Reason != "InvalidDuration" {
		t.Fatalf("expected InvalidDuration Ready=False, got %+v", c)
	}
	if got.Status.Phase != accessv1alpha1.GrantPhasePending {
		t.Fatalf("expected empty phase defaulted to Pending, got %s", got.Status.Phase)
	}

	_ = wsClient.Get(ctx, types.NamespacedName{Name: "grant-missing-policy"}, &got)
	if c := meta.FindStatusCondition(got.Status.Conditions, accessv1alpha1.ConditionReady); c == nil || c.Status != metav1.ConditionFalse || c.Reason != "PolicyNotFound" {
		t.Fatalf("expected PolicyNotFound Ready=False, got %+v", c)
	}

	_ = wsClient.Get(ctx, types.NamespacedName{Name: "grant-pending"}, &got)
	if got.Status.Phase != accessv1alpha1.GrantPhasePending {
		t.Fatalf("expected Pending, got %s", got.Status.Phase)
	}
	if c := meta.FindStatusCondition(got.Status.Conditions, accessv1alpha1.ConditionReady); c == nil || c.Status != metav1.ConditionTrue || c.Reason != "PendingApproval" {
		t.Fatalf("expected PendingApproval Ready=True, got %+v", c)
	}
}

func TestPolicyReconciler_CountsActiveGrantsAndHandlesMissingEdge(t *testing.T) {
	ctx := context.Background()
	scheme := newTestScheme(t)

	pReachable := &accessv1alpha1.AccessPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "pol-ok", Generation: 1},
		Spec:       accessv1alpha1.AccessPolicySpec{DisplayName: "OK", ClusterRef: "edge-ok", RoleName: "view"},
	}
	pMissing := &accessv1alpha1.AccessPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "pol-missing", Generation: 1},
		Spec:       accessv1alpha1.AccessPolicySpec{DisplayName: "Missing", ClusterRef: "edge-none", RoleName: "view"},
	}
	g1 := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{Name: "g1"},
		Spec:       accessv1alpha1.AccessGrantSpec{PolicyRef: "pol-ok", Subject: "a", DurationMinutes: 10},
		Status:     accessv1alpha1.AccessGrantStatus{Phase: accessv1alpha1.GrantPhaseActive},
	}
	g2 := &accessv1alpha1.AccessGrant{
		ObjectMeta: metav1.ObjectMeta{Name: "g2"},
		Spec:       accessv1alpha1.AccessGrantSpec{PolicyRef: "pol-ok", Subject: "b", DurationMinutes: 10},
		Status:     accessv1alpha1.AccessGrantStatus{Phase: accessv1alpha1.GrantPhasePending},
	}

	wsClient := ctrlfake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&accessv1alpha1.AccessPolicy{}, &accessv1alpha1.AccessGrant{}).
		WithObjects(pReachable, pMissing, g1, g2).
		Build()

	r := &AccessPolicyReconciler{
		EdgeClient: func(_ *rest.Config, _ string) (kubernetes.Interface, error) {
			return kubefake.NewSimpleClientset(), nil
		},
		EdgeLookup: func(_ context.Context, _ *rest.Config, clusterName string) EdgeClusterStatus {
			if clusterName == "edge-ok" {
				return EdgeClusterStatus{Exists: true, Connected: true, Reason: "Reachable"}
			}
			return EdgeClusterStatus{Exists: false, Connected: false, Reason: "ClusterNotFound", Message: "edge cluster not found"}
		},
	}

	res, err := r.ReconcileWithClient(ctx, wsClient, nil, "pol-ok")
	if err != nil {
		t.Fatalf("reconcile pol-ok failed: %v", err)
	}
	if res.RequeueAfter != 0 {
		t.Fatalf("expected no requeue for reachable policy, got %v", res.RequeueAfter)
	}
	var gotOK accessv1alpha1.AccessPolicy
	_ = wsClient.Get(ctx, types.NamespacedName{Name: "pol-ok"}, &gotOK)
	if gotOK.Status.ActiveGrants != 1 || !gotOK.Status.ClusterReachable {
		t.Fatalf("unexpected pol-ok status: %+v", gotOK.Status)
	}

	res, err = r.ReconcileWithClient(ctx, wsClient, nil, "pol-missing")
	if err != nil {
		t.Fatalf("reconcile pol-missing failed: %v", err)
	}
	if res.RequeueAfter == 0 {
		t.Fatalf("expected backoff requeue for unreachable policy")
	}
	var gotMissing accessv1alpha1.AccessPolicy
	_ = wsClient.Get(ctx, types.NamespacedName{Name: "pol-missing"}, &gotMissing)
	if gotMissing.Status.ClusterReachable {
		t.Fatalf("expected clusterReachable=false")
	}
	if c := meta.FindStatusCondition(gotMissing.Status.Conditions, accessv1alpha1.ConditionReady); c == nil || c.Status != metav1.ConditionFalse || c.Reason != "ClusterNotFound" {
		t.Fatalf("expected ClusterNotFound Ready=False, got %+v", c)
	}
}
