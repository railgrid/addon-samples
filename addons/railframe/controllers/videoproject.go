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

// Package controllers reconciles VideoProject and RenderJob objects across
// workspaces bound to Railframe.
package controllers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/internal/appsclient"
	"github.com/railgrid/addon-samples/addons/railframe/internal/render"
	"github.com/railgrid/addon-samples/addons/railframe/renders"
	"github.com/railgrid/addon-samples/addons/railframe/scaffold"
)

const videoProjectFinalizer = "railframe.samples.railgrid.ai/renders-cleanup"

// SetupVideoProjects wires the VideoProject reconciler into the multicluster manager.
func SetupVideoProjects(db *database.DB, renderer render.Renderer) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("railframe-videoproject").
			For(&railframev1alpha1.VideoProject{}).
			Complete(&videoProjectReconciler{
				manager:  mgr,
				db:       db,
				renderer: renderer,
			})
	}
}

type videoProjectReconciler struct {
	manager  mcmanager.Manager
	db       *database.DB
	renderer render.Renderer
}

func (r *videoProjectReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	cl, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	c := cl.GetClient()

	var vp railframev1alpha1.VideoProject
	if err := c.Get(ctx, req.NamespacedName, &vp); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !vp.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&vp, videoProjectFinalizer) {
			if r.db != nil {
				if err := renders.DeleteByProjectUID(ctx, r.db.Workspace(string(req.ClusterName)), string(vp.UID)); err != nil {
					return ctrl.Result{}, err
				}
			}
			controllerutil.RemoveFinalizer(&vp, videoProjectFinalizer)
			if err := c.Update(ctx, &vp); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if !controllerutil.ContainsFinalizer(&vp, videoProjectFinalizer) {
		controllerutil.AddFinalizer(&vp, videoProjectFinalizer)
		if err := c.Update(ctx, &vp); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	readyCond := apimeta.FindStatusCondition(vp.Status.Conditions, railframev1alpha1.ConditionReady)
	if readyCond != nil &&
		readyCond.Status == metav1.ConditionTrue &&
		vp.Status.ObservedGeneration == vp.Generation &&
		len(vp.Status.Compositions) > 0 {
		return ctrl.Result{}, nil
	}

	dyn, err := dynamic.NewForConfig(cl.GetConfig())
	if err != nil {
		return ctrl.Result{}, err
	}

	projectName := strings.TrimSpace(vp.Spec.ProjectRef)
	attached := projectName != ""
	if !attached {
		projectName = vp.Name
	}

	updateStatus := func(phase, reason, msg string, ready bool) error {
		status := metav1.ConditionFalse
		if ready {
			status = metav1.ConditionTrue
		}
		vp.Status.ObservedGeneration = vp.Generation
		vp.Status.Phase = phase
		apimeta.SetStatusCondition(&vp.Status.Conditions, metav1.Condition{
			Type:               railframev1alpha1.ConditionReady,
			Status:             status,
			ObservedGeneration: vp.Generation,
			Reason:             reason,
			Message:            msg,
		})
		return c.Status().Update(ctx, &vp)
	}

	info, err := appsclient.GetProject(ctx, dyn, projectName)
	if apierrors.IsNotFound(err) {
		vp.Status.ProjectName = projectName
		if !attached {
			if createErr := appsclient.CreateProject(ctx, dyn, cl.GetConfig(), projectName, vp.Spec.DisplayName, vp.Spec.Description); createErr != nil {
				_ = updateStatus("CreatingProject", "CreateProjectFailed", createErr.Error(), false)
				return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
			}
			if err := updateStatus("CreatingProject", "CreatingProject", fmt.Sprintf("Creating simple-webapp project %q", projectName), false); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: 3 * time.Second}, nil
		}
		if err := updateStatus("ProjectNotFound", "ProjectNotFound", fmt.Sprintf("Referenced project %q was not found", projectName), false); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}
	if err != nil {
		_ = updateStatus("ProjectError", "GetProjectFailed", err.Error(), false)
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	vp.Status.ProjectName = projectName
	vp.Status.PreviewURL = info.PreviewURL
	vp.Status.PreviewPrivate = info.PreviewPrivate

	if !attached && info.Labels[railframev1alpha1.VideoProjectLabel] != vp.Name {
		_ = appsclient.LabelProjectVideoProject(ctx, dyn, projectName, vp.Name)
	}

	// Default dedicated Railframe backing projects to public dev preview (unless
	// the VideoProject explicitly requests private) so Live Studio embeds work
	// cleanly in all browsers without third-party cookie auth stalls.
	desiredMode := vp.Spec.PreviewAccess
	if desiredMode == "" && !attached && !vp.Status.ScaffoldSeeded {
		desiredMode = "public"
	}
	if desiredMode == "public" && info.PreviewPrivate {
		if pErr := appsclient.SetProjectPreviewMode(ctx, dyn, projectName, "public"); pErr == nil {
			vp.Status.PreviewPrivate = false
			info.PreviewPrivate = false
		}
	} else if desiredMode == "private" && !info.PreviewPrivate {
		if pErr := appsclient.SetProjectPreviewMode(ctx, dyn, projectName, "private"); pErr == nil {
			vp.Status.PreviewPrivate = true
			info.PreviewPrivate = true
		}
	}

	if !vp.Status.ScaffoldSeeded {
		files, err := appsclient.ListFiles(ctx, cl.GetConfig(), projectName)
		if err != nil {
			_ = updateStatus("SeedingScaffold", "ListFilesFailed", err.Error(), false)
			return ctrl.Result{RequeueAfter: 4 * time.Second}, nil
		}
		if _, exists := files["src/Root.tsx"]; exists {
			vp.Status.ScaffoldSeeded = true
		} else if !attached {
			seedFiles, err := scaffold.Files(vp.Spec.SeedTemplate)
			if err != nil {
				_ = updateStatus("SeedingScaffold", "ScaffoldLoadFailed", err.Error(), false)
				return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
			}
			if err := appsclient.UploadFiles(ctx, cl.GetConfig(), projectName, seedFiles, true); err != nil {
				_ = updateStatus("SeedingScaffold", "UploadFilesFailed", err.Error(), false)
				return ctrl.Result{RequeueAfter: 4 * time.Second}, nil
			}
			if err := appsclient.SyncDevelopment(ctx, cl.GetConfig(), projectName); err != nil {
				_ = updateStatus("SyncingScaffold", "SyncFailed", err.Error(), false)
				return ctrl.Result{RequeueAfter: 4 * time.Second}, nil
			}
			vp.Status.ScaffoldSeeded = true
			if err := updateStatus("SyncingScaffold", "SyncingScaffold", "Seeded Railframe studio template and triggered dev sync", false); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: 4 * time.Second}, nil
		} else {
			if err := updateStatus("MissingRailframeRoot", "MissingRailframeRoot", fmt.Sprintf("Attached project %q has no src/Root.tsx; run seed-scaffold to install the Railframe runtime", projectName), false); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: 15 * time.Second}, nil
		}
	}

	browserName, err := appsclient.ResolveBrowser(ctx, dyn, vp.Spec.BrowserInstanceRef)
	if err != nil {
		phase := "BrowserError"
		reason := "BrowserFailed"
		if errors.Is(err, appsclient.ErrBrowserProvisioning) {
			phase = "ProvisioningBrowser"
			reason = "ProvisioningBrowser"
		}
		if uErr := updateStatus(phase, reason, err.Error(), false); uErr != nil {
			return ctrl.Result{}, uErr
		}
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}
	vp.Status.BrowserInstance = browserName

	if info.PreviewURL == "" {
		if err := updateStatus("StartingPreview", "StartingPreview", fmt.Sprintf("Waiting for development preview URL on %q", projectName), false); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	target, err := appsclient.ResolvePreviewTarget(ctx, cl.GetConfig(), projectName, info.PreviewURL, info.PreviewPrivate)
	if err != nil {
		if uErr := updateStatus("AuthorizingPreview", "AuthorizingPreview", err.Error(), false); uErr != nil {
			return ctrl.Result{}, uErr
		}
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	manifest, err := r.renderer.InspectManifest(ctx, cl.GetConfig(), browserName, *target)
	if err != nil {
		if uErr := updateStatus("Inspecting", "InspectFailed", err.Error(), false); uErr != nil {
			return ctrl.Result{}, uErr
		}
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	vp.Status.Compositions = manifest.Compositions
	if err := updateStatus("Ready", "Ready", fmt.Sprintf("Discovered %d composition(s) in %s", len(manifest.Compositions), projectName), true); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}
