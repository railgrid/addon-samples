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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/edges"

	oncallv1alpha1 "github.com/railgrid/addon-samples/addons/oncall/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/oncall/timeline"
)

// IncidentFinalizer ensures all incident_timeline rows belonging to an Incident
// are deleted before the Incident object is removed from kcp.
const IncidentFinalizer = "oncall.samples.railgrid.ai/timeline"

// IncidentReconciler initializes Incident status, ensures an initial timeline
// event exists in Postgres, enriches optional affected-edge status, and cleans
// up timeline rows on deletion.
type IncidentReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupIncidents registers the Incident reconciler on mgr.
func SetupIncidents(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("incident").
			For(&oncallv1alpha1.Incident{}).
			Complete(&IncidentReconciler{manager: mgr, db: db})
	}
}

// Reconcile brings one Incident's finalizer, initial timeline row, and status up to date.
func (r *IncidentReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var inc oncallv1alpha1.Incident
	if err := kube.Get(ctx, req.NamespacedName, &inc); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !inc.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&inc, IncidentFinalizer) {
			return ctrl.Result{}, nil
		}
		if err := timeline.DeleteForIncident(ctx, rows, string(inc.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&inc, IncidentFinalizer)
		return ctrl.Result{}, kube.Update(ctx, &inc)
	}
	if controllerutil.AddFinalizer(&inc, IncidentFinalizer) {
		return ctrl.Result{}, kube.Update(ctx, &inc)
	}

	if err := timeline.EnsureCreated(
		ctx,
		rows,
		string(inc.UID),
		"oncall-controller",
		fmt.Sprintf("Incident opened (%s): %s", inc.Spec.Severity, inc.Spec.Title),
		inc.CreationTimestamp.Time,
	); err != nil {
		before := inc.Status.DeepCopy()
		inc.Status.LastError = "Timeline database unavailable; retrying."
		meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
			Type:               oncallv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            inc.Status.LastError,
			ObservedGeneration: inc.Generation,
		})
		if !incidentStatusEqual(before, &inc.Status) {
			_ = kube.Status().Update(ctx, &inc)
		}
		return ctrl.Result{}, err
	}

	before := inc.Status.DeepCopy()
	if inc.Status.Phase == "" {
		inc.Status.Phase = oncallv1alpha1.PhaseTriggered
	}
	inc.Status.LastError = checkAffectedEdge(ctx, workspace.GetConfig(), inc.Spec.AffectedEdge)
	inc.Status.ObservedGeneration = inc.Generation

	msg := fmt.Sprintf("Incident tracked in phase %s.", inc.Status.Phase)
	if inc.Status.LastError != "" {
		msg = fmt.Sprintf("Incident tracked in phase %s (%s).", inc.Status.Phase, inc.Status.LastError)
	}
	meta.SetStatusCondition(&inc.Status.Conditions, metav1.Condition{
		Type:               oncallv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             inc.Status.Phase,
		Message:            msg,
		ObservedGeneration: inc.Generation,
	})

	if incidentStatusEqual(before, &inc.Status) {
		return ctrl.Result{}, nil
	}
	return ctrl.Result{}, kube.Status().Update(ctx, &inc)
}

func incidentStatusEqual(a, b *oncallv1alpha1.IncidentStatus) bool {
	if a.Phase != b.Phase || a.LastError != b.LastError || a.ObservedGeneration != b.ObservedGeneration {
		return false
	}
	if len(a.Conditions) != len(b.Conditions) {
		return false
	}
	for _, ca := range a.Conditions {
		cb := meta.FindStatusCondition(b.Conditions, ca.Type)
		if cb == nil || cb.Status != ca.Status || cb.Reason != ca.Reason || cb.Message != ca.Message || cb.ObservedGeneration != ca.ObservedGeneration {
			return false
		}
	}
	return true
}

// checkAffectedEdge performs a non-fatal lookup of the referenced edges.railgrid.ai
// KubernetesCluster (enabled by edges.UseKubernetesClusters()). Missing edges
// produce an informational warning on status.lastError without blocking Ready.
func checkAffectedEdge(ctx context.Context, cfg *rest.Config, edgeName string) string {
	trimmed := strings.TrimSpace(edgeName)
	if trimmed == "" || cfg == nil {
		return ""
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return ""
	}
	_, err = dyn.Resource(edges.KubernetesClusters).Get(ctx, trimmed, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Sprintf("affected edge cluster %q not found in workspace", trimmed)
		}
		return ""
	}
	return ""
}
