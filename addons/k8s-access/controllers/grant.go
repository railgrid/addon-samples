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
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	accessv1alpha1 "github.com/railgrid/addon-samples/addons/k8s-access/apis/v1alpha1"
)

const errorRequeueBackoff = 30 * time.Second

// AccessGrantReconciler reconciles AccessGrant objects against their
// AccessPolicy and edge Kubernetes cluster RBAC bindings.
type AccessGrantReconciler struct {
	manager    mcmanager.Manager
	EdgeClient EdgeClientFactory
	Now        func() time.Time
}

// SetupGrants registers the AccessGrant reconciler on mgr.
func SetupGrants(mgr mcmanager.Manager) error {
	r := &AccessGrantReconciler{
		manager:    mgr,
		EdgeClient: DefaultEdgeClientFactory,
		Now:        time.Now,
	}
	return mcbuilder.ControllerManagedBy(mgr).
		Named("k8s-access-grant").
		For(&accessv1alpha1.AccessGrant{}).
		Watches(
			&accessv1alpha1.AccessPolicy{},
			func(clusterName multicluster.ClusterName, cl cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
				return handler.TypedEnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []mcreconcile.Request {
					policy, ok := obj.(*accessv1alpha1.AccessPolicy)
					if !ok {
						return nil
					}
					var grants accessv1alpha1.AccessGrantList
					if err := cl.GetClient().List(ctx, &grants); err != nil {
						return nil
					}
					var reqs []mcreconcile.Request
					for i := range grants.Items {
						if grants.Items[i].Spec.PolicyRef == policy.Name {
							reqs = append(reqs, mcreconcile.Request{
								ClusterName: clusterName,
								Request:     ctrl.Request{NamespacedName: types.NamespacedName{Name: grants.Items[i].Name}},
							})
						}
					}
					return reqs
				})
			},
		).
		Complete(r)
}

func (r *AccessGrantReconciler) edgeClientFactory() EdgeClientFactory {
	if r.EdgeClient != nil {
		return r.EdgeClient
	}
	return DefaultEdgeClientFactory
}

func (r *AccessGrantReconciler) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// Reconcile brings one AccessGrant's status and edge RBAC binding into sync.
func (r *AccessGrantReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	return r.ReconcileWithClient(ctx, workspace.GetClient(), workspace.GetConfig(), req.Name)
}

