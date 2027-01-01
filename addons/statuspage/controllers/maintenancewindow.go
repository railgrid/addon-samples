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
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
)

// MaintenanceWindowReconciler validates MaintenanceWindow specs and reports
// readiness in status.
type MaintenanceWindowReconciler struct {
	manager mcmanager.Manager
}

// SetupMaintenanceWindows registers the MaintenanceWindow reconciler on mgr.
func SetupMaintenanceWindows() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("maintenancewindow").
			For(&statusv1alpha1.MaintenanceWindow{}).
			Complete(&MaintenanceWindowReconciler{manager: mgr})
	}
}

// Reconcile validates one MaintenanceWindow and updates its status.
func (r *MaintenanceWindowReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()

	var mw statusv1alpha1.MaintenanceWindow
	if err := kube.Get(ctx, req.NamespacedName, &mw); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !mw.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	st := statuspage.EffectiveMaintenanceStatus(mw.Spec.Status)
	if err := statuspage.ValidateMaintenanceStatus(st); err != nil {
		return r.updateCondition(ctx, kube, &mw, metav1.ConditionFalse, "InvalidStatus", err.Error())
	}
	if !mw.Spec.ScheduledEnd.After(mw.Spec.ScheduledStart.Time) {
		return r.updateCondition(ctx, kube, &mw, metav1.ConditionFalse, "InvalidWindow", "scheduledEnd must be after scheduledStart.")
	}
	ready := meta.FindStatusCondition(mw.Status.Conditions, statusv1alpha1.ConditionReady)
	if mw.Status.ObservedGeneration == mw.Generation && ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}
	msg := fmt.Sprintf("Maintenance window %s.", st)
	return r.updateCondition(ctx, kube, &mw, metav1.ConditionTrue, "Scheduled", msg)
}

func (r *MaintenanceWindowReconciler) updateCondition(
	ctx context.Context,
	kube client.Client,
	mw *statusv1alpha1.MaintenanceWindow,
	status metav1.ConditionStatus,
	reason, message string,
) (ctrl.Result, error) {
	mw.Status.ObservedGeneration = mw.Generation
	meta.SetStatusCondition(&mw.Status.Conditions, metav1.Condition{
		Type:               statusv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: mw.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, mw)
}
