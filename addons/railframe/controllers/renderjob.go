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
	"errors"
	"fmt"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	ctrl "sigs.k8s.io/controller-runtime"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/internal/appsclient"
	"github.com/railgrid/addon-samples/addons/railframe/internal/render"
	"github.com/railgrid/addon-samples/addons/railframe/renders"
)

// SetupRenderJobs wires the RenderJob reconciler into the multicluster manager.
func SetupRenderJobs(db *database.DB, renderer render.Renderer) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("railframe-renderjob").
			For(&railframev1alpha1.RenderJob{}).
			Complete(&renderJobReconciler{
				manager:  mgr,
				db:       db,
				renderer: renderer,
			})
	}
}

type renderJobReconciler struct {
	manager  mcmanager.Manager
	db       *database.DB
	renderer render.Renderer
}

func (r *renderJobReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	cl, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	c := cl.GetClient()

	var job railframev1alpha1.RenderJob
	if err := c.Get(ctx, req.NamespacedName, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if job.Status.ObservedGeneration == job.Generation &&
		(job.Status.Phase == "Completed" || job.Status.Phase == "Failed") {
		return ctrl.Result{}, nil
	}

	failJob := func(reason, msg string) (ctrl.Result, error) {
		job.Status.ObservedGeneration = job.Generation
		job.Status.Phase = "Failed"
		job.Status.Error = msg
		apimeta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
			Type:               railframev1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			ObservedGeneration: job.Generation,
			Reason:             reason,
			Message:            msg,
		})
		if err := c.Status().Update(ctx, &job); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	var vp railframev1alpha1.VideoProject
	if err := c.Get(ctx, types.NamespacedName{Name: job.Spec.VideoProjectRef}, &vp); err != nil {
		if apierrors.IsNotFound(err) {
			return failJob("VideoProjectNotFound", fmt.Sprintf("VideoProject %q was not found", job.Spec.VideoProjectRef))
		}
		return ctrl.Result{}, err
	}

	mode := job.Spec.Mode
	if mode == "" {
		mode = "storyboard"
	}
	if mode == "mp4-client" {
		job.Status.ObservedGeneration = job.Generation
		job.Status.Phase = "Completed"
		job.Status.Error = ""
		apimeta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
			Type:               railframev1alpha1.ConditionReady,
			Status:             metav1.ConditionTrue,
			ObservedGeneration: job.Generation,
			Reason:             "Completed",
			Message:            "Client-side MP4 render recorded",
		})
		if err := c.Status().Update(ctx, &job); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	projectName := strings.TrimSpace(vp.Status.ProjectName)
	if projectName == "" {
		projectName = strings.TrimSpace(vp.Spec.ProjectRef)
	}
	if projectName == "" {
		projectName = vp.Name
	}

	dyn, err := dynamic.NewForConfig(cl.GetConfig())
	if err != nil {
		return ctrl.Result{}, err
	}

	info, err := appsclient.GetProject(ctx, dyn, projectName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			job.Status.ObservedGeneration = job.Generation
			job.Status.Phase = "Pending"
			apimeta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
				Type:               railframev1alpha1.ConditionReady,
				Status:             metav1.ConditionFalse,
				ObservedGeneration: job.Generation,
				Reason:             "WaitingForProject",
				Message:            fmt.Sprintf("Waiting for apps project %q", projectName),
			})
			_ = c.Status().Update(ctx, &job)
			return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
		}
		return failJob("GetProjectFailed", err.Error())
	}

	browserName := vp.Status.BrowserInstance
	if browserName == "" {
		browserName, err = appsclient.ResolveBrowser(ctx, dyn, vp.Spec.BrowserInstanceRef)
		if err != nil {
			if errors.Is(err, appsclient.ErrBrowserProvisioning) {
				job.Status.ObservedGeneration = job.Generation
				job.Status.Phase = "Pending"
				apimeta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
					Type:               railframev1alpha1.ConditionReady,
					Status:             metav1.ConditionFalse,
					ObservedGeneration: job.Generation,
					Reason:             "ProvisioningBrowser",
					Message:            err.Error(),
				})
				_ = c.Status().Update(ctx, &job)
				return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
			}
			return failJob("BrowserError", err.Error())
		}
	}

	if info.PreviewURL == "" {
		job.Status.ObservedGeneration = job.Generation
		job.Status.Phase = "Pending"
		apimeta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
			Type:               railframev1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			ObservedGeneration: job.Generation,
			Reason:             "WaitingForPreview",
			Message:            fmt.Sprintf("Waiting for preview URL on %q", projectName),
		})
		_ = c.Status().Update(ctx, &job)
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	target, err := appsclient.ResolvePreviewTarget(ctx, cl.GetConfig(), projectName, info.PreviewURL, info.PreviewPrivate)
	if err != nil {
		return failJob("PreviewAccessFailed", err.Error())
	}

	fps, width, height, duration := 30, 1280, 720, 150
	for _, comp := range vp.Status.Compositions {
		if comp.ID == job.Spec.CompositionID {
			if comp.FPS > 0 {
				fps = comp.FPS
			}
			if comp.Width > 0 {
				width = comp.Width
			}
			if comp.Height > 0 {
				height = comp.Height
			}
			if comp.DurationInFrames > 0 {
				duration = comp.DurationInFrames
			}
			break
		}
	}
	if job.Spec.FPS > 0 {
		fps = job.Spec.FPS
	}
	if job.Spec.Width > 0 {
		width = job.Spec.Width
	}
	if job.Spec.Height > 0 {
		height = job.Spec.Height
	}

	startFrame := job.Spec.StartFrame
	if startFrame < 0 {
		startFrame = 0
	}
	endFrame := job.Spec.EndFrame
	if endFrame <= 0 {
		endFrame = duration - 1
	}
	if endFrame < startFrame {
		endFrame = startFrame
	}
	kfCount := job.Spec.KeyframeCount
	if kfCount <= 0 {
		kfCount = 6
	}
	if kfCount > 24 {
		kfCount = 24
	}

	frames := appsclient.SampleFrames(startFrame, endFrame, kfCount)

	job.Status.ObservedGeneration = job.Generation
	job.Status.Phase = "Capturing"
	job.Status.TotalFrames = len(frames)
	job.Status.FramesCaptured = 0
	job.Status.Error = ""
	apimeta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
		Type:               railframev1alpha1.ConditionReady,
		Status:             metav1.ConditionFalse,
		ObservedGeneration: job.Generation,
		Reason:             "Capturing",
		Message:            fmt.Sprintf("Capturing %d storyboard keyframe(s)", len(frames)),
	})
	if err := c.Status().Update(ctx, &job); err != nil {
		return ctrl.Result{}, err
	}

	keyframes := make([]renders.KeyframeInput, 0, len(frames))
	err = r.renderer.CaptureFrames(ctx, cl.GetConfig(), browserName, *target, job.Spec.CompositionID, frames, job.Spec.PropsJSON, width, height, "jpeg", nil, func(fr render.FrameResult) error {
		keyframes = append(keyframes, renders.KeyframeInput{
			Frame:     fr.Frame,
			MediaType: fr.MediaType,
			Data:      fr.Data,
		})
		return nil
	})
	if err != nil {
		return failJob("CaptureFailed", err.Error())
	}

	if r.db != nil {
		rec, err := renders.Create(ctx, r.db.Workspace(string(req.ClusterName)), renders.Render{
			VideoProjectUID: string(vp.UID),
			VideoProject:    vp.Name,
			CompositionID:   job.Spec.CompositionID,
			Mode:            "storyboard",
			FPS:             fps,
			Width:           width,
			Height:          height,
			DurationFrames:  endFrame - startFrame + 1,
			PropsJSON:       job.Spec.PropsJSON,
			CreatedBy:       "renderjob/" + job.Name,
		}, keyframes)
		if err != nil {
			return failJob("PersistRenderFailed", err.Error())
		}
		job.Status.RenderID = rec.ID
	}

	job.Status.ObservedGeneration = job.Generation
	job.Status.Phase = "Completed"
	job.Status.FramesCaptured = len(keyframes)
	job.Status.TotalFrames = len(frames)
	job.Status.Error = ""
	apimeta.SetStatusCondition(&job.Status.Conditions, metav1.Condition{
		Type:               railframev1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		ObservedGeneration: job.Generation,
		Reason:             "Completed",
		Message:            fmt.Sprintf("Captured %d storyboard keyframe(s)", len(keyframes)),
	})
	if err := c.Status().Update(ctx, &job); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}
