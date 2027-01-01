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

// Package controllers holds the onboarding add-on's reconcilers.
package controllers

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/onboarding"
)

// PlanFinalizer holds an OnboardingPlan until cleanup completes.
const PlanFinalizer = "onboarding.samples.railgrid.ai/plan"

// PlanReconciler computes template task counts and roll-up journey completion
// metrics on OnboardingPlan.Status.
type PlanReconciler struct {
	manager mcmanager.Manager
}

// SetupPlans registers the OnboardingPlan reconciler on mgr.
func SetupPlans() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("onboardingplan").
			For(&onboardingv1alpha1.OnboardingPlan{}).
			Watches(&onboardingv1alpha1.OnboardingJourney{}, mchandler.EnqueueRequestsFromMapFunc(
				func(_ context.Context, obj client.Object) []reconcile.Request {
					j, ok := obj.(*onboardingv1alpha1.OnboardingJourney)
					if !ok || j.Spec.PlanRef == "" {
						return nil
					}
					return []reconcile.Request{{NamespacedName: client.ObjectKey{Name: j.Spec.PlanRef}}}
				},
			)).
			Complete(&PlanReconciler{manager: mgr})
	}
}

func (r *PlanReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	ws, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := ws.GetClient()

	var plan onboardingv1alpha1.OnboardingPlan
	if err := kube.Get(ctx, req.NamespacedName, &plan); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !plan.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&plan, PlanFinalizer) {
			return ctrl.Result{}, nil
		}
		controllerutil.RemoveFinalizer(&plan, PlanFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &plan)
	}
	if controllerutil.AddFinalizer(&plan, PlanFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &plan)
	}

	var requiredCount int32
	for _, t := range plan.Spec.Tasks {
		if t.Required {
			requiredCount++
		}
	}
	var journeys onboardingv1alpha1.OnboardingJourneyList
	if err := kube.List(ctx, &journeys); err != nil {
		return ctrl.Result{}, err
	}
	var journeyCount, activeCount int32
	var bps []int64
	for _, j := range journeys.Items {
		if j.Spec.PlanRef != plan.Name {
			continue
		}
		journeyCount++
		if j.Spec.State == "active" || j.Spec.State == "planned" || j.Spec.State == "" {
			activeCount++
		}
		bps = append(bps, j.Status.ProgressBps)
	}
	avgBps := onboarding.AvgBps(bps)
	taskCount := int32(len(plan.Spec.Tasks))
	ready := meta.FindStatusCondition(plan.Status.Conditions, onboardingv1alpha1.ConditionReady)
	if plan.Status.ObservedGeneration == plan.Generation &&
		plan.Status.TaskCount == taskCount &&
		plan.Status.RequiredCount == requiredCount &&
		plan.Status.JourneyCount == journeyCount &&
		plan.Status.ActiveJourneyCount == activeCount &&
		plan.Status.AvgCompletionBps == avgBps &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	plan.Status.ObservedGeneration = plan.Generation
	plan.Status.TaskCount = taskCount
	plan.Status.RequiredCount = requiredCount
	plan.Status.JourneyCount = journeyCount
	plan.Status.ActiveJourneyCount = activeCount
	plan.Status.AvgCompletionBps = avgBps
	meta.SetStatusCondition(&plan.Status.Conditions, metav1.Condition{
		Type:               onboardingv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Ready",
		Message:            fmt.Sprintf("%d tasks (%d required), %d active journeys.", taskCount, requiredCount, activeCount),
		ObservedGeneration: plan.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &plan)
}
