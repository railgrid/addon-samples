/*
Copyright 2026 The Railgrid Contrib Authors.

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

// Package controllers holds the okrs add-on's reconcilers.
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
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	okrv1alpha1 "github.com/railgrid/addon-samples/addons/okrs/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/okrs/okrs"
)

// FinalizerKeyResult holds a KeyResult until its immutable okr_checkins rows are deleted.
const FinalizerKeyResult = "okrs.samples.railgrid.ai/checkins"

// KeyResultReconciler computes progress, pace status, check-in counts, and handles finalizer cleanup.
type KeyResultReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupKeyResults registers the KeyResult reconciler.
func SetupKeyResults(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("keyresult").
			For(&okrv1alpha1.KeyResult{}).
			Complete(&KeyResultReconciler{manager: mgr, db: db})
	}
}

// Reconcile brings a KeyResult's status in sync with its spec, cycle pace, and Postgres check-ins.
func (r *KeyResultReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	ws, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := ws.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var kr okrv1alpha1.KeyResult
	if err := kube.Get(ctx, req.NamespacedName, &kr); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !kr.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&kr, FinalizerKeyResult) {
			return ctrl.Result{}, nil
		}
		if err := okrs.DeleteKeyResultRows(ctx, rows, string(kr.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&kr, FinalizerKeyResult)
		return ctrl.Result{}, kube.Update(ctx, &kr)
	}
	if controllerutil.AddFinalizer(&kr, FinalizerKeyResult) {
		return ctrl.Result{}, kube.Update(ctx, &kr)
	}

	elapsed := 0
	if kr.Spec.CycleRef != "" {
		var cycle okrv1alpha1.Cycle
		if err := kube.Get(ctx, types.NamespacedName{Name: kr.Spec.CycleRef}, &cycle); err == nil {
			elapsed = okrs.CycleElapsedPct(cycle.Spec.StartsAt, cycle.Spec.EndsAt, time.Now().UTC())
		}
	}

	progress := int32(okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue))
	status := okrs.DeriveStatus(int(progress), elapsed)

	count, lastAt, err := okrs.StatsForKeyResult(ctx, rows, string(kr.UID))
	if err != nil {
		_ = updateKRReady(ctx, kube, &kr, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read check-in stats from the database; retrying.")
		return ctrl.Result{}, err
	}

	var lastMeta *metav1.Time
	if lastAt != nil {
		t := metav1.NewTime(*lastAt)
		lastMeta = &t
	}

	ready := meta.FindStatusCondition(kr.Status.Conditions, okrv1alpha1.ConditionReady)
	unchanged := kr.Status.ObservedGeneration == kr.Generation &&
		kr.Status.ProgressPct == progress &&
		kr.Status.Status == status &&
		kr.Status.CheckinCount == count &&
		timesEqual(kr.Status.LastCheckinAt, lastMeta) &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	kr.Status.ProgressPct = progress
	kr.Status.Status = status
	kr.Status.CheckinCount = count
	kr.Status.LastCheckinAt = lastMeta
	kr.Status.ObservedGeneration = kr.Generation
	meta.SetStatusCondition(&kr.Status.Conditions, metav1.Condition{
		Type:               okrv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d%% complete (%s), %d check-ins.", progress, status, count),
		ObservedGeneration: kr.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &kr)
}

func updateKRReady(ctx context.Context, kube client.Client, kr *okrv1alpha1.KeyResult, cond metav1.ConditionStatus, reason, msg string) error {
	meta.SetStatusCondition(&kr.Status.Conditions, metav1.Condition{
		Type:               okrv1alpha1.ConditionReady,
		Status:             cond,
		Reason:             reason,
		Message:            msg,
		ObservedGeneration: kr.Generation,
	})
	return kube.Status().Update(ctx, kr)
}

// ObjectiveReconciler rolls up weighted progress, confidence, and check-in timestamps from child KRs.
type ObjectiveReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupObjectives registers the Objective reconciler.
func SetupObjectives(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("objective").
			For(&okrv1alpha1.Objective{}).
			Watches(&okrv1alpha1.KeyResult{}, mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []ctrl.Request {
				kr, ok := obj.(*okrv1alpha1.KeyResult)
				if !ok || kr.Spec.ObjectiveRef == "" {
					return nil
				}
				return []ctrl.Request{{NamespacedName: types.NamespacedName{Name: kr.Spec.ObjectiveRef}}}
			})).
			Complete(&ObjectiveReconciler{manager: mgr, db: db})
	}
}

// Reconcile rolls up all child KeyResults into the Objective's status.
func (r *ObjectiveReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	ws, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := ws.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var obj okrv1alpha1.Objective
	if err := kube.Get(ctx, req.NamespacedName, &obj); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var krList okrv1alpha1.KeyResultList
	if err := kube.List(ctx, &krList); err != nil {
		return ctrl.Result{}, err
	}

	weighted := make([]okrs.WeightedKR, 0)
	var latest *time.Time
	for i := range krList.Items {
		kr := &krList.Items[i]
		if kr.Spec.ObjectiveRef != obj.Name || !kr.DeletionTimestamp.IsZero() {
			continue
		}
		p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
		w := int(kr.Spec.Weight)
		if w <= 0 {
			w = 1
		}
		conf := kr.Spec.Confidence
		if conf == "" {
			conf = okrv1alpha1.ConfidenceMedium
		}
		weighted = append(weighted, okrs.WeightedKR{ProgressPct: p, Weight: w, Confidence: conf})
		if kr.Status.LastCheckinAt != nil {
			t := kr.Status.LastCheckinAt.Time.UTC()
			if latest == nil || t.After(*latest) {
				latest = &t
			}
		}
	}

	if dbLatest, err := okrs.StatsForObjective(ctx, rows, string(obj.UID)); err == nil && dbLatest != nil {
		if latest == nil || dbLatest.After(*latest) {
			latest = dbLatest
		}
	}

	progress := int32(okrs.RollupObjectiveProgress(weighted))
	confidence := okrs.RollupConfidence(weighted)
	krCount := int32(len(weighted))
	var lastMeta *metav1.Time
	if latest != nil {
		t := metav1.NewTime(*latest)
		lastMeta = &t
	}

	ready := meta.FindStatusCondition(obj.Status.Conditions, okrv1alpha1.ConditionReady)
	unchanged := obj.Status.ObservedGeneration == obj.Generation &&
		obj.Status.KeyResultCount == krCount &&
		obj.Status.ProgressPct == progress &&
		obj.Status.Confidence == confidence &&
		timesEqual(obj.Status.LastCheckinAt, lastMeta) &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	obj.Status.KeyResultCount = krCount
	obj.Status.ProgressPct = progress
	obj.Status.Confidence = confidence
	obj.Status.LastCheckinAt = lastMeta
	obj.Status.ObservedGeneration = obj.Generation
	meta.SetStatusCondition(&obj.Status.Conditions, metav1.Condition{
		Type:               okrv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d%% across %d key results (%s confidence).", progress, krCount, confidence),
		ObservedGeneration: obj.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &obj)
}

// CycleReconciler rolls up cycle-level metrics across all objectives and key results in a cycle.
type CycleReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupCycles registers the Cycle reconciler.
func SetupCycles(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("cycle").
			For(&okrv1alpha1.Cycle{}).
			Watches(&okrv1alpha1.Objective{}, mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []ctrl.Request {
				o, ok := obj.(*okrv1alpha1.Objective)
				if !ok || o.Spec.CycleRef == "" {
					return nil
				}
				return []ctrl.Request{{NamespacedName: types.NamespacedName{Name: o.Spec.CycleRef}}}
			})).
			Watches(&okrv1alpha1.KeyResult{}, mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []ctrl.Request {
				kr, ok := obj.(*okrv1alpha1.KeyResult)
				if !ok || kr.Spec.CycleRef == "" {
					return nil
				}
				return []ctrl.Request{{NamespacedName: types.NamespacedName{Name: kr.Spec.CycleRef}}}
			})).
			Complete(&CycleReconciler{manager: mgr, db: db})
	}
}

// Reconcile updates a Cycle's rolled-up status counters.
func (r *CycleReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	ws, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := ws.GetClient()

	var cycle okrv1alpha1.Cycle
	if err := kube.Get(ctx, req.NamespacedName, &cycle); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var objList okrv1alpha1.ObjectiveList
	if err := kube.List(ctx, &objList); err != nil {
		return ctrl.Result{}, err
	}
	var krList okrv1alpha1.KeyResultList
	if err := kube.List(ctx, &krList); err != nil {
		return ctrl.Result{}, err
	}

	elapsed := okrs.CycleElapsedPct(cycle.Spec.StartsAt, cycle.Spec.EndsAt, time.Now().UTC())
	krsByObj := map[string][]okrs.WeightedKR{}
	var krCount, atRisk int32
	for i := range krList.Items {
		kr := &krList.Items[i]
		if kr.Spec.CycleRef != cycle.Name || !kr.DeletionTimestamp.IsZero() {
			continue
		}
		krCount++
		p := okrs.ComputeProgressPct(kr.Spec.MetricType, kr.Spec.StartValue, kr.Spec.TargetValue, kr.Spec.CurrentValue)
		st := okrs.DeriveStatus(p, elapsed)
		if st == okrv1alpha1.KRStatusAtRisk || st == okrv1alpha1.KRStatusBehind {
			atRisk++
		}
		w := int(kr.Spec.Weight)
		if w <= 0 {
			w = 1
		}
		krsByObj[kr.Spec.ObjectiveRef] = append(krsByObj[kr.Spec.ObjectiveRef], okrs.WeightedKR{ProgressPct: p, Weight: w})
	}

	var objCount, sumProgress int32
	for i := range objList.Items {
		o := &objList.Items[i]
		if o.Spec.CycleRef != cycle.Name || !o.DeletionTimestamp.IsZero() || o.Spec.State == okrv1alpha1.ObjectiveStateCancelled {
			continue
		}
		objCount++
		p := int32(okrs.RollupObjectiveProgress(krsByObj[o.Name]))
		sumProgress += p
		if o.Spec.State == okrv1alpha1.ObjectiveStateAtRisk || o.Spec.State == okrv1alpha1.ObjectiveStateBehind {
			atRisk++
		}
	}

	var avg int32
	if objCount > 0 {
		avg = (sumProgress + objCount/2) / objCount
	}

	ready := meta.FindStatusCondition(cycle.Status.Conditions, okrv1alpha1.ConditionReady)
	unchanged := cycle.Status.ObservedGeneration == cycle.Generation &&
		cycle.Status.ObjectiveCount == objCount &&
		cycle.Status.KeyResultCount == krCount &&
		cycle.Status.AvgProgressPct == avg &&
		cycle.Status.AtRiskCount == atRisk &&
		ready != nil && ready.Status == metav1.ConditionTrue
	if unchanged {
		return ctrl.Result{}, nil
	}

	cycle.Status.ObjectiveCount = objCount
	cycle.Status.KeyResultCount = krCount
	cycle.Status.AvgProgressPct = avg
	cycle.Status.AtRiskCount = atRisk
	cycle.Status.ObservedGeneration = cycle.Generation
	meta.SetStatusCondition(&cycle.Status.Conditions, metav1.Condition{
		Type:               okrv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("%d%% avg across %d objectives and %d key results.", avg, objCount, krCount),
		ObservedGeneration: cycle.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &cycle)
}

func timesEqual(a, b *metav1.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Time.UTC().Equal(b.Time.UTC())
}
