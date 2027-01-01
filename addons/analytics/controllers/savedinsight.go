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
	"encoding/json"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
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

	analyticsv1alpha1 "github.com/railgrid/addon-samples/addons/analytics/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/analytics/insights"
	"github.com/railgrid/addon-samples/addons/analytics/providers"
)

// Finalizer holds a SavedInsight until its snapshots are deleted from Postgres.
const Finalizer = "analytics.samples.railgrid.ai/snapshots"

var (
	sourcesGVR  = schema.GroupVersionResource{Group: analyticsv1alpha1.GroupName, Version: analyticsv1alpha1.Version, Resource: "analyticssources"}
	insightsGVR = schema.GroupVersionResource{Group: analyticsv1alpha1.GroupName, Version: analyticsv1alpha1.Version, Resource: "savedinsights"}
)

// SavedInsightReconciler computes SavedInsights against their referenced
// AnalyticsSource, writes snapshots to Postgres, and cleans them up on delete.
type SavedInsightReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupSavedInsights registers the SavedInsight reconciler on mgr.
func SetupSavedInsights(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		sourceHandler := func(clusterName multicluster.ClusterName, cl cluster.Cluster) mchandler.EventHandler {
			return handler.TypedEnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []mcreconcile.Request {
				var list analyticsv1alpha1.SavedInsightList
				if err := cl.GetClient().List(ctx, &list); err != nil {
					return nil
				}
				var reqs []mcreconcile.Request
				for i := range list.Items {
					if list.Items[i].Spec.SourceRef == obj.GetName() {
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
		}
		return mcbuilder.ControllerManagedBy(mgr).
			Named("savedinsight").
			For(&analyticsv1alpha1.SavedInsight{}).
			Watches(&analyticsv1alpha1.AnalyticsSource{}, sourceHandler).
			Complete(&SavedInsightReconciler{manager: mgr, db: db})
	}
}

func (r *SavedInsightReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	dyn, err := dynamic.NewForConfig(workspace.GetConfig())
	if err != nil {
		return ctrl.Result{}, err
	}
	rows := r.db.Workspace(string(req.ClusterName))

	var insight analyticsv1alpha1.SavedInsight
	if err := kube.Get(ctx, req.NamespacedName, &insight); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !insight.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&insight, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := insights.DeleteByInsight(ctx, rows, string(insight.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&insight, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &insight)
	}
	if controllerutil.AddFinalizer(&insight, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &insight)
	}

	var src analyticsv1alpha1.AnalyticsSource
	if err := kube.Get(ctx, types.NamespacedName{Name: insight.Spec.SourceRef}, &src); err != nil {
		msg := fmt.Sprintf("Referenced AnalyticsSource %q not found: %v", insight.Spec.SourceRef, err)
		_ = setInsightError(ctx, kube, &insight, "SourceNotFound", msg)
		return ctrl.Result{RequeueAfter: errorBackoff}, nil
	}

	interval := PollInterval(&src)
	ready := meta.FindStatusCondition(insight.Status.Conditions, analyticsv1alpha1.ConditionReady)
	if insight.Status.ObservedGeneration == insight.Generation &&
		ready != nil && ready.Status == metav1.ConditionTrue &&
		insight.Status.LastComputedAt != nil &&
		time.Since(insight.Status.LastComputedAt.Time) < interval {
		remaining := interval - time.Since(insight.Status.LastComputedAt.Time)
		if remaining < 5*time.Second {
			remaining = 5 * time.Second
		}
		return ctrl.Result{RequeueAfter: remaining}, nil
	}

	snap, err := ComputeSnapshot(ctx, dyn, rows, &src, &insight)
	if err != nil {
		_ = setInsightError(ctx, kube, &insight, "ComputeFailed", err.Error())
		return ctrl.Result{RequeueAfter: min(interval, errorBackoff)}, nil
	}

	if err := UpdateInsightStatus(ctx, kube, &insight, snap); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: interval}, nil
}

