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
// SupportQueue, Ticket, and ReplyMacro objects.
package controllers

import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/equality"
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

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/helpdesk/helpdesk"
)

// FinalizerMessages ensures persisted Postgres rows in helpdesk_messages are
// cleaned up before a Ticket object is removed.
const FinalizerMessages = "helpdesk.samples.railgrid.ai/messages"

// SetupSupportQueues registers the watch-driven SupportQueue reconciler.
func SetupSupportQueues() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("helpdesk-supportqueues").
			For(&v1alpha1.SupportQueue{}).
			Watches(&v1alpha1.Ticket{}, mchandler.EnqueueRequestsFromMapFunc(
				func(_ context.Context, obj client.Object) []reconcile.Request {
					t, ok := obj.(*v1alpha1.Ticket)
					if !ok || t.Spec.QueueRef == "" {
						return nil
					}
					return []reconcile.Request{{
						NamespacedName: types.NamespacedName{Name: t.Spec.QueueRef},
					}}
				},
			)).
			Complete(reconcileSupportQueues(mgr))
	}
}

func reconcileSupportQueues(mgr mcmanager.Manager) mcreconcile.Reconciler {
	return mcreconcile.Func(func(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
		cl, err := mgr.GetCluster(ctx, req.ClusterName)
		if err != nil {
			return ctrl.Result{}, err
		}
		c := cl.GetClient()

		var queue v1alpha1.SupportQueue
		if err := c.Get(ctx, req.NamespacedName, &queue); err != nil {
			if apierrors.IsNotFound(err) {
				return ctrl.Result{}, nil
			}
			return ctrl.Result{}, err
		}
		if !queue.DeletionTimestamp.IsZero() {
			return ctrl.Result{}, nil
		}

		var tickets v1alpha1.TicketList
		if err := c.List(ctx, &tickets); err != nil {
			return ctrl.Result{}, err
		}

		now := time.Now().UTC()
		openCount := 0
		breachedCount := 0
		ratedCount := 0
		csatSum := 0.0

		for i := range tickets.Items {
			t := &tickets.Items[i]
			if !t.DeletionTimestamp.IsZero() || t.Spec.QueueRef != queue.Name {
				continue
			}
			status := helpdesk.NormalizedStatus(t.Spec.Status)
			if status == v1alpha1.TicketStatusOpen || status == v1alpha1.TicketStatusPending {
				openCount++
			}
			firstDue, resDue := helpdesk.ComputeSLADeadlines(t.CreationTimestamp.Time, &queue)
			if t.Status.SLABreached || helpdesk.IsSLABreached(t, firstDue, resDue, now) {
				breachedCount++
			}
			if t.Spec.CSATRating != nil {
				ratedCount++
				csatSum += float64(*t.Spec.CSATRating)
			}
		}

		newStatus := *queue.Status.DeepCopy()
		newStatus.OpenCount = openCount
		newStatus.BreachedCount = breachedCount
		if ratedCount > 0 {
			newStatus.AvgCSAT = fmt.Sprintf("%.2f", csatSum/float64(ratedCount))
		} else {
			newStatus.AvgCSAT = ""
		}
		newStatus.ObservedGeneration = queue.Generation
		meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
			Type:               "Ready",
			Status:             metav1.ConditionTrue,
			ObservedGeneration: queue.Generation,
			Reason:             "Reconciled",
			Message:            fmt.Sprintf("%d open tickets, %d SLA breached", openCount, breachedCount),
		})

		if !equality.Semantic.DeepEqual(queue.Status, newStatus) {
			queue.Status = newStatus
			if err := c.Status().Update(ctx, &queue); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	})
}

// SetupTickets registers the watch-driven Ticket reconciler.
func SetupTickets(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("helpdesk-tickets").
			For(&v1alpha1.Ticket{}).
			Watches(&v1alpha1.SupportQueue{}, func(clusterName multicluster.ClusterName, cl cluster.Cluster) mchandler.EventHandler {
				return handler.TypedEnqueueRequestsFromMapFunc(
					func(ctx context.Context, obj client.Object) []mcreconcile.Request {
						q, ok := obj.(*v1alpha1.SupportQueue)
						if !ok {
							return nil
						}
						var list v1alpha1.TicketList
						if err := cl.GetClient().List(ctx, &list); err != nil {
							return nil
						}
						var out []mcreconcile.Request
						for i := range list.Items {
							if list.Items[i].Spec.QueueRef == q.Name {
								out = append(out, mcreconcile.Request{
									ClusterName: clusterName,
									Request: reconcile.Request{
										NamespacedName: types.NamespacedName{Name: list.Items[i].Name},
									},
								})
							}
						}
						return out
					},
				)
			}).
			Complete(reconcileTickets(mgr, db))
	}
}

