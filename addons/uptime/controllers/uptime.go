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

// Package controllers holds the uptime add-on's watch-driven multicluster
// reconcilers. Zero goroutine loops or polling tickers are used.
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

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/uptime"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ChecksFinalizer holds an UptimeMonitor until its uptime_checks rows are removed.
const ChecksFinalizer = "uptime.samples.railgrid.ai/checks"

// UptimeMonitorReconciler manages the finalizer and derives rolling status from
// uptime_checks, referencing AlertPolicy, and active MaintenanceWindows.
type UptimeMonitorReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupUptimeMonitors registers the UptimeMonitor reconciler on mgr.
func SetupUptimeMonitors(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("uptimemonitor").
			For(&uptimev1alpha1.UptimeMonitor{}).
			Watches(&uptimev1alpha1.AlertPolicy{}, mapAlertPolicyToMonitors()).
			Watches(&uptimev1alpha1.MaintenanceWindow{}, mapMaintenanceWindowToMonitors()).
			Complete(&UptimeMonitorReconciler{manager: mgr, db: db})
	}
}

func mapAlertPolicyToMonitors() mchandler.EventHandlerFunc {
	return func(clusterName multicluster.ClusterName, cl cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
		return mchandler.TypedEnqueueRequestsFromMapFuncWithClusterPreservation(
			func(ctx context.Context, obj client.Object) []mcreconcile.Request {
				var list uptimev1alpha1.UptimeMonitorList
				if err := cl.GetClient().List(ctx, &list); err != nil {
					return nil
				}
				var reqs []mcreconcile.Request
				for i := range list.Items {
					if list.Items[i].Spec.AlertPolicyRef == obj.GetName() {
						reqs = append(reqs, mcreconcile.Request{
							ClusterName: clusterName,
							Request:     reconcile.Request{NamespacedName: types.NamespacedName{Name: list.Items[i].Name}},
						})
					}
				}
				return reqs
			},
		)
	}
}

func mapMaintenanceWindowToMonitors() mchandler.EventHandlerFunc {
	return func(clusterName multicluster.ClusterName, cl cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
		return mchandler.TypedEnqueueRequestsFromMapFuncWithClusterPreservation(
			func(ctx context.Context, obj client.Object) []mcreconcile.Request {
				mw, ok := obj.(*uptimev1alpha1.MaintenanceWindow)
				if !ok {
					return nil
				}
				var list uptimev1alpha1.UptimeMonitorList
				if err := cl.GetClient().List(ctx, &list); err != nil {
					return nil
				}
				matchAll := len(mw.Spec.MonitorRefs) == 0
				refSet := make(map[string]bool, len(mw.Spec.MonitorRefs))
				for _, ref := range mw.Spec.MonitorRefs {
					refSet[ref] = true
				}
				var reqs []mcreconcile.Request
				for i := range list.Items {
					if matchAll || refSet[list.Items[i].Name] {
						reqs = append(reqs, mcreconcile.Request{
							ClusterName: clusterName,
							Request:     reconcile.Request{NamespacedName: types.NamespacedName{Name: list.Items[i].Name}},
						})
					}
				}
				return reqs
			},
		)
	}
}

func (r *UptimeMonitorReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var monitor uptimev1alpha1.UptimeMonitor
	if err := kube.Get(ctx, req.NamespacedName, &monitor); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !monitor.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&monitor, ChecksFinalizer) {
			return ctrl.Result{}, nil
		}
		if _, err := uptime.DeleteChecksByMonitor(ctx, rows, string(monitor.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&monitor, ChecksFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &monitor)
	}
	if controllerutil.AddFinalizer(&monitor, ChecksFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &monitor)
	}

	if err := uptime.ValidateCheckType(monitor.Spec.CheckType); err != nil {
		meta.SetStatusCondition(&monitor.Status.Conditions, metav1.Condition{
			Type:               uptimev1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "InvalidSpec",
			Message:            err.Error(),
			ObservedGeneration: monitor.Generation,
		})
		monitor.Status.ObservedGeneration = monitor.Generation
		return ctrl.Result{}, kube.Status().Update(ctx, &monitor)
	}

	var policy *uptimev1alpha1.AlertPolicy
	if monitor.Spec.AlertPolicyRef != "" {
		var p uptimev1alpha1.AlertPolicy
		if err := kube.Get(ctx, types.NamespacedName{Name: monitor.Spec.AlertPolicyRef}, &p); err == nil {
			policy = &p
		}
	}

	var windows uptimev1alpha1.MaintenanceWindowList
	if err := kube.List(ctx, &windows); err != nil {
		return ctrl.Result{}, err
	}
	now := time.Now().UTC()
	inMaint := uptime.IsMonitorInMaintenance(windows.Items, monitor.Name, now)

	checks, err := uptime.ListChecksSince(ctx, rows, string(monitor.UID), now.Add(-30*24*time.Hour), 2000)
	if err != nil {
		meta.SetStatusCondition(&monitor.Status.Conditions, metav1.Condition{
			Type:               uptimev1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Unable to read check history from the database; retrying.",
			ObservedGeneration: monitor.Generation,
		})
		_ = kube.Status().Update(ctx, &monitor)
		return ctrl.Result{}, err
	}

	derived := uptime.DeriveMetrics(&monitor, checks, policy, inMaint, now)
	monitor.Status.State = derived.State
	monitor.Status.Uptime24h = derived.Uptime24h
	monitor.Status.Uptime30d = derived.Uptime30d
	monitor.Status.P50LatencyMs = derived.P50LatencyMs
	monitor.Status.P95LatencyMs = derived.P95LatencyMs
	monitor.Status.LastStatusCode = derived.LastStatusCode
	monitor.Status.LastCheckedAt = derived.LastCheckedAt
	monitor.Status.ConsecutiveFailures = derived.ConsecutiveFailures
	monitor.Status.SSLDaysRemaining = derived.SSLDaysRemaining
	monitor.Status.Acknowledged = derived.Acknowledged
	monitor.Status.ObservedGeneration = monitor.Generation
	meta.SetStatusCondition(&monitor.Status.Conditions, metav1.Condition{
		Type:               uptimev1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("State is %s (%d checks in 30d window).", derived.State, len(checks)),
		ObservedGeneration: monitor.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &monitor)
}

