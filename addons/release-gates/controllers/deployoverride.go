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
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	releasesv1alpha1 "github.com/railgrid/addon-samples/addons/release-gates/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/release-gates/gates"
)

// DeployOverrideReconciler validates DeployOverride references and duration
// bounds, initializes empty phases to Pending, and transitions Approved
// overrides to Expired at their exact expiresAt deadline via RequeueAfter.
type DeployOverrideReconciler struct {
	manager mcmanager.Manager
	Now     func() time.Time
}

func (r *DeployOverrideReconciler) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// SetupDeployOverrides registers the DeployOverride reconciler on mgr,
// watching FreezeWindows so referencing overrides re-reconcile on change.
func SetupDeployOverrides(mgr mcmanager.Manager) error {
	return mcbuilder.ControllerManagedBy(mgr).
		Named("release-gates-deployoverride").
		For(&releasesv1alpha1.DeployOverride{}).
		Watches(
			&releasesv1alpha1.FreezeWindow{},
			func(clusterName multicluster.ClusterName, cl cluster.Cluster) handler.TypedEventHandler[client.Object, mcreconcile.Request] {
				return handler.TypedEnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []mcreconcile.Request {
					var list releasesv1alpha1.DeployOverrideList
					if err := cl.GetClient().List(ctx, &list); err != nil {
						return nil
					}
					var reqs []mcreconcile.Request
					for i := range list.Items {
						if list.Items[i].Spec.FreezeRef == obj.GetName() {
							reqs = append(reqs, mcreconcile.Request{
								ClusterName: clusterName,
								Request: reconcile.Request{
									NamespacedName: types.NamespacedName{Name: list.Items[i].Name},
								},
							})
						}
					}
					return reqs
				})
			},
		).
		Complete(&DeployOverrideReconciler{manager: mgr})
}

