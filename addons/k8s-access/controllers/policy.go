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
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	accessv1alpha1 "github.com/railgrid/addon-samples/addons/k8s-access/apis/v1alpha1"
)

const unreachableRequeueInterval = time.Minute

// AccessPolicyReconciler keeps each AccessPolicy's status.activeGrants and
// status.clusterReachable current.
type AccessPolicyReconciler struct {
	manager    mcmanager.Manager
	EdgeClient EdgeClientFactory
	EdgeLookup EdgeClusterLookup
}

// SetupPolicies registers the AccessPolicy reconciler on mgr.
func SetupPolicies(mgr mcmanager.Manager) error {
	r := &AccessPolicyReconciler{
		manager:    mgr,
		EdgeClient: DefaultEdgeClientFactory,
		EdgeLookup: DefaultEdgeClusterLookup,
	}
	return mcbuilder.ControllerManagedBy(mgr).
		Named("k8s-access-policy").
		For(&accessv1alpha1.AccessPolicy{}).
		Watches(
			&accessv1alpha1.AccessGrant{},
			mchandler.TypedEnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []mcreconcile.Request {
				grant, ok := obj.(*accessv1alpha1.AccessGrant)
				if !ok || grant.Spec.PolicyRef == "" {
					return nil
				}
				return []mcreconcile.Request{
					{Request: ctrl.Request{NamespacedName: types.NamespacedName{Name: grant.Spec.PolicyRef}}},
				}
			}),
		).
		Complete(r)
}

func (r *AccessPolicyReconciler) edgeClientFactory() EdgeClientFactory {
	if r.EdgeClient != nil {
		return r.EdgeClient
	}
	return DefaultEdgeClientFactory
}

func (r *AccessPolicyReconciler) edgeClusterLookup() EdgeClusterLookup {
	if r.EdgeLookup != nil {
		return r.EdgeLookup
	}
	return DefaultEdgeClusterLookup
}

// Reconcile updates one AccessPolicy's status in the workspace named by req.
func (r *AccessPolicyReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	return r.ReconcileWithClient(ctx, workspace.GetClient(), workspace.GetConfig(), req.Name)
}

// ReconcileWithClient executes reconciliation against the provided client and
// workspace config. It is also used directly in unit tests.
func (r *AccessPolicyReconciler) ReconcileWithClient(ctx context.Context, cl client.Client, workspaceCfg *rest.Config, name string) (ctrl.Result, error) {
	var policy accessv1alpha1.AccessPolicy
	if err := cl.Get(ctx, types.NamespacedName{Name: name}, &policy); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var grants accessv1alpha1.AccessGrantList
	if err := cl.List(ctx, &grants); err != nil {
		return ctrl.Result{}, err
	}
	activeCount := 0
	for i := range grants.Items {
		g := &grants.Items[i]
		if g.Spec.PolicyRef == policy.Name && g.Status.Phase == accessv1alpha1.GrantPhaseActive {
			activeCount++
		}
	}

	edgeStatus := r.edgeClusterLookup()(ctx, workspaceCfg, policy.Spec.ClusterRef)
	reachable := edgeStatus.Exists && edgeStatus.Connected
	readyStatus := metav1.ConditionTrue
	readyReason := "Ready"
	readyMessage := fmt.Sprintf("Policy ready (%d active grant(s))", activeCount)
	lastError := ""

	if reachable {
		kube, err := r.edgeClientFactory()(workspaceCfg, policy.Spec.ClusterRef)
		if err != nil {
			reachable = false
			readyStatus = metav1.ConditionFalse
			readyReason = "EdgeClientError"
			lastError = err.Error()
			readyMessage = lastError
		} else if _, err := kube.Discovery().ServerVersion(); err != nil {
			reachable = false
			readyStatus = metav1.ConditionFalse
			readyReason = "ClusterUnreachable"
			lastError = fmt.Sprintf("edge cluster %q unreachable: %v", policy.Spec.ClusterRef, err)
			readyMessage = lastError
		}
	} else {
		readyStatus = metav1.ConditionFalse
		readyReason = edgeStatus.Reason
		if readyReason == "" {
			readyReason = "ClusterUnreachable"
		}
		lastError = edgeStatus.Message
		readyMessage = lastError
	}

	updated := policy.DeepCopy()
	updated.Status.ActiveGrants = activeCount
	updated.Status.ClusterReachable = reachable
	updated.Status.LastError = lastError
	updated.Status.ObservedGeneration = policy.Generation
	meta.SetStatusCondition(&updated.Status.Conditions, metav1.Condition{
		Type:               accessv1alpha1.ConditionReady,
		Status:             readyStatus,
		Reason:             readyReason,
		Message:            readyMessage,
		ObservedGeneration: policy.Generation,
	})

	if policyStatusEqual(&policy.Status, &updated.Status) {
		if !reachable {
			return ctrl.Result{RequeueAfter: unreachableRequeueInterval}, nil
		}
		return ctrl.Result{}, nil
	}
	if err := cl.Status().Update(ctx, updated); err != nil {
		return ctrl.Result{}, err
	}
	if !reachable {
		return ctrl.Result{RequeueAfter: unreachableRequeueInterval}, nil
	}
	return ctrl.Result{}, nil
}

func policyStatusEqual(a, b *accessv1alpha1.AccessPolicyStatus) bool {
	if a.ActiveGrants != b.ActiveGrants ||
		a.ClusterReachable != b.ClusterReachable ||
		a.LastError != b.LastError ||
		a.ObservedGeneration != b.ObservedGeneration {
		return false
	}
	ac := meta.FindStatusCondition(a.Conditions, accessv1alpha1.ConditionReady)
	bc := meta.FindStatusCondition(b.Conditions, accessv1alpha1.ConditionReady)
	return conditionEqual(ac, bc)
}

func conditionEqual(a, b *metav1.Condition) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Type == b.Type &&
		a.Status == b.Status &&
		a.Reason == b.Reason &&
		a.Message == b.Message &&
		a.ObservedGeneration == b.ObservedGeneration
}