// ReconcileWithClient executes reconciliation against the provided client and
// workspace config. It is also used directly in unit tests.
func (r *AccessGrantReconciler) ReconcileWithClient(ctx context.Context, cl client.Client, workspaceCfg *rest.Config, name string) (ctrl.Result, error) {
	var grant accessv1alpha1.AccessGrant
	if err := cl.Get(ctx, types.NamespacedName{Name: name}, &grant); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Finalizer cleanup when deleting an AccessGrant.
	if !grant.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&grant, accessv1alpha1.GrantFinalizer) {
			return ctrl.Result{}, nil
		}
		if grant.Status.Phase == accessv1alpha1.GrantPhaseActive || grant.Status.BindingName != "" {
			var policy accessv1alpha1.AccessPolicy
			err := cl.Get(ctx, types.NamespacedName{Name: grant.Spec.PolicyRef}, &policy)
			if err != nil && !apierrors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
			if err == nil && grant.Status.BindingName != "" {
				kube, edgeErr := r.edgeClientFactory()(workspaceCfg, policy.Spec.ClusterRef)
				if edgeErr != nil {
					_ = r.updateGrantStatus(ctx, cl, &grant, grant.Status.Phase, grant.Status.BindingName, metav1.ConditionFalse, "BindingCleanupFailed", edgeErr.Error(), edgeErr.Error())
					return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
				}
				if delErr := DeleteBinding(ctx, kube, &policy, grant.Status.BindingName); delErr != nil {
					_ = r.updateGrantStatus(ctx, cl, &grant, grant.Status.Phase, grant.Status.BindingName, metav1.ConditionFalse, "BindingCleanupFailed", delErr.Error(), delErr.Error())
					return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
				}
			}
		}
		updated := grant.DeepCopy()
		controllerutil.RemoveFinalizer(updated, accessv1alpha1.GrantFinalizer)
		if err := cl.Update(ctx, updated); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	// Ensure finalizer is attached on non-deleting grants.
	if !controllerutil.ContainsFinalizer(&grant, accessv1alpha1.GrantFinalizer) {
		updated := grant.DeepCopy()
		controllerutil.AddFinalizer(updated, accessv1alpha1.GrantFinalizer)
		if err := cl.Update(ctx, updated); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	phase := grant.Status.Phase
	if phase == "" {
		phase = accessv1alpha1.GrantPhasePending
	}

	// Look up the referenced policy.
	var policy accessv1alpha1.AccessPolicy
	if err := cl.Get(ctx, types.NamespacedName{Name: grant.Spec.PolicyRef}, &policy); err != nil {
		if apierrors.IsNotFound(err) {
			msg := fmt.Sprintf("referenced AccessPolicy %q not found", grant.Spec.PolicyRef)
			if err := r.updateGrantStatus(ctx, cl, &grant, phase, grant.Status.BindingName, metav1.ConditionFalse, "PolicyNotFound", msg, msg); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Validate requested duration against policy max.
	maxDuration := policy.EffectiveMaxDurationMinutes()
	if grant.Spec.DurationMinutes <= 0 || grant.Spec.DurationMinutes > maxDuration {
		msg := fmt.Sprintf("durationMinutes %d must be between 1 and %d (policy %q max)", grant.Spec.DurationMinutes, maxDuration, policy.Name)
		if err := r.updateGrantStatus(ctx, cl, &grant, phase, grant.Status.BindingName, metav1.ConditionFalse, "InvalidDuration", msg, msg); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	now := r.now()

	switch phase {
	case accessv1alpha1.GrantPhasePending:
		if err := r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhasePending, grant.Status.BindingName, metav1.ConditionTrue, "PendingApproval", "Waiting for approval", ""); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil

	case accessv1alpha1.GrantPhaseDenied:
		msg := "Access grant denied"
		if grant.Status.DecisionNote != "" {
			msg = "Access grant denied: " + grant.Status.DecisionNote
		}
		if err := r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseDenied, grant.Status.BindingName, metav1.ConditionTrue, "Denied", msg, ""); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil

	case accessv1alpha1.GrantPhaseExpired:
		if err := r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseExpired, grant.Status.BindingName, metav1.ConditionTrue, "Expired", "Access grant expired and binding removed", ""); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil

	case accessv1alpha1.GrantPhaseRevoked:
		readyCond := meta.FindStatusCondition(grant.Status.Conditions, accessv1alpha1.ConditionReady)
		alreadyCleaned := readyCond != nil && readyCond.Status == metav1.ConditionTrue && readyCond.Reason == "Revoked"
		if !alreadyCleaned && grant.Status.BindingName != "" {
			kube, err := r.edgeClientFactory()(workspaceCfg, policy.Spec.ClusterRef)
			if err != nil {
				msg := fmt.Sprintf("connecting to edge cluster %q failed: %v", policy.Spec.ClusterRef, err)
				_ = r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseRevoked, grant.Status.BindingName, metav1.ConditionFalse, "BindingCleanupFailed", msg, msg)
				return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
			}
			if err := DeleteBinding(ctx, kube, &policy, grant.Status.BindingName); err != nil {
				msg := fmt.Sprintf("deleting RBAC binding %q failed: %v", grant.Status.BindingName, err)
				_ = r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseRevoked, grant.Status.BindingName, metav1.ConditionFalse, "BindingCleanupFailed", msg, msg)
				return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
			}
		}
		updated := grant.DeepCopy()
		if updated.Status.RevokedAt == nil {
			updated.Status.RevokedAt = &metav1.Time{Time: now}
		}
		msg := "Access grant revoked and binding removed"
		if grant.Status.DecisionNote != "" {
			msg = "Access grant revoked: " + grant.Status.DecisionNote
		}
		updated.Status.Phase = accessv1alpha1.GrantPhaseRevoked
		updated.Status.LastError = ""
		updated.Status.ObservedGeneration = grant.Generation
		meta.SetStatusCondition(&updated.Status.Conditions, metav1.Condition{
			Type:               accessv1alpha1.ConditionReady,
			Status:             metav1.ConditionTrue,
			Reason:             "Revoked",
			Message:            msg,
			ObservedGeneration: grant.Generation,
		})
		if !grantStatusEqual(&grant.Status, &updated.Status) {
			if err := cl.Status().Update(ctx, updated); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil

	case accessv1alpha1.GrantPhaseActive:
		// Ensure approvedAt and expiresAt exist for Active grants.
		if grant.Status.ExpiresAt == nil {
			updated := grant.DeepCopy()
			if updated.Status.ApprovedAt == nil {
				updated.Status.ApprovedAt = &metav1.Time{Time: now}
			}
			exp := updated.Status.ApprovedAt.Time.Add(time.Duration(grant.Spec.DurationMinutes) * time.Minute)
			updated.Status.ExpiresAt = &metav1.Time{Time: exp}
			if err := cl.Status().Update(ctx, updated); err != nil {
				return ctrl.Result{}, err
			}
			grant = *updated
		}

		// TTL expired: remove edge binding and transition to Expired.
		if !now.Before(grant.Status.ExpiresAt.Time) {
			kube, err := r.edgeClientFactory()(workspaceCfg, policy.Spec.ClusterRef)
			if err != nil {
				msg := fmt.Sprintf("connecting to edge cluster %q to expire grant failed: %v", policy.Spec.ClusterRef, err)
				_ = r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseActive, grant.Status.BindingName, metav1.ConditionFalse, "BindingCleanupFailed", msg, msg)
				return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
			}
			bindingToDelete := grant.Status.BindingName
			if bindingToDelete == "" {
				bindingToDelete = BindingName(&grant)
			}
			if err := DeleteBinding(ctx, kube, &policy, bindingToDelete); err != nil {
				msg := fmt.Sprintf("deleting expired RBAC binding %q failed: %v", bindingToDelete, err)
				_ = r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseActive, grant.Status.BindingName, metav1.ConditionFalse, "BindingCleanupFailed", msg, msg)
				return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
			}
			if err := r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseExpired, bindingToDelete, metav1.ConditionTrue, "Expired", "Access grant expired and binding removed", ""); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{}, nil
		}

		// Ensure the RoleBinding or ClusterRoleBinding exists on the edge cluster.
		kube, err := r.edgeClientFactory()(workspaceCfg, policy.Spec.ClusterRef)
		if err != nil {
			msg := fmt.Sprintf("connecting to edge cluster %q failed: %v", policy.Spec.ClusterRef, err)
			_ = r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseActive, grant.Status.BindingName, metav1.ConditionFalse, "EdgeClusterError", msg, msg)
			return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
		}
		bindingName, err := EnsureBinding(ctx, kube, &policy, &grant)
		if err != nil {
			msg := fmt.Sprintf("reconciling RBAC binding on cluster %q failed: %v", policy.Spec.ClusterRef, err)
			_ = r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseActive, grant.Status.BindingName, metav1.ConditionFalse, "BindingError", msg, msg)
			return ctrl.Result{RequeueAfter: errorRequeueBackoff}, nil
		}

		scopeDesc := "cluster-wide ClusterRoleBinding"
		if policy.Spec.Namespace != "" {
			scopeDesc = fmt.Sprintf("RoleBinding in namespace %q", policy.Spec.Namespace)
		}
		msg := fmt.Sprintf("Active %s %q for %s until %s", scopeDesc, bindingName, grant.Spec.Subject, grant.Status.ExpiresAt.UTC().Format(time.RFC3339))
		if err := r.updateGrantStatus(ctx, cl, &grant, accessv1alpha1.GrantPhaseActive, bindingName, metav1.ConditionTrue, "Active", msg, ""); err != nil {
			return ctrl.Result{}, err
		}
		remaining := grant.Status.ExpiresAt.Time.Sub(now)
		if remaining <= 0 {
			return ctrl.Result{Requeue: true}, nil
		}
		return ctrl.Result{RequeueAfter: remaining}, nil

	default:
		msg := fmt.Sprintf("unknown grant phase %q", phase)
		if err := r.updateGrantStatus(ctx, cl, &grant, phase, grant.Status.BindingName, metav1.ConditionFalse, "UnknownPhase", msg, msg); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}
}