// Reconcile brings one DeployOverride's status up to date.
func (r *DeployOverrideReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	cl := workspace.GetClient()

	var ovr releasesv1alpha1.DeployOverride
	if err := cl.Get(ctx, req.NamespacedName, &ovr); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	now := r.now()
	desiredPhase := ovr.Status.Phase
	if desiredPhase == "" {
		desiredPhase = releasesv1alpha1.OverridePhasePending
	}

	var (
		desiredCond   metav1.Condition
		requeueAfter  time.Duration
		shouldRequeue bool
	)

	// Handle Approved TTL expiry before validation errors so an expired
	// override always transitions deterministically to Expired.
	if desiredPhase == releasesv1alpha1.OverridePhaseApproved && ovr.Status.ExpiresAt != nil && !now.Before(ovr.Status.ExpiresAt.Time) {
		desiredPhase = releasesv1alpha1.OverridePhaseExpired
		desiredCond = metav1.Condition{
			Type:               releasesv1alpha1.ConditionReady,
			Status:             metav1.ConditionTrue,
			Reason:             "OverrideExpired",
			Message:            fmt.Sprintf("Override expired at %s", ovr.Status.ExpiresAt.UTC().Format(time.RFC3339)),
			ObservedGeneration: ovr.Generation,
		}
	} else {
		effectiveDuration := gates.EffectiveDurationMinutes(ovr.Spec.DurationMinutes)
		if effectiveDuration < 1 || effectiveDuration > releasesv1alpha1.MaxOverrideDurationMinutes {
			desiredCond = metav1.Condition{
				Type:               releasesv1alpha1.ConditionReady,
				Status:             metav1.ConditionFalse,
				Reason:             "InvalidDuration",
				Message:            fmt.Sprintf("spec.durationMinutes must be between 1 and %d", releasesv1alpha1.MaxOverrideDurationMinutes),
				ObservedGeneration: ovr.Generation,
			}
		} else if strings.TrimSpace(ovr.Spec.FreezeRef) == "" {
			desiredCond = metav1.Condition{
				Type:               releasesv1alpha1.ConditionReady,
				Status:             metav1.ConditionFalse,
				Reason:             "FreezeNotFound",
				Message:            "spec.freezeRef is required",
				ObservedGeneration: ovr.Generation,
			}
		} else {
			var fw releasesv1alpha1.FreezeWindow
			err := cl.Get(ctx, types.NamespacedName{Name: ovr.Spec.FreezeRef}, &fw)
			if apierrors.IsNotFound(err) {
				desiredCond = metav1.Condition{
					Type:               releasesv1alpha1.ConditionReady,
					Status:             metav1.ConditionFalse,
					Reason:             "FreezeNotFound",
					Message:            fmt.Sprintf("Referenced FreezeWindow %q does not exist", ovr.Spec.FreezeRef),
					ObservedGeneration: ovr.Generation,
				}
			} else if err != nil {
				return ctrl.Result{}, err
			} else {
				switch desiredPhase {
				case releasesv1alpha1.OverridePhasePending:
					desiredCond = metav1.Condition{
						Type:               releasesv1alpha1.ConditionReady,
						Status:             metav1.ConditionTrue,
						Reason:             "OverridePending",
						Message:            fmt.Sprintf("Awaiting approval for freeze window %q", ovr.Spec.FreezeRef),
						ObservedGeneration: ovr.Generation,
					}
				case releasesv1alpha1.OverridePhaseApproved:
					msg := fmt.Sprintf("Override approved for freeze window %q", ovr.Spec.FreezeRef)
					if ovr.Status.ExpiresAt != nil {
						msg = fmt.Sprintf("%s until %s", msg, ovr.Status.ExpiresAt.UTC().Format(time.RFC3339))
						requeueAfter = ovr.Status.ExpiresAt.Time.Sub(now)
						shouldRequeue = true
					}
					desiredCond = metav1.Condition{
						Type:               releasesv1alpha1.ConditionReady,
						Status:             metav1.ConditionTrue,
						Reason:             "OverrideApproved",
						Message:            msg,
						ObservedGeneration: ovr.Generation,
					}
				case releasesv1alpha1.OverridePhaseExpired:
					desiredCond = metav1.Condition{
						Type:               releasesv1alpha1.ConditionReady,
						Status:             metav1.ConditionTrue,
						Reason:             "OverrideExpired",
						Message:            "Override TTL has expired",
						ObservedGeneration: ovr.Generation,
					}
				case releasesv1alpha1.OverridePhaseDenied:
					desiredCond = metav1.Condition{
						Type:               releasesv1alpha1.ConditionReady,
						Status:             metav1.ConditionTrue,
						Reason:             "OverrideDenied",
						Message:            decisionMessage("Override denied", ovr.Status.DecisionNote),
						ObservedGeneration: ovr.Generation,
					}
				case releasesv1alpha1.OverridePhaseRevoked:
					desiredCond = metav1.Condition{
						Type:               releasesv1alpha1.ConditionReady,
						Status:             metav1.ConditionTrue,
						Reason:             "OverrideRevoked",
						Message:            decisionMessage("Override revoked", ovr.Status.DecisionNote),
						ObservedGeneration: ovr.Generation,
					}
				}
			}
		}
	}

	currentCond := meta.FindStatusCondition(ovr.Status.Conditions, releasesv1alpha1.ConditionReady)
	unchanged := ovr.Status.Phase == desiredPhase &&
		ovr.Status.ObservedGeneration == ovr.Generation &&
		conditionMatches(currentCond, desiredCond)

	if !unchanged {
		ovr.Status.Phase = desiredPhase
		ovr.Status.ObservedGeneration = ovr.Generation
		meta.SetStatusCondition(&ovr.Status.Conditions, desiredCond)
		if err := cl.Status().Update(ctx, &ovr); err != nil {
			return ctrl.Result{}, err
		}
	}

	if shouldRequeue {
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}
	return ctrl.Result{}, nil
}

func decisionMessage(prefix, note string) string {
	note = strings.TrimSpace(note)
	if note == "" {
		return prefix
	}
	return prefix + ": " + note
}
