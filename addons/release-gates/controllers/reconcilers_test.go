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

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	releasesv1alpha1 "github.com/railgrid/addon-samples/addons/release-gates/apis/v1alpha1"
)

type fakeCluster struct {
	cluster.Cluster
	cl client.Client
}

func (f *fakeCluster) GetClient() client.Client { return f.cl }

type fakeManager struct {
	mcmanager.Manager
	clusters map[multicluster.ClusterName]cluster.Cluster
}

func (m *fakeManager) GetCluster(_ context.Context, name multicluster.ClusterName) (cluster.Cluster, error) {
	return m.clusters[name], nil
}

func newTestClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := releasesv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&releasesv1alpha1.FreezeWindow{}, &releasesv1alpha1.DeployOverride{}).
		WithObjects(objs...).
		Build()
}

func TestFreezeWindowReconcilerLifecycle(t *testing.T) {
	start := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	fw := &releasesv1alpha1.FreezeWindow{
		ObjectMeta: metav1.ObjectMeta{Name: "q4-freeze", Generation: 1},
		Spec: releasesv1alpha1.FreezeWindowSpec{
			Environments: []string{"prod"},
			StartsAt:     metav1.NewTime(start),
			EndsAt:       metav1.NewTime(end),
		},
	}

	cl := newTestClient(t, fw)
	mgr := &fakeManager{clusters: map[multicluster.ClusterName]cluster.Cluster{"team1": &fakeCluster{cl: cl}}}
	now := start.Add(-30 * time.Minute)
	r := &FreezeWindowReconciler{manager: mgr, Now: func() time.Time { return now }}
	req := mcreconcile.Request{ClusterName: "team1", Request: mcreconcile.Request{}.Request}
	req.Name = "q4-freeze"

	// 1. Before startsAt -> Scheduled, exact RequeueAfter 30m
	res, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile scheduled: %v", err)
	}
	if res.RequeueAfter != 30*time.Minute {
		t.Fatalf("expected RequeueAfter 30m, got %v", res.RequeueAfter)
	}
	var got releasesv1alpha1.FreezeWindow
	if err := cl.Get(context.Background(), types.NamespacedName{Name: "q4-freeze"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != releasesv1alpha1.FreezePhaseScheduled || got.Status.Active {
		t.Fatalf("expected Scheduled/inactive, got %+v", got.Status)
	}

	// 2. At startsAt -> Active, exact RequeueAfter 2h
	now = start
	res, err = r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile active: %v", err)
	}
	if res.RequeueAfter != 2*time.Hour {
		t.Fatalf("expected RequeueAfter 2h, got %v", res.RequeueAfter)
	}
	if err := cl.Get(context.Background(), types.NamespacedName{Name: "q4-freeze"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != releasesv1alpha1.FreezePhaseActive || !got.Status.Active {
		t.Fatalf("expected Active/true, got %+v", got.Status)
	}

	// 3. At endsAt -> Ended, no requeue
	now = end
	res, err = r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile ended: %v", err)
	}
	if res.RequeueAfter != 0 {
		t.Fatalf("expected no requeue after Ended, got %v", res.RequeueAfter)
	}
	if err := cl.Get(context.Background(), types.NamespacedName{Name: "q4-freeze"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != releasesv1alpha1.FreezePhaseEnded || got.Status.Active {
		t.Fatalf("expected Ended/false, got %+v", got.Status)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, releasesv1alpha1.ConditionReady)
	if cond == nil || cond.Status != metav1.ConditionTrue || cond.Reason != "WindowEnded" {
		t.Fatalf("unexpected Ready condition: %+v", cond)
	}
}

func TestFreezeWindowReconcilerInvalidBounds(t *testing.T) {
	start := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	fw := &releasesv1alpha1.FreezeWindow{
		ObjectMeta: metav1.ObjectMeta{Name: "bad-freeze", Generation: 1},
		Spec: releasesv1alpha1.FreezeWindowSpec{
			Environments: []string{"prod"},
			StartsAt:     metav1.NewTime(start),
			EndsAt:       metav1.NewTime(start.Add(-time.Minute)),
		},
	}
	cl := newTestClient(t, fw)
	mgr := &fakeManager{clusters: map[multicluster.ClusterName]cluster.Cluster{"team1": &fakeCluster{cl: cl}}}
	r := &FreezeWindowReconciler{manager: mgr, Now: func() time.Time { return start }}
	req := mcreconcile.Request{ClusterName: "team1"}
	req.Name = "bad-freeze"

	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	var got releasesv1alpha1.FreezeWindow
	if err := cl.Get(context.Background(), types.NamespacedName{Name: "bad-freeze"}, &got); err != nil {
		t.Fatal(err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, releasesv1alpha1.ConditionReady)
	if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != "InvalidWindow" {
		t.Fatalf("expected Ready=False InvalidWindow, got %+v", cond)
	}
}

func TestDeployOverrideReconcilerExpiryAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	fw := &releasesv1alpha1.FreezeWindow{
		ObjectMeta: metav1.ObjectMeta{Name: "q4-freeze", Generation: 1},
		Spec: releasesv1alpha1.FreezeWindowSpec{
			Environments: []string{"prod"},
			StartsAt:     metav1.NewTime(now.Add(-time.Hour)),
			EndsAt:       metav1.NewTime(now.Add(2 * time.Hour)),
		},
	}
	exp := metav1.NewTime(now.Add(45 * time.Minute))
	ovr := &releasesv1alpha1.DeployOverride{
		ObjectMeta: metav1.ObjectMeta{Name: "ovr-1", Generation: 1},
		Spec: releasesv1alpha1.DeployOverrideSpec{
			FreezeRef:       "q4-freeze",
			Environment:     "prod",
			Justification:   "urgent security patch",
			DurationMinutes: 45,
		},
		Status: releasesv1alpha1.DeployOverrideStatus{
			Phase:     releasesv1alpha1.OverridePhaseApproved,
			ExpiresAt: &exp,
		},
	}
	cl := newTestClient(t, fw, ovr)
	mgr := &fakeManager{clusters: map[multicluster.ClusterName]cluster.Cluster{"team1": &fakeCluster{cl: cl}}}
	r := &DeployOverrideReconciler{manager: mgr, Now: func() time.Time { return now }}
	req := mcreconcile.Request{ClusterName: "team1"}
	req.Name = "ovr-1"

	// Before expiry -> stays Approved, exact RequeueAfter 45m
	res, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if res.RequeueAfter != 45*time.Minute {
		t.Fatalf("expected RequeueAfter 45m, got %v", res.RequeueAfter)
	}

	// At expiry -> transitions to Expired, no requeue
	now = exp.Time
	res, err = r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if res.RequeueAfter != 0 {
		t.Fatalf("expected no requeue after expiry, got %v", res.RequeueAfter)
	}
	var got releasesv1alpha1.DeployOverride
	if err := cl.Get(context.Background(), types.NamespacedName{Name: "ovr-1"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != releasesv1alpha1.OverridePhaseExpired {
		t.Fatalf("expected Expired phase, got %+v", got.Status)
	}

	// Missing freezeRef -> Ready=False FreezeNotFound
	missing := &releasesv1alpha1.DeployOverride{
		ObjectMeta: metav1.ObjectMeta{Name: "ovr-missing", Generation: 1},
		Spec: releasesv1alpha1.DeployOverrideSpec{
			FreezeRef:     "does-not-exist",
			Environment:   "prod",
			Justification: "test",
		},
	}
	if err := cl.Create(context.Background(), missing); err != nil {
		t.Fatal(err)
	}
	req.Name = "ovr-missing"
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := cl.Get(context.Background(), types.NamespacedName{Name: "ovr-missing"}, &got); err != nil {
		t.Fatal(err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, releasesv1alpha1.ConditionReady)
	if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != "FreezeNotFound" {
		t.Fatalf("expected FreezeNotFound condition, got %+v", cond)
	}

	// Duration > 240 -> Ready=False InvalidDuration
	tooLong := &releasesv1alpha1.DeployOverride{
		ObjectMeta: metav1.ObjectMeta{Name: "ovr-long", Generation: 1},
		Spec: releasesv1alpha1.DeployOverrideSpec{
			FreezeRef:       "q4-freeze",
			Environment:     "prod",
			Justification:   "too long",
			DurationMinutes: 300,
		},
	}
	if err := cl.Create(context.Background(), tooLong); err != nil {
		t.Fatal(err)
	}
	req.Name = "ovr-long"
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := cl.Get(context.Background(), types.NamespacedName{Name: "ovr-long"}, &got); err != nil {
		t.Fatal(err)
	}
	cond = meta.FindStatusCondition(got.Status.Conditions, releasesv1alpha1.ConditionReady)
	if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != "InvalidDuration" {
		t.Fatalf("expected InvalidDuration condition, got %+v", cond)
	}
}