// AlertPolicyReconciler counts referencing monitors and currently firing alerts.
type AlertPolicyReconciler struct {
	manager mcmanager.Manager
}

// SetupAlertPolicies registers the AlertPolicy reconciler on mgr.
func SetupAlertPolicies() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("alertpolicy").
			For(&uptimev1alpha1.AlertPolicy{}).
			Watches(&uptimev1alpha1.UptimeMonitor{}, mapMonitorToAlertPolicy()).
			Watches(&uptimev1alpha1.MaintenanceWindow{}, mapMaintenanceWindowToAlertPolicies()).
			Complete(&AlertPolicyReconciler{manager: mgr})
	}
}

func mapMonitorToAlertPolicy() mchandler.EventHandlerFunc {
	return func(clusterName multicluster.ClusterName, _ cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
		return mchandler.TypedEnqueueRequestsFromMapFuncWithClusterPreservation(
			func(_ context.Context, obj client.Object) []mcreconcile.Request {
				m, ok := obj.(*uptimev1alpha1.UptimeMonitor)
				if !ok || m.Spec.AlertPolicyRef == "" {
					return nil
				}
				return []mcreconcile.Request{{
					ClusterName: clusterName,
					Request:     reconcile.Request{NamespacedName: types.NamespacedName{Name: m.Spec.AlertPolicyRef}},
				}}
			},
		)
	}
}

func mapMaintenanceWindowToAlertPolicies() mchandler.EventHandlerFunc {
	return func(clusterName multicluster.ClusterName, cl cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
		return mchandler.TypedEnqueueRequestsFromMapFuncWithClusterPreservation(
			func(ctx context.Context, _ client.Object) []mcreconcile.Request {
				var list uptimev1alpha1.AlertPolicyList
				if err := cl.GetClient().List(ctx, &list); err != nil {
					return nil
				}
				reqs := make([]mcreconcile.Request, 0, len(list.Items))
				for i := range list.Items {
					reqs = append(reqs, mcreconcile.Request{
						ClusterName: clusterName,
						Request:     reconcile.Request{NamespacedName: types.NamespacedName{Name: list.Items[i].Name}},
					})
				}
				return reqs
			},
		)
	}
}

func (r *AlertPolicyReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()

	var policy uptimev1alpha1.AlertPolicy
	if err := kube.Get(ctx, req.NamespacedName, &policy); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var monitors uptimev1alpha1.UptimeMonitorList
	if err := kube.List(ctx, &monitors); err != nil {
		return ctrl.Result{}, err
	}
	var windows uptimev1alpha1.MaintenanceWindowList
	if err := kube.List(ctx, &windows); err != nil {
		return ctrl.Result{}, err
	}

	now := time.Now().UTC()
	var monitorCount, firingCount int
	for i := range monitors.Items {
		m := &monitors.Items[i]
		if m.Spec.AlertPolicyRef != policy.Name {
			continue
		}
		monitorCount++
		if uptime.IsFiring(m, uptime.IsMonitorInMaintenance(windows.Items, m.Name, now)) {
			firingCount++
		}
	}

	if policy.Status.ObservedGeneration == policy.Generation &&
		policy.Status.MonitorCount == monitorCount &&
		policy.Status.FiringCount == firingCount &&
		meta.IsStatusConditionTrue(policy.Status.Conditions, uptimev1alpha1.ConditionReady) {
		return ctrl.Result{}, nil
	}

	policy.Status.MonitorCount = monitorCount
	policy.Status.FiringCount = firingCount
	policy.Status.ObservedGeneration = policy.Generation
	meta.SetStatusCondition(&policy.Status.Conditions, metav1.Condition{
		Type:               uptimev1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d monitors attached, %d firing.", monitorCount, firingCount),
		ObservedGeneration: policy.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &policy)
}

// MaintenanceWindowReconciler validates window time bounds and updates Ready status.
type MaintenanceWindowReconciler struct {
	manager mcmanager.Manager
}

// SetupMaintenanceWindows registers the MaintenanceWindow reconciler on mgr.
func SetupMaintenanceWindows() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("maintenancewindow").
			For(&uptimev1alpha1.MaintenanceWindow{}).
			Complete(&MaintenanceWindowReconciler{manager: mgr})
	}
}

func (r *MaintenanceWindowReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	wsCluster, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := wsCluster.GetClient()

	var mw uptimev1alpha1.MaintenanceWindow
	if err := kube.Get(ctx, req.NamespacedName, &mw); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	condStatus := metav1.ConditionTrue
	reason := "Reconciled"
	message := fmt.Sprintf("Maintenance window is %s.", mw.Spec.Status)
	if !mw.Spec.EndsAt.After(mw.Spec.StartsAt.Time) {
		condStatus = metav1.ConditionFalse
		reason = "InvalidTimeRange"
		message = "endsAt must be after startsAt."
	}

	mw.Status.ObservedGeneration = mw.Generation
	meta.SetStatusCondition(&mw.Status.Conditions, metav1.Condition{
		Type:               uptimev1alpha1.ConditionReady,
		Status:             condStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: mw.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &mw)
}
