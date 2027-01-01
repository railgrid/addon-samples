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

// Package controllers holds the experiments add-on's reconcilers.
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
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	ctrlhandler "sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/experiments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds an Experiment until its event and rollup rows are deleted
// from PostgreSQL, guaranteeing rows never outlive the object.
const Finalizer = "experiments.samples.railgrid.ai/events"

// ExperimentReconciler manages the finalizer, cleans up DB rows on deletion,
// and keeps live statistical summary fields in Experiment.Status.
type ExperimentReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupExperiments registers the Experiment reconciler on mgr.
func SetupExperiments(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("experiment").
			For(&experimentsv1alpha1.Experiment{}).
			Complete(&ExperimentReconciler{manager: mgr, db: db})
	}
}

// Reconcile synchronizes one Experiment's finalizer, cleanup, and status.
func (r *ExperimentReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var exp experimentsv1alpha1.Experiment
	if err := kube.Get(ctx, req.NamespacedName, &exp); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !exp.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&exp, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := experiments.DeleteExperimentRows(ctx, ws, string(exp.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&exp, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &exp)
	}

	if controllerutil.AddFinalizer(&exp, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &exp)
	}

	results, err := experiments.ComputeResults(ctx, ws, &exp)
	if err != nil {
		_ = setExperimentStatus(ctx, kube, &exp, nil, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read experiment rollups; retrying.")
		return ctrl.Result{}, err
	}

	ready := meta.FindStatusCondition(exp.Status.Conditions, experimentsv1alpha1.ConditionReady)
	unchanged := exp.Status.ObservedGeneration == exp.Generation &&
		exp.Status.TotalExposures == results.TotalExposures &&
		exp.Status.TotalConversions == results.TotalConversions &&
		exp.Status.BestLiftPct == results.BestLiftPct &&
		exp.Status.PValue == results.PValue &&
		exp.Status.Significant == results.Significant &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	msg := fmt.Sprintf("%d exposures, %d conversions, lift %s (p=%s).", results.TotalExposures, results.TotalConversions, results.BestLiftPct, results.PValue)
	return ctrl.Result{}, setExperimentStatus(ctx, kube, &exp, results, metav1.ConditionTrue, "Reconciled", msg)
}

func setExperimentStatus(ctx context.Context, kube client.Client, exp *experimentsv1alpha1.Experiment, results *experiments.ExperimentResults, status metav1.ConditionStatus, reason, message string) error {
	if status == metav1.ConditionTrue && results != nil {
		exp.Status.ObservedGeneration = exp.Generation
		exp.Status.TotalExposures = results.TotalExposures
		exp.Status.TotalConversions = results.TotalConversions
		exp.Status.BestLiftPct = results.BestLiftPct
		exp.Status.PValue = results.PValue
		exp.Status.Significant = results.Significant
	}
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:               experimentsv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: exp.Generation,
	})
	return kube.Status().Update(ctx, exp)
}

// MetricDefinitionReconciler counts how many experiments reference each metric.
type MetricDefinitionReconciler struct {
	manager mcmanager.Manager
}

// SetupMetrics registers the MetricDefinition reconciler on mgr.
func SetupMetrics() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("metricdefinition").
			For(&experimentsv1alpha1.MetricDefinition{}).
			Watches(
				&experimentsv1alpha1.Experiment{},
				func(clusterName multicluster.ClusterName, cl cluster.Cluster) ctrlhandler.TypedEventHandler[client.Object, mcreconcile.Request] {
					return ctrlhandler.TypedEnqueueRequestsFromMapFunc(func(ctx context.Context, _ client.Object) []mcreconcile.Request {
						var metrics experimentsv1alpha1.MetricDefinitionList
						if err := cl.GetClient().List(ctx, &metrics); err != nil {
							return nil
						}
						reqs := make([]mcreconcile.Request, 0, len(metrics.Items))
						for _, m := range metrics.Items {
							reqs = append(reqs, mcreconcile.Request{
								ClusterName: clusterName,
								Request:     reconcile.Request{NamespacedName: types.NamespacedName{Name: m.Name}},
							})
						}
						return reqs
					})
				},
			).
			Complete(&MetricDefinitionReconciler{manager: mgr})
	}
}

// Reconcile aggregates experiment reference counts into MetricDefinition.Status.
func (r *MetricDefinitionReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var metric experimentsv1alpha1.MetricDefinition
	if err := kube.Get(ctx, req.NamespacedName, &metric); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !metric.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	var exps experimentsv1alpha1.ExperimentList
	if err := kube.List(ctx, &exps); err != nil {
		return ctrl.Result{}, err
	}
	var count int32
	for _, exp := range exps.Items {
		if exp.Spec.PrimaryMetricRef == metric.Name {
			count++
			continue
		}
		matched := false
		for _, sec := range exp.Spec.SecondaryMetricRefs {
			if sec == metric.Name {
				count++
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		for _, guard := range exp.Spec.GuardrailMetricRefs {
			if guard == metric.Name {
				count++
				break
			}
		}
	}

	ready := meta.FindStatusCondition(metric.Status.Conditions, experimentsv1alpha1.ConditionReady)
	if metric.Status.ObservedGeneration == metric.Generation &&
		metric.Status.ExperimentCount == count &&
		ready != nil && ready.Status == metav1.ConditionTrue {
		return ctrl.Result{}, nil
	}

	metric.Status.ObservedGeneration = metric.Generation
	metric.Status.ExperimentCount = count
	label := "experiments"
	if count == 1 {
		label = "experiment"
	}
	meta.SetStatusCondition(&metric.Status.Conditions, metav1.Condition{
		Type:               experimentsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("Referenced by %d %s.", count, label),
		ObservedGeneration: metric.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &metric)
}
