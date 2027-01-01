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
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/silence"
)

// SilenceRequestReconciler initializes new SilenceRequests to PendingApproval
// and expires Active silences using TTL RequeueAfter (no background tickers).
type SilenceRequestReconciler struct {
	manager mcmanager.Manager
	now     func() time.Time
}

// SetupSilenceRequests registers the SilenceRequest reconciler on mgr.
func SetupSilenceRequests() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("silencerequest").
			For(&obsv1alpha1.SilenceRequest{}).
			Complete(&SilenceRequestReconciler{manager: mgr, now: time.Now})
	}
}

func (r *SilenceRequestReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var sr obsv1alpha1.SilenceRequest
	if err := kube.Get(ctx, req.NamespacedName, &sr); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !sr.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	changed, requeueAfter := silence.EvaluateReconcile(&sr, r.now())
	if changed {
		if err := kube.Status().Update(ctx, &sr); err != nil {
			return ctrl.Result{}, err
		}
	}
	if requeueAfter > 0 {
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}
	return ctrl.Result{}, nil
}
