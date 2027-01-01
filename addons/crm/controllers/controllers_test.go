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

package controllers_test

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/controllers"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/addon-samples/addons/crm/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func newScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := crmv1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestReconcilersAndFinalizerCleanup(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ws := db.Workspace("ws-ctrl")
	ctx := t.Context()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	acct := &crmv1alpha1.Account{
		ObjectMeta: metav1.ObjectMeta{Name: "acme", UID: "uid-acme", Generation: 1},
		Spec:       crmv1alpha1.AccountSpec{DisplayName: "Acme Cloud", Tier: "enterprise"},
	}
	contact := &crmv1alpha1.Contact{
		ObjectMeta: metav1.ObjectMeta{Name: "jane", UID: "uid-jane", Generation: 1},
		Spec:       crmv1alpha1.ContactSpec{AccountRef: "acme", FullName: "Jane Doe", Role: "champion"},
	}
	orphan := &crmv1alpha1.Contact{
		ObjectMeta: metav1.ObjectMeta{Name: "ghost", UID: "uid-ghost", Generation: 1},
		Spec:       crmv1alpha1.ContactSpec{AccountRef: "missing-acct", FullName: "Ghost User"},
	}
	deal := &crmv1alpha1.Deal{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "acme-deal",
			UID:               "uid-deal",
			Generation:        1,
			CreationTimestamp: metav1.NewTime(now.Add(-48 * time.Hour)),
		},
		Spec: crmv1alpha1.DealSpec{
			AccountRef:  "acme",
			DisplayName: "Acme Annual",
			AmountCents: 120_000_00,
			Stage:       crm.StageProposal,
		},
	}

	kube := fake.NewClientBuilder().
		WithScheme(newScheme(t)).
		WithStatusSubresource(&crmv1alpha1.Account{}, &crmv1alpha1.Contact{}, &crmv1alpha1.Deal{}).
		WithObjects(acct, contact, orphan, deal).
		Build()

	// Seed activities in Postgres for both Account and Deal.
	if _, err := crm.LogActivity(ctx, ws, crm.Activity{
		EntityKind:   crm.EntityKindAccount,
		EntityUID:    "uid-acme",
		EntityName:   "acme",
		ActivityType: crm.ActivityNote,
		Subject:      "Kickoff note",
		OccurredAt:   now.Add(-24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := crm.LogActivity(ctx, ws, crm.Activity{
		EntityKind:   crm.EntityKindDeal,
		EntityUID:    "uid-deal",
		EntityName:   "acme-deal",
		ActivityType: crm.ActivityCall,
		Subject:      "Discovery call",
		OccurredAt:   now.Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	// Reconcile Deal twice: first adds finalizer + last-stage annotation, second updates status.
	dealKey := types.NamespacedName{Name: "acme-deal"}
	if _, err := controllers.ReconcileDeal(ctx, kube, ws, dealKey, now); err != nil {
		t.Fatal(err)
	}
	if _, err := controllers.ReconcileDeal(ctx, kube, ws, dealKey, now); err != nil {
		t.Fatal(err)
	}
	var gotDeal crmv1alpha1.Deal
	if err := kube.Get(ctx, dealKey, &gotDeal); err != nil {
		t.Fatal(err)
	}
	if !controllerutil.ContainsFinalizer(&gotDeal, controllers.Finalizer) {
		t.Fatal("deal missing finalizer")
	}
	if gotDeal.Status.DaysInStage != 2 || gotDeal.Status.ActivityCount != 1 {
		t.Fatalf("unexpected deal status: %+v", gotDeal.Status)
	}

	// Reconcile Contact (linked + orphan).
	if _, err := controllers.ReconcileContact(ctx, kube, types.NamespacedName{Name: "jane"}); err != nil {
		t.Fatal(err)
	}
	var gotJane crmv1alpha1.Contact
	if err := kube.Get(ctx, types.NamespacedName{Name: "jane"}, &gotJane); err != nil {
		t.Fatal(err)
	}
	if gotJane.Status.AccountDisplayName != "Acme Cloud" {
		t.Fatalf("jane accountDisplayName = %q, want Acme Cloud", gotJane.Status.AccountDisplayName)
	}
	if _, err := controllers.ReconcileContact(ctx, kube, types.NamespacedName{Name: "ghost"}); err != nil {
		t.Fatal(err)
	}
	var gotGhost crmv1alpha1.Contact
	if err := kube.Get(ctx, types.NamespacedName{Name: "ghost"}, &gotGhost); err != nil {
		t.Fatal(err)
	}
	ready := meta.FindStatusCondition(gotGhost.Status.Conditions, crmv1alpha1.ConditionReady)
	if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != "AccountNotFound" {
		t.Fatalf("expected AccountNotFound condition, got %+v", ready)
	}

	// Reconcile Account twice: first adds finalizer, second computes rollups.
	acctKey := types.NamespacedName{Name: "acme"}
	if _, err := controllers.ReconcileAccount(ctx, kube, ws, acctKey); err != nil {
		t.Fatal(err)
	}
	if _, err := controllers.ReconcileAccount(ctx, kube, ws, acctKey); err != nil {
		t.Fatal(err)
	}
	var gotAcct crmv1alpha1.Account
	if err := kube.Get(ctx, acctKey, &gotAcct); err != nil {
		t.Fatal(err)
	}
	if gotAcct.Status.DealCount != 1 || gotAcct.Status.ContactCount != 1 || gotAcct.Status.OpenPipelineCents != 120_000_00 || gotAcct.Status.ActivityCount != 2 {
		t.Fatalf("unexpected account status: %+v", gotAcct.Status)
	}

	// Deleting Deal triggers finalizer cleanup of Deal rows in Postgres.
	if err := kube.Delete(ctx, &gotDeal); err != nil {
		t.Fatal(err)
	}
	if _, err := controllers.ReconcileDeal(ctx, kube, ws, dealKey, now); err != nil {
		t.Fatal(err)
	}
	if n, _, err := crm.CountActivities(ctx, ws, crm.EntityKindDeal, "uid-deal"); err != nil || n != 0 {
		t.Fatalf("deal activities should be deleted, got n=%d err=%v", n, err)
	}
	// Account row must still exist until Account is deleted.
	if n, _, err := crm.CountActivities(ctx, ws, crm.EntityKindAccount, "uid-acme"); err != nil || n != 1 {
		t.Fatalf("account activity should still exist, got n=%d err=%v", n, err)
	}

	// Deleting Account triggers finalizer cleanup of Account rows in Postgres.
	if err := kube.Delete(ctx, &gotAcct); err != nil {
		t.Fatal(err)
	}
	if _, err := controllers.ReconcileAccount(ctx, kube, ws, acctKey); err != nil {
		t.Fatal(err)
	}
	if n, _, err := crm.CountActivities(ctx, ws, crm.EntityKindAccount, "uid-acme"); err != nil || n != 0 {
		t.Fatalf("account activities should be deleted, got n=%d err=%v", n, err)
	}
}
