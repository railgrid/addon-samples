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
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// DealReconciler validates accountRef, tracks stageEnteredAt & daysInStage,
// counts logged activities, and deletes crm_activities rows on Deal deletion.
type DealReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupDeals registers DealReconciler on mgr watching Deal and Account.
func SetupDeals(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		mapAccountToDeals := func(name multicluster.ClusterName, cl cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
			return mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
				accountName := obj.GetName()
				var deals crmv1alpha1.DealList
				if err := cl.GetClient().List(ctx, &deals); err != nil {
					return nil
				}
				var reqs []reconcile.Request
				for _, d := range deals.Items {
					if d.Spec.AccountRef == accountName {
						reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Name: d.Name}})
					}
				}
				return reqs
			})(name, cl)
		}
		return mcbuilder.ControllerManagedBy(mgr).
			Named("deal").
			For(&crmv1alpha1.Deal{}).
			Watches(&crmv1alpha1.Account{}, mapAccountToDeals).
			Complete(&DealReconciler{manager: mgr, db: db})
	}
}

func (r *DealReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	return ReconcileDeal(ctx, wsCluster.GetClient(), r.db.Workspace(string(req.ClusterName)), req.NamespacedName, time.Now().UTC())
}

// ReconcileDeal executes a single idempotent reconciliation pass for a Deal.
func ReconcileDeal(ctx context.Context, kube client.Client, ws database.Workspace, key types.NamespacedName, now time.Time) (ctrl.Result, error) {
	var deal crmv1alpha1.Deal
	if err := kube.Get(ctx, key, &deal); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !deal.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&deal, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := crm.DeleteEntityActivities(ctx, ws, crm.EntityKindDeal, string(deal.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&deal, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &deal)
	}

	updatedMeta := controllerutil.AddFinalizer(&deal, Finalizer)
	lastStage := deal.Annotations[crmv1alpha1.AnnotationLastStage]
	if lastStage != deal.Spec.Stage {
		if deal.Annotations == nil {
			deal.Annotations = map[string]string{}
		}
		deal.Annotations[crmv1alpha1.AnnotationLastStage] = deal.Spec.Stage
		updatedMeta = true
	}
	if updatedMeta {
		return ctrl.Result{}, kube.Update(ctx, &deal)
	}

	var account crmv1alpha1.Account
	accountErr := kube.Get(ctx, types.NamespacedName{Name: deal.Spec.AccountRef}, &account)
	condStatus := metav1.ConditionTrue
	reason := "Synced"
	message := ""
	if accountErr != nil {
		if !apierrors.IsNotFound(accountErr) {
			return ctrl.Result{}, accountErr
		}
		condStatus = metav1.ConditionFalse
		reason = "AccountNotFound"
		message = fmt.Sprintf("Referenced account %q does not exist.", deal.Spec.AccountRef)
	}

	actCount, lastAct, err := crm.CountActivities(ctx, ws, crm.EntityKindDeal, string(deal.UID))
	if err != nil {
		meta.SetStatusCondition(&deal.Status.Conditions, metav1.Condition{
			Type:               crmv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not read deal activities from the database; retrying.",
			ObservedGeneration: deal.Generation,
		})
		_ = kube.Status().Update(ctx, &deal)
		return ctrl.Result{}, err
	}

	entered := deal.Status.StageEnteredAt
	if entered == nil || entered.IsZero() {
		if !deal.CreationTimestamp.IsZero() {
			t := metav1.NewTime(deal.CreationTimestamp.UTC())
			entered = &t
		} else {
			t := metav1.NewTime(now.UTC())
			entered = &t
		}
	}
	enteredTime := entered.Time
	daysInStage := crm.DaysSince(&enteredTime, now)

	var lastActMeta *metav1.Time
	if lastAct != nil {
		t := metav1.NewTime(*lastAct)
		lastActMeta = &t
	}
	if condStatus == metav1.ConditionTrue {
		message = fmt.Sprintf("Stage %s (%dd), %d activities.", crm.StageLabel(deal.Spec.Stage), daysInStage, actCount)
	}

	ready := meta.FindStatusCondition(deal.Status.Conditions, crmv1alpha1.ConditionReady)
	unchanged := deal.Status.ObservedGeneration == deal.Generation &&
		deal.Status.DaysInStage == daysInStage &&
		sameTime(deal.Status.StageEnteredAt, entered) &&
		deal.Status.ActivityCount == actCount &&
		sameTime(deal.Status.LastActivityAt, lastActMeta) &&
		ready != nil && ready.Status == condStatus &&
		ready.Reason == reason && ready.Message == message &&
		ready.ObservedGeneration == deal.Generation
	if unchanged {
		return ctrl.Result{}, nil
	}

	deal.Status.StageEnteredAt = entered
	deal.Status.DaysInStage = daysInStage
	deal.Status.ActivityCount = actCount
	deal.Status.LastActivityAt = lastActMeta
	deal.Status.ObservedGeneration = deal.Generation
	meta.SetStatusCondition(&deal.Status.Conditions, metav1.Condition{
		Type:               crmv1alpha1.ConditionReady,
		Status:             condStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: deal.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &deal)
}