func (r *AccessGrantReconciler) updateGrantStatus(
	ctx context.Context,
	cl client.Client,
	grant *accessv1alpha1.AccessGrant,
	phase string,
	bindingName string,
	readyStatus metav1.ConditionStatus,
	reason string,
	message string,
	lastError string,
) error {
	updated := grant.DeepCopy()
	updated.Status.Phase = phase
	updated.Status.BindingName = bindingName
	updated.Status.LastError = lastError
	updated.Status.ObservedGeneration = grant.Generation
	meta.SetStatusCondition(&updated.Status.Conditions, metav1.Condition{
		Type:               accessv1alpha1.ConditionReady,
		Status:             readyStatus,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: grant.Generation,
	})
	if grantStatusEqual(&grant.Status, &updated.Status) {
		return nil
	}
	return cl.Status().Update(ctx, updated)
}

func grantStatusEqual(a, b *accessv1alpha1.AccessGrantStatus) bool {
	if a.Phase != b.Phase ||
		a.BindingName != b.BindingName ||
		a.ApprovedBy != b.ApprovedBy ||
		a.RevokedBy != b.RevokedBy ||
		a.DecisionNote != b.DecisionNote ||
		a.LastError != b.LastError ||
		a.ObservedGeneration != b.ObservedGeneration {
		return false
	}
	if !timeEqual(a.ApprovedAt, b.ApprovedAt) ||
		!timeEqual(a.ExpiresAt, b.ExpiresAt) ||
		!timeEqual(a.RevokedAt, b.RevokedAt) {
		return false
	}
	ac := meta.FindStatusCondition(a.Conditions, accessv1alpha1.ConditionReady)
	bc := meta.FindStatusCondition(b.Conditions, accessv1alpha1.ConditionReady)
	return conditionEqual(ac, bc)
}

func timeEqual(a, b *metav1.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Time.Equal(b.Time)
}
