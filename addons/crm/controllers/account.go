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

// Package controllers holds the CRM add-on's watch-driven reconcilers.
// They run over every workspace that bound the add-on, as the add-on, with
// zero goroutine loops or tickers.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds an Account or Deal until its crm_activities rows are deleted.
const Finalizer = "crm.samples.railgrid.ai/activities"

// AccountReconciler computes pipeline, revenue, contact, and activity rollups
// on each Account whenever the Account or any linked Deal/Contact changes.
type AccountReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupAccounts registers AccountReconciler on mgr with watches on Account, Deal, and Contact.
func SetupAccounts(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		mapByAccountRef := mchandler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []reconcile.Request {
			var ref string
			switch v := obj.(type) {
			case *crmv1alpha1.Deal:
				ref = v.Spec.AccountRef
			case *crmv1alpha1.Contact:
				ref = v.Spec.AccountRef
			}
			if ref == "" {
				return nil
			}
			return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: ref}}}
		})
		return mcbuilder.ControllerManagedBy(mgr).
			Named("account").
			For(&crmv1alpha1.Account{}).
			Watches(&crmv1alpha1.Deal{}, mapByAccountRef).
			Watches(&crmv1alpha1.Contact{}, mapByAccountRef).
			Complete(&AccountReconciler{manager: mgr, db: db})
	}
}

func (r *AccountReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	return ReconcileAccount(ctx, wsCluster.GetClient(), r.db.Workspace(string(req.ClusterName)), req.NamespacedName)
}

// ReconcileAccount executes a single idempotent reconciliation pass for an Account.
func ReconcileAccount(ctx context.Context, kube client.Client, ws database.Workspace, key types.NamespacedName) (ctrl.Result, error) {
	var account crmv1alpha1.Account
	if err := kube.Get(ctx, key, &account); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !account.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&account, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := crm.DeleteEntityActivities(ctx, ws, crm.EntityKindAccount, string(account.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&account, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &account)
	}
	if controllerutil.AddFinalizer(&account, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &account)
	}

	var deals crmv1alpha1.DealList
	if err := kube.List(ctx, &deals); err != nil {
		return ctrl.Result{}, err
	}
	var contacts crmv1alpha1.ContactList
	if err := kube.List(ctx, &contacts); err != nil {
		return ctrl.Result{}, err
	}
	metrics := crm.ComputeAccountMetrics(account.Name, deals.Items, contacts.Items)

	actCount, lastAct, err := crm.CountAccountActivities(ctx, ws, string(account.UID), metrics.DealUIDs)
	if err != nil {
		_ = updateAccountCondition(ctx, kube, &account, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read account activities from the database; retrying.")
		return ctrl.Result{}, err
	}

	var lastActMeta *metav1.Time
	if lastAct != nil {
		t := metav1.NewTime(*lastAct)
		lastActMeta = &t
	}
	msg := fmt.Sprintf("%d deals, %d contacts, %d activities.", metrics.DealCount, metrics.ContactCount, actCount)
	ready := meta.FindStatusCondition(account.Status.Conditions, crmv1alpha1.ConditionReady)
	unchanged := account.Status.ObservedGeneration == account.Generation &&
		account.Status.DealCount == metrics.DealCount &&
		account.Status.OpenPipelineCents == metrics.OpenPipelineCents &&
		account.Status.WonRevenueCents == metrics.WonRevenueCents &&
		account.Status.ContactCount == metrics.ContactCount &&
		account.Status.ActivityCount == actCount &&
		sameTime(account.Status.LastActivityAt, lastActMeta) &&
		ready != nil && ready.Status == metav1.ConditionTrue &&
		ready.Reason == "Synced" && ready.Message == msg &&
		ready.ObservedGeneration == account.Generation
	if unchanged {
		return ctrl.Result{}, nil
	}

	account.Status.DealCount = metrics.DealCount
	account.Status.OpenPipelineCents = metrics.OpenPipelineCents
	account.Status.WonRevenueCents = metrics.WonRevenueCents
	account.Status.ContactCount = metrics.ContactCount
	account.Status.ActivityCount = actCount
	account.Status.LastActivityAt = lastActMeta
	account.Status.ObservedGeneration = account.Generation
	meta.SetStatusCondition(&account.Status.Conditions, metav1.Condition{
		Type:               crmv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            msg,
		ObservedGeneration: account.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &account)
}

func updateAccountCondition(ctx context.Context, kube client.Client, account *crmv1alpha1.Account, status metav1.ConditionStatus, reason, message string) error {
	meta.SetStatusCondition(&account.Status.Conditions, metav1.Condition{
		Type:               crmv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: account.Generation,
	})
	return kube.Status().Update(ctx, account)
}

func sameTime(a, b *metav1.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Time.Truncate(time.Microsecond).Equal(b.Time.Truncate(time.Microsecond))
}
