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

// Package controllers holds the scheduler add-on's reconcilers.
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
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	schedulerv1alpha1 "github.com/railgrid/addon-samples/addons/scheduler/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/scheduler/scheduler"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds an EventType until its rows in scheduler_bookings are deleted.
const Finalizer = "scheduler.samples.railgrid.ai/bookings"

// EventTypeReconciler manages booking finalization and EventType status metrics.
type EventTypeReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupEventTypes registers the EventType reconciler on mgr.
func SetupEventTypes(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("eventtype").
			For(&schedulerv1alpha1.EventType{}).
			Watches(&schedulerv1alpha1.AvailabilitySchedule{}, func(name multicluster.ClusterName, c cluster.Cluster) mchandler.EventHandler {
				return mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []ctrl.Request {
					var list schedulerv1alpha1.EventTypeList
					if err := c.GetClient().List(ctx, &list); err != nil {
						return nil
					}
					var reqs []ctrl.Request
					for i := range list.Items {
						if list.Items[i].Spec.ScheduleRef == obj.GetName() {
							reqs = append(reqs, ctrl.Request{
								NamespacedName: types.NamespacedName{Name: list.Items[i].Name},
							})
						}
					}
					return reqs
				})(name, c)
			}).
			Complete(&EventTypeReconciler{manager: mgr, db: db})
	}
}

func (r *EventTypeReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var et schedulerv1alpha1.EventType
	if err := kube.Get(ctx, req.NamespacedName, &et); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !et.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&et, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := scheduler.DeleteEventTypeRows(ctx, rows, string(et.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&et, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &et)
	}
	if controllerutil.AddFinalizer(&et, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &et)
	}

	stats, err := scheduler.EventTypeStats(ctx, rows, string(et.UID), time.Now().UTC())
	if err != nil {
		_ = setEventTypeStatus(ctx, kube, &et, stats, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read booking counts from Postgres; retrying.")
		return ctrl.Result{}, err
	}

	status := metav1.ConditionTrue
	reason := "Ready"
	msg := fmt.Sprintf("%d upcoming, %d total bookings (%d cancelled).", stats.Upcoming, stats.Total, stats.Cancelled)

	if et.Spec.ScheduleRef != "" {
		var sched schedulerv1alpha1.AvailabilitySchedule
		if err := kube.Get(ctx, types.NamespacedName{Name: et.Spec.ScheduleRef}, &sched); err != nil {
			if apierrors.IsNotFound(err) {
				status = metav1.ConditionFalse
				reason = "ScheduleNotFound"
				msg = fmt.Sprintf("Referenced AvailabilitySchedule %q was not found.", et.Spec.ScheduleRef)
			} else {
				return ctrl.Result{}, err
			}
		}
	}

	ready := meta.FindStatusCondition(et.Status.Conditions, schedulerv1alpha1.ConditionReady)
	unchanged := et.Status.ObservedGeneration == et.Generation &&
		et.Status.UpcomingBookings == stats.Upcoming &&
		et.Status.TotalBookings == stats.Total &&
		et.Status.CancelledCount == stats.Cancelled &&
		ready != nil && ready.Status == status && ready.Reason == reason && ready.Message == msg
	if unchanged {
		return ctrl.Result{}, nil
	}

	return ctrl.Result{}, setEventTypeStatus(ctx, kube, &et, stats, status, reason, msg)
}

func setEventTypeStatus(
	ctx context.Context,
	kube client.Client,
	et *schedulerv1alpha1.EventType,
	stats scheduler.BookingStats,
	status metav1.ConditionStatus,
	reason, message string,
) error {
	et.Status.ObservedGeneration = et.Generation
	et.Status.UpcomingBookings = stats.Upcoming
	et.Status.TotalBookings = stats.Total
	et.Status.CancelledCount = stats.Cancelled
	meta.SetStatusCondition(&et.Status.Conditions, metav1.Condition{
		Type:               schedulerv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: et.Generation,
	})
	return kube.Status().Update(ctx, et)
}

// AvailabilityScheduleReconciler computes weeklyHours and eventTypeCount for
// every AvailabilitySchedule in each bound workspace.
type AvailabilityScheduleReconciler struct {
	manager mcmanager.Manager
}

// SetupSchedules registers the AvailabilitySchedule reconciler on mgr.
func SetupSchedules() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("availabilityschedule").
			For(&schedulerv1alpha1.AvailabilitySchedule{}).
			Watches(&schedulerv1alpha1.EventType{}, mchandler.EnqueueRequestsFromMapFunc(
				func(ctx context.Context, obj client.Object) []ctrl.Request {
					et, ok := obj.(*schedulerv1alpha1.EventType)
					if !ok || et.Spec.ScheduleRef == "" {
						return nil
					}
					return []ctrl.Request{{
						NamespacedName: types.NamespacedName{Name: et.Spec.ScheduleRef},
					}}
				},
			)).
			Complete(&AvailabilityScheduleReconciler{manager: mgr})
	}
}

func (r *AvailabilityScheduleReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var sched schedulerv1alpha1.AvailabilitySchedule
	if err := kube.Get(ctx, req.NamespacedName, &sched); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var etList schedulerv1alpha1.EventTypeList
	if err := kube.List(ctx, &etList); err != nil {
		return ctrl.Result{}, err
	}
	eventTypeCount := 0
	for i := range etList.Items {
		if etList.Items[i].Spec.ScheduleRef == sched.Name && etList.Items[i].DeletionTimestamp.IsZero() {
			eventTypeCount++
		}
	}

	weeklyHours := scheduler.WeeklyHours(&sched)
	status := metav1.ConditionTrue
	reason := "Valid"
	msg := fmt.Sprintf("%d weekly hours across %d event type(s).", weeklyHours, eventTypeCount)
	if err := scheduler.ValidateSchedule(&sched); err != nil {
		status = metav1.ConditionFalse
		reason = "InvalidSchedule"
		msg = err.Error()
	}

	ready := meta.FindStatusCondition(sched.Status.Conditions, schedulerv1alpha1.ConditionReady)
	unchanged := sched.Status.ObservedGeneration == sched.Generation &&
		sched.Status.WeeklyHours == weeklyHours &&
		sched.Status.EventTypeCount == eventTypeCount &&
		ready != nil && ready.Status == status && ready.Reason == reason && ready.Message == msg
	if unchanged {
		return ctrl.Result{}, nil
	}

	sched.Status.ObservedGeneration = sched.Generation
	sched.Status.WeeklyHours = weeklyHours
	sched.Status.EventTypeCount = eventTypeCount
	meta.SetStatusCondition(&sched.Status.Conditions, metav1.Condition{
		Type:               schedulerv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            msg,
		ObservedGeneration: sched.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &sched)
}