func reconcileTickets(mgr mcmanager.Manager, db *database.DB) mcreconcile.Reconciler {
	return mcreconcile.Func(func(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
		cl, err := mgr.GetCluster(ctx, req.ClusterName)
		if err != nil {
			return ctrl.Result{}, err
		}
		c := cl.GetClient()
		ws := db.Workspace(string(req.ClusterName))

		var ticket v1alpha1.Ticket
		if err := c.Get(ctx, req.NamespacedName, &ticket); err != nil {
			if apierrors.IsNotFound(err) {
				return ctrl.Result{}, nil
			}
			return ctrl.Result{}, err
		}

		if !ticket.DeletionTimestamp.IsZero() {
			if controllerutil.ContainsFinalizer(&ticket, FinalizerMessages) {
				if err := helpdesk.DeleteTicketMessages(ctx, ws, string(ticket.UID)); err != nil {
					return ctrl.Result{}, err
				}
				controllerutil.RemoveFinalizer(&ticket, FinalizerMessages)
				if err := c.Update(ctx, &ticket); err != nil {
					return ctrl.Result{}, err
				}
			}
			return ctrl.Result{}, nil
		}

		if !controllerutil.ContainsFinalizer(&ticket, FinalizerMessages) {
			controllerutil.AddFinalizer(&ticket, FinalizerMessages)
			if err := c.Update(ctx, &ticket); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{}, nil
		}

		var queue v1alpha1.SupportQueue
		var queuePtr *v1alpha1.SupportQueue
		queueFound := true
		if err := c.Get(ctx, types.NamespacedName{Name: ticket.Spec.QueueRef}, &queue); err != nil {
			if apierrors.IsNotFound(err) {
				queueFound = false
			} else {
				return ctrl.Result{}, err
			}
		} else {
			queuePtr = &queue
		}

		createdAt := ticket.CreationTimestamp.Time
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		now := time.Now().UTC()

		firstDue, resDue := helpdesk.ComputeSLADeadlines(createdAt, queuePtr)

		stats, err := helpdesk.TicketMessageStats(ctx, ws, string(ticket.UID), ticket.Spec.RequesterEmail)
		if err != nil {
			return ctrl.Result{}, err
		}

		newStatus := *ticket.Status.DeepCopy()
		newStatus.ObservedGeneration = ticket.Generation
		newStatus.FirstResponseDueAt = &metav1.Time{Time: firstDue}
		newStatus.ResolutionDueAt = &metav1.Time{Time: resDue}
		newStatus.MessageCount = stats.Count
		if stats.LastMessageAt != nil {
			t := metav1.NewTime(*stats.LastMessageAt)
			newStatus.LastMessageAt = &t
		} else {
			newStatus.LastMessageAt = nil
		}
		if stats.FirstAgentPublicReplyAt != nil {
			if newStatus.FirstResponseAt == nil || stats.FirstAgentPublicReplyAt.Before(newStatus.FirstResponseAt.Time) {
				t := metav1.NewTime(*stats.FirstAgentPublicReplyAt)
				newStatus.FirstResponseAt = &t
			}
		}

		status := helpdesk.NormalizedStatus(ticket.Spec.Status)
		if status == v1alpha1.TicketStatusResolved || status == v1alpha1.TicketStatusClosed {
			if newStatus.ResolvedAt == nil {
				t := metav1.NewTime(now)
				newStatus.ResolvedAt = &t
			}
		} else {
			newStatus.ResolvedAt = nil
		}

		evalTicket := ticket
		evalTicket.Status = newStatus
		newStatus.SLABreached = helpdesk.IsSLABreached(&evalTicket, firstDue, resDue, now)

		if queueFound {
			meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
				Type:               "Ready",
				Status:             metav1.ConditionTrue,
				ObservedGeneration: ticket.Generation,
				Reason:             "Reconciled",
				Message:            fmt.Sprintf("Queue %q active; SLA breached=%t", queue.Name, newStatus.SLABreached),
			})
		} else {
			meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
				Type:               "Ready",
				Status:             metav1.ConditionFalse,
				ObservedGeneration: ticket.Generation,
				Reason:             "QueueNotFound",
				Message:            fmt.Sprintf("SupportQueue %q not found; using default SLA targets", ticket.Spec.QueueRef),
			})
		}

		if !equality.Semantic.DeepEqual(ticket.Status, newStatus) {
			ticket.Status = newStatus
			if err := c.Status().Update(ctx, &ticket); err != nil {
				return ctrl.Result{}, err
			}
		}

		evalTicket.Status = newStatus
		requeueAfter := helpdesk.NextSLACheckAfter(&evalTicket, firstDue, resDue, now)
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	})
}