// ComputeSnapshot executes an insight query against src and writes a snapshot row.
func ComputeSnapshot(ctx context.Context, dyn dynamic.Interface, rows database.Workspace, src *analyticsv1alpha1.AnalyticsSource, insight *analyticsv1alpha1.SavedInsight) (*insights.Snapshot, error) {
	provider, err := BuildProvider(ctx, dyn, src)
	if err != nil {
		return nil, err
	}
	res, err := provider.RunQuery(ctx, providers.QueryInput{
		InsightType:    insight.Spec.InsightType,
		Events:         insight.Spec.Events,
		RangeDays:      insight.Spec.RangeDays,
		BreakdownBy:    insight.Spec.BreakdownBy,
		FeatureFlagKey: insight.Spec.FeatureFlagKey,
	})
	if err != nil {
		return nil, err
	}
	payloadBytes, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("encoding snapshot payload: %w", err)
	}
	now := time.Now().UTC()
	snap := insights.Snapshot{
		ID:            insights.NewSnapshotID(string(insight.UID), now),
		InsightUID:    string(insight.UID),
		InsightName:   insight.Name,
		InsightType:   insight.Spec.InsightType,
		HeadlineValue: res.HeadlineValue,
		DeltaPercent:  res.DeltaPercent,
		PayloadJSON:   string(payloadBytes),
		Payload:       json.RawMessage(payloadBytes),
		CapturedAt:    now,
	}
	if err := insights.Insert(ctx, rows, snap); err != nil {
		return nil, fmt.Errorf("writing snapshot: %w", err)
	}
	return &snap, nil
}

// UpdateInsightStatus updates a SavedInsight's status fields via controller-runtime client.
func UpdateInsightStatus(ctx context.Context, kube client.Client, insight *analyticsv1alpha1.SavedInsight, snap *insights.Snapshot) error {
	now := metav1.NewTime(snap.CapturedAt.UTC())
	insight.Status.ObservedGeneration = insight.Generation
	insight.Status.LastComputedAt = &now
	insight.Status.HeadlineValue = snap.HeadlineValue
	insight.Status.DeltaPercent = snap.DeltaPercent
	insight.Status.LastError = ""
	meta.SetStatusCondition(&insight.Status.Conditions, metav1.Condition{
		Type:               analyticsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Computed",
		Message:            fmt.Sprintf("Snapshot captured: %s (%s).", snap.HeadlineValue, snap.DeltaPercent),
		ObservedGeneration: insight.Generation,
	})
	return kube.Status().Update(ctx, insight)
}

// RefreshInsightDynamic loads src and insight through a dynamic client, computes
// a fresh snapshot, inserts it into Postgres, and updates insight's status.
func RefreshInsightDynamic(ctx context.Context, dyn dynamic.Interface, rows database.Workspace, insightName string) (*insights.Snapshot, error) {
	insight, err := GetSavedInsight(ctx, dyn, insightName)
	if err != nil {
		return nil, err
	}
	src, err := GetAnalyticsSource(ctx, dyn, insight.Spec.SourceRef)
	if err != nil {
		return nil, err
	}
	snap, err := ComputeSnapshot(ctx, dyn, rows, src, insight)
	if err != nil {
		return nil, err
	}
	now := metav1.NewTime(snap.CapturedAt.UTC())
	insight.Status.ObservedGeneration = insight.Generation
	insight.Status.LastComputedAt = &now
	insight.Status.HeadlineValue = snap.HeadlineValue
	insight.Status.DeltaPercent = snap.DeltaPercent
	insight.Status.LastError = ""
	meta.SetStatusCondition(&insight.Status.Conditions, metav1.Condition{
		Type:               analyticsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Computed",
		Message:            fmt.Sprintf("Snapshot captured: %s (%s).", snap.HeadlineValue, snap.DeltaPercent),
		ObservedGeneration: insight.Generation,
	})
	rawMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(insight)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: rawMap}
	_, err = dyn.Resource(insightsGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, fmt.Errorf("updating savedinsight status: %w", err)
	}
	return snap, nil
}

// GetAnalyticsSource loads an AnalyticsSource via dynamic client.
func GetAnalyticsSource(ctx context.Context, dyn dynamic.Interface, name string) (*analyticsv1alpha1.AnalyticsSource, error) {
	u, err := dyn.Resource(sourcesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out analyticsv1alpha1.AnalyticsSource
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSavedInsight loads a SavedInsight via dynamic client.
func GetSavedInsight(ctx context.Context, dyn dynamic.Interface, name string) (*analyticsv1alpha1.SavedInsight, error) {
	u, err := dyn.Resource(insightsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out analyticsv1alpha1.SavedInsight
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func setInsightError(ctx context.Context, kube client.Client, insight *analyticsv1alpha1.SavedInsight, reason, message string) error {
	insight.Status.ObservedGeneration = insight.Generation
	insight.Status.LastError = message
	meta.SetStatusCondition(&insight.Status.Conditions, metav1.Condition{
		Type:               analyticsv1alpha1.ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: insight.Generation,
	})
	return kube.Status().Update(ctx, insight)
}
