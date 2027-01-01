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

// Package controllers implements watch-driven multicluster reconcilers for
// ServiceComponent, StatusIncident, and MaintenanceWindow.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ComponentUptimeFinalizer holds a ServiceComponent until its Postgres uptime
// rows are deleted.
const ComponentUptimeFinalizer = "statuspage.samples.railgrid.ai/uptime"

// ServiceComponentReconciler reconciles ServiceComponent status (uptime30d,
// uptime90d, activeIncidents) and handles finalizer cleanup of uptime rows.
type ServiceComponentReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupServiceComponents registers the ServiceComponent reconciler on mgr.
func SetupServiceComponents(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("servicecomponent").
			For(&statusv1alpha1.ServiceComponent{}).
			Watches(&statusv1alpha1.StatusIncident{}, incidentToComponentsHandler).
			Complete(&ServiceComponentReconciler{manager: mgr, db: db})
	}
}

// incidentToComponentsHandler is an mchandler.EventHandlerFactory preserving
// clusterName and enqueuing both old and new AffectedComponents on updates.
func incidentToComponentsHandler(clusterName multicluster.ClusterName, _ cluster.Cluster) mchandler.EventHandler {
	return newIncidentToComponentsEventHandler(clusterName)
}

func newIncidentToComponentsEventHandler(clusterName multicluster.ClusterName) mchandler.EventHandler {
	enqueue := func(q workqueue.TypedRateLimitingInterface[mcreconcile.Request], objs ...client.Object) {
		seen := map[string]struct{}{}
		for _, obj := range objs {
			inc, ok := obj.(*statusv1alpha1.StatusIncident)
			if !ok || inc == nil {
				continue
			}
			for _, name := range inc.Spec.AffectedComponents {
				if name == "" {
					continue
				}
				if _, dup := seen[name]; dup {
					continue
				}
				seen[name] = struct{}{}
				q.Add(mcreconcile.Request{
					ClusterName: clusterName,
					Request:     ctrl.Request{NamespacedName: types.NamespacedName{Name: name}},
				})
			}
		}
	}
	return incidentEventHandler{enqueue: enqueue}
}

type incidentEventHandler struct {
	enqueue func(q workqueue.TypedRateLimitingInterface[mcreconcile.Request], objs ...client.Object)
}

func (h incidentEventHandler) Create(_ context.Context, e event.CreateEvent, q workqueue.TypedRateLimitingInterface[mcreconcile.Request]) {
	h.enqueue(q, e.Object)
}

func (h incidentEventHandler) Update(_ context.Context, e event.UpdateEvent, q workqueue.TypedRateLimitingInterface[mcreconcile.Request]) {
	h.enqueue(q, e.ObjectOld, e.ObjectNew)
}

func (h incidentEventHandler) Delete(_ context.Context, e event.DeleteEvent, q workqueue.TypedRateLimitingInterface[mcreconcile.Request]) {
	h.enqueue(q, e.Object)
}

func (h incidentEventHandler) Generic(_ context.Context, e event.GenericEvent, q workqueue.TypedRateLimitingInterface[mcreconcile.Request]) {
	h.enqueue(q, e.Object)
}

// Reconcile brings one ServiceComponent's status and finalizer up to date.
func (r *ServiceComponentReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()
	wsDB := r.db.Workspace(string(req.ClusterName))

	var comp statusv1alpha1.ServiceComponent
	if err := kube.Get(ctx, req.NamespacedName, &comp); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !comp.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&comp, ComponentUptimeFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := statuspage.DeleteComponentUptime(ctx, wsDB, string(comp.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&comp, ComponentUptimeFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &comp)
	}
	if controllerutil.AddFinalizer(&comp, ComponentUptimeFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &comp)
	}

	if err := statuspage.ValidateComponentStatus(statuspage.EffectiveComponentStatus(comp.Spec.Status)); err != nil {
		meta.SetStatusCondition(&comp.Status.Conditions, metav1.Condition{
			Type:               statusv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "InvalidStatus",
			Message:            err.Error(),
			ObservedGeneration: comp.Generation,
		})
		return ctrl.Result{}, kube.Status().Update(ctx, &comp)
	}

	samples, err := statuspage.ListComponentUptime(ctx, wsDB, string(comp.UID), "", 90, time.Now().UTC())
	if err != nil {
		meta.SetStatusCondition(&comp.Status.Conditions, metav1.Condition{
			Type:               statusv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not read daily uptime history; retrying.",
			ObservedGeneration: comp.Generation,
		})
		_ = kube.Status().Update(ctx, &comp)
		return ctrl.Result{}, err
	}
	stats := statuspage.ComputeUptimeStats(samples, time.Now().UTC())

	var incidents statusv1alpha1.StatusIncidentList
	if err := kube.List(ctx, &incidents); err != nil {
		return ctrl.Result{}, err
	}
	var activeCount int32
	for _, inc := range incidents.Items {
		if statuspage.EffectiveIncidentStatus(inc.Spec.Status) == statusv1alpha1.IncidentResolved {
			continue
		}
		for _, affected := range inc.Spec.AffectedComponents {
			if affected == comp.Name {
				activeCount++
				break
			}
		}
	}

	ready := meta.FindStatusCondition(comp.Status.Conditions, statusv1alpha1.ConditionReady)
	unchanged := comp.Status.ObservedGeneration == comp.Generation &&
		comp.Status.Uptime30d == stats.Uptime30d &&
		comp.Status.Uptime90d == stats.Uptime90d &&
		comp.Status.ActiveIncidents == activeCount &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	comp.Status.Uptime30d = stats.Uptime30d
	comp.Status.Uptime90d = stats.Uptime90d
	comp.Status.ActiveIncidents = activeCount
	comp.Status.ObservedGeneration = comp.Generation
	meta.SetStatusCondition(&comp.Status.Conditions, metav1.Condition{
		Type:               statusv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("Status %s, 90d uptime %s, %d active incident(s).", statuspage.EffectiveComponentStatus(comp.Spec.Status), stats.Uptime90d, activeCount),
		ObservedGeneration: comp.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &comp)
}