// SetupReplyMacros registers the watch-driven ReplyMacro reconciler.
func SetupReplyMacros() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("helpdesk-replymacros").
			For(&v1alpha1.ReplyMacro{}).
			Watches(&v1alpha1.SupportQueue{}, func(clusterName multicluster.ClusterName, cl cluster.Cluster) mchandler.EventHandler {
				return handler.TypedEnqueueRequestsFromMapFunc(
					func(ctx context.Context, obj client.Object) []mcreconcile.Request {
						q, ok := obj.(*v1alpha1.SupportQueue)
						if !ok {
							return nil
						}
						var list v1alpha1.ReplyMacroList
						if err := cl.GetClient().List(ctx, &list); err != nil {
							return nil
						}
						var out []mcreconcile.Request
						for i := range list.Items {
							if list.Items[i].Spec.QueueRef == q.Name {
								out = append(out, mcreconcile.Request{
									ClusterName: clusterName,
									Request: reconcile.Request{
										NamespacedName: types.NamespacedName{Name: list.Items[i].Name},
									},
								})
							}
						}
						return out
					},
				)
			}).
			Complete(reconcileReplyMacros(mgr))
	}
}

func reconcileReplyMacros(mgr mcmanager.Manager) mcreconcile.Reconciler {
	return mcreconcile.Func(func(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
		cl, err := mgr.GetCluster(ctx, req.ClusterName)
		if err != nil {
			return ctrl.Result{}, err
		}
		c := cl.GetClient()

		var macro v1alpha1.ReplyMacro
		if err := c.Get(ctx, req.NamespacedName, &macro); err != nil {
			if apierrors.IsNotFound(err) {
				return ctrl.Result{}, nil
			}
			return ctrl.Result{}, err
		}
		if !macro.DeletionTimestamp.IsZero() {
			return ctrl.Result{}, nil
		}

		newStatus := *macro.Status.DeepCopy()
		newStatus.ObservedGeneration = macro.Generation

		if macro.Spec.QueueRef != "" {
			var q v1alpha1.SupportQueue
			if err := c.Get(ctx, types.NamespacedName{Name: macro.Spec.QueueRef}, &q); err != nil {
				if apierrors.IsNotFound(err) {
					meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
						Type:               "Ready",
						Status:             metav1.ConditionFalse,
						ObservedGeneration: macro.Generation,
						Reason:             "QueueNotFound",
						Message:            fmt.Sprintf("SupportQueue %q not found", macro.Spec.QueueRef),
					})
				} else {
					return ctrl.Result{}, err
				}
			} else {
				meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
					Type:               "Ready",
					Status:             metav1.ConditionTrue,
					ObservedGeneration: macro.Generation,
					Reason:             "Reconciled",
					Message:            fmt.Sprintf("Macro bound to queue %q", q.Name),
				})
			}
		} else {
			meta.SetStatusCondition(&newStatus.Conditions, metav1.Condition{
				Type:               "Ready",
				Status:             metav1.ConditionTrue,
				ObservedGeneration: macro.Generation,
				Reason:             "Reconciled",
				Message:            "Global macro ready",
			})
		}

		if !equality.Semantic.DeepEqual(macro.Status, newStatus) {
			macro.Status = newStatus
			if err := c.Status().Update(ctx, &macro); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	})
}
