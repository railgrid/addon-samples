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
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
)

// ContactReconciler validates that each Contact's accountRef exists and keeps
// status.accountDisplayName synchronized with the parent Account.
type ContactReconciler struct {
	manager mcmanager.Manager
}

// SetupContacts registers ContactReconciler on mgr watching Contact and Account.
func SetupContacts() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		mapAccountToContacts := func(name multicluster.ClusterName, cl cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
			return mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
				accountName := obj.GetName()
				var contacts crmv1alpha1.ContactList
				if err := cl.GetClient().List(ctx, &contacts); err != nil {
					return nil
				}
				var reqs []reconcile.Request
				for _, c := range contacts.Items {
					if c.Spec.AccountRef == accountName {
						reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Name: c.Name}})
					}
				}
				return reqs
			})(name, cl)
		}
		return mcbuilder.ControllerManagedBy(mgr).
			Named("contact").
			For(&crmv1alpha1.Contact{}).
			Watches(&crmv1alpha1.Account{}, mapAccountToContacts).
			Complete(&ContactReconciler{manager: mgr})
	}
}

func (r *ContactReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	return ReconcileContact(ctx, wsCluster.GetClient(), req.NamespacedName)
}

// ReconcileContact executes a single idempotent reconciliation pass for a Contact.
func ReconcileContact(ctx context.Context, kube client.Client, key types.NamespacedName) (ctrl.Result, error) {
	var contact crmv1alpha1.Contact
	if err := kube.Get(ctx, key, &contact); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !contact.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	var account crmv1alpha1.Account
	err := kube.Get(ctx, types.NamespacedName{Name: contact.Spec.AccountRef}, &account)
	var displayName string
	condStatus := metav1.ConditionTrue
	reason := "Synced"
	message := ""
	if err != nil {
		if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
		condStatus = metav1.ConditionFalse
		reason = "AccountNotFound"
		message = fmt.Sprintf("Referenced account %q does not exist.", contact.Spec.AccountRef)
	} else {
		displayName = account.Spec.DisplayName
		message = fmt.Sprintf("Linked to account %s.", displayName)
	}

	ready := meta.FindStatusCondition(contact.Status.Conditions, crmv1alpha1.ConditionReady)
	unchanged := contact.Status.ObservedGeneration == contact.Generation &&
		contact.Status.AccountDisplayName == displayName &&
		ready != nil && ready.Status == condStatus &&
		ready.Reason == reason && ready.Message == message &&
		ready.ObservedGeneration == contact.Generation
	if unchanged {
		return ctrl.Result{}, nil
	}

	contact.Status.AccountDisplayName = displayName
	contact.Status.ObservedGeneration = contact.Generation
	meta.SetStatusCondition(&contact.Status.Conditions, metav1.Condition{
		Type:               crmv1alpha1.ConditionReady,
		Status:             condStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: contact.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &contact)
}
