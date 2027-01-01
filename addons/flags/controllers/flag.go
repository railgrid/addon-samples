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

// Package controllers holds the flags add-on's reconcilers. They run over
// every workspace that bound the add-on, acting as the add-on.
package controllers

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	flagsv1alpha1 "github.com/railgrid/addon-samples/addons/flags/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/flags/evaluate"
)

// FlagReconciler computes each Flag's derived status and Ready condition.
type FlagReconciler struct {
	manager mcmanager.Manager
}

// SetupFlags registers the Flag reconciler on mgr.
func SetupFlags(mgr mcmanager.Manager) error {
	return mcbuilder.ControllerManagedBy(mgr).
		Named("flags-flag").
		For(&flagsv1alpha1.Flag{}).
		Complete(&FlagReconciler{manager: mgr})
}

// Reconcile brings one Flag's status in sync with its spec. The request names
// the workspace the Flag lives in.
func (r *FlagReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	client := workspace.GetClient()

	var flag flagsv1alpha1.Flag
	if err := client.Get(ctx, req.NamespacedName, &flag); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	activeEnvs := evaluate.ActiveEnvironments(&flag)
	reason := "Reconciled"
	message := fmt.Sprintf("Flag %q ready across %d active environment(s)", flag.Spec.Key, activeEnvs)
	if flag.Spec.KillSwitch {
		reason = "KillSwitchActive"
		message = fmt.Sprintf("Kill switch active for flag %q; all evaluations return false", flag.Spec.Key)
	}

	existing := meta.FindStatusCondition(flag.Status.Conditions, flagsv1alpha1.ConditionReady)
	if flag.Status.ActiveEnvironments == activeEnvs &&
		flag.Status.ObservedGeneration == flag.Generation &&
		existing != nil &&
		existing.Status == metav1.ConditionTrue &&
		existing.Reason == reason &&
		existing.Message == message &&
		existing.ObservedGeneration == flag.Generation {
		return ctrl.Result{}, nil
	}

	flag.Status.ActiveEnvironments = activeEnvs
	flag.Status.ObservedGeneration = flag.Generation
	meta.SetStatusCondition(&flag.Status.Conditions, metav1.Condition{
		Type:               flagsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: flag.Generation,
	})
	return ctrl.Result{}, client.Status().Update(ctx, &flag)
}
