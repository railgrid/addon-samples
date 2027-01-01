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

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/internal/appsclient"
	"github.com/railgrid/addon-samples/addons/railframe/internal/render"
	"github.com/railgrid/addon-samples/addons/railframe/renders"
	"github.com/railgrid/addon-samples/addons/railframe/scaffold"
)

const maxCaptureStreamFrames = 1800

func verbs(db *database.DB, renderer render.Renderer) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "videoprojects",
			Name:     "seed-scaffold",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !requirePOST(w, r) {
					return
				}
				if !requireAllowed(w, r.Context(), call, videoProjects, call.Name, "", "update") {
					return
				}
				var in struct {
					SeedTemplate string `json:"seedTemplate"`
					Template     string `json:"template"`
					Overwrite    *bool  `json:"overwrite"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}

				vp, rawObj, err := getVideoProject(r.Context(), call, call.Name)
				if err != nil {
					writeKubeError(w, err)
					return
				}

				projectName := resolveProjectName(vp)
				if !requireAllowed(w, r.Context(), call, appsclient.ProjectsGVR, projectName, "", "update") {
					return
				}

				seedTemplate := strings.TrimSpace(in.SeedTemplate)
				if seedTemplate == "" {
					seedTemplate = strings.TrimSpace(in.Template)
				}
				if seedTemplate == "" {
					seedTemplate = vp.Spec.SeedTemplate
				}
				if seedTemplate == "" {
					seedTemplate = railframev1alpha1.SeedMarketingDemo
				}

				overwrite := true
				if in.Overwrite != nil {
					overwrite = *in.Overwrite
				}

				files, err := scaffold.Files(seedTemplate)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "ScaffoldFailed", err.Error())
					return
				}
				if err := appsclient.UploadFiles(r.Context(), call.Config, projectName, files, overwrite); err != nil {
					addon.Fail(w, http.StatusBadGateway, "UploadFilesFailed", err.Error())
					return
				}
				if err := appsclient.SyncDevelopment(r.Context(), call.Config, projectName); err != nil {
					addon.Fail(w, http.StatusBadGateway, "SyncDevelopmentFailed", err.Error())
					return
				}

				vp.Status.ProjectName = projectName
				vp.Status.ScaffoldSeeded = true
				vp.Status.Phase = "SyncingScaffold"
				if err := updateVideoProjectStatus(r.Context(), call, rawObj, vp); err != nil {
					addon.Fail(w, http.StatusInternalServerError, "StatusUpdateFailed", err.Error())
					return
				}

				addon.Result(w, map[string]any{
					"videoProject": vp.Name,
					"projectName":  projectName,
					"seedTemplate": seedTemplate,
					"filesCount":   len(files),
					"overwrite":    overwrite,
					"synced":       true,
				})
			},
		},
		{
			Resource: "videoprojects",
			Name:     "set-preview-access",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !requirePOST(w, r) {
					return
				}
				if !requireAllowed(w, r.Context(), call, videoProjects, call.Name, "", "update") {
					return
				}
				var in struct {
					Mode string `json:"mode"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				mode := strings.ToLower(strings.TrimSpace(in.Mode))
				if mode != "public" && mode != "private" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "mode must be \"public\" or \"private\"")
					return
				}

				vp, rawObj, err := getVideoProject(r.Context(), call, call.Name)
				if err != nil {
					writeKubeError(w, err)
					return
				}

				projectName := resolveProjectName(vp)
				if !requireAllowed(w, r.Context(), call, appsclient.ProjectsGVR, projectName, "", "patch") {
					return
				}

				if err := appsclient.SetProjectPreviewMode(r.Context(), call.Workspace, projectName, mode); err != nil {
					addon.Fail(w, http.StatusServiceUnavailable, "PreviewAccessFailed", err.Error())
					return
				}

				nextSpec := rawObj.DeepCopy()
				if err := unstructured.SetNestedField(nextSpec.Object, mode, "spec", "previewAccess"); err != nil {
					addon.Fail(w, http.StatusInternalServerError, "SpecUpdateFailed", err.Error())
					return
				}
				updatedRaw, err := call.Workspace.Resource(videoProjects).Update(r.Context(), nextSpec, metav1.UpdateOptions{})
				if err != nil {
					addon.Fail(w, http.StatusServiceUnavailable, "SpecUpdateFailed", err.Error())
					return
				}

				vp.Spec.PreviewAccess = mode
				vp.Status.ProjectName = projectName
				vp.Status.PreviewPrivate = mode != "public"
				if err := updateVideoProjectStatus(r.Context(), call, updatedRaw, vp); err != nil {
					addon.Fail(w, http.StatusInternalServerError, "StatusUpdateFailed", err.Error())
					return
				}

				addon.Result(w, map[string]any{
					"videoProject":   vp.Name,
					"projectName":    projectName,
					"mode":           mode,
					"previewPrivate": vp.Status.PreviewPrivate,
				})
			},
		},
		{
			Resource: "videoprojects",
			Name:     "sync-compositions",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !requirePOST(w, r) {
					return
				}
				if !requireAllowed(w, r.Context(), call, videoProjects, call.Name, "", "update") {
					return
				}

				vp, rawObj, err := getVideoProject(r.Context(), call, call.Name)
				if err != nil {
					writeKubeError(w, err)
					return
				}

				projectName := resolveProjectName(vp)
				if !requireAllowed(w, r.Context(), call, appsclient.ProjectsGVR, projectName, "", "get") {
					return
				}
				if !requireAllowed(w, r.Context(), call, appsclient.InstancesGVR, vp.Spec.BrowserInstanceRef, "", "get") {
					return
				}

				info, err := appsclient.GetProject(r.Context(), call.Workspace, projectName)
				if err != nil {
					writeKubeError(w, err)
					return
				}
				browserName, browserErr := appsclient.ResolveBrowser(r.Context(), call.Workspace, vp.Spec.BrowserInstanceRef)

				var manifest *render.Manifest
				var liveErr error
				if browserErr == nil && info.PreviewURL != "" {
					if target, tErr := appsclient.ResolvePreviewTarget(r.Context(), call.Config, projectName, info.PreviewURL, info.PreviewPrivate); tErr == nil {
						manifest, liveErr = renderer.InspectManifest(r.Context(), call.Config, browserName, *target)
					} else {
						liveErr = tErr
					}
				}

				source := "live"
				if manifest == nil {
					// Fallback: statically scan <Composition ...> tags in src/Root.tsx.
					rootSrc, _, found, readErr := appsclient.ReadFileContent(r.Context(), call.Config, projectName, "src/Root.tsx")
					if found && readErr == nil {
						if parsed := ParseCompositionsFromRootTSX(rootSrc); len(parsed) > 0 {
							source = "static"
							manifest = &render.Manifest{
								Compositions:        parsed,
								ActiveCompositionID: parsed[0].ID,
							}
						}
					}
				}

				if manifest == nil {
					if browserErr != nil {
						writeRenderTargetError(w, browserErr)
						return
					}
					if info.PreviewURL == "" {
						addon.Fail(w, http.StatusConflict, "PreviewNotReady", fmt.Sprintf("project %q has no preview URL yet", projectName))
						return
					}
					if liveErr != nil {
						addon.Fail(w, http.StatusBadGateway, "InspectFailed", liveErr.Error())
						return
					}
					addon.Fail(w, http.StatusBadGateway, "InspectFailed", "no compositions discovered")
					return
				}

				vp.Status.ObservedGeneration = vp.Generation
				vp.Status.ProjectName = projectName
				vp.Status.PreviewURL = info.PreviewURL
				vp.Status.PreviewPrivate = info.PreviewPrivate
				if browserName != "" {
					vp.Status.BrowserInstance = browserName
				}
				vp.Status.ScaffoldSeeded = true
				vp.Status.Compositions = manifest.Compositions
				if source == "live" {
					vp.Status.Phase = "Ready"
					apimeta.SetStatusCondition(&vp.Status.Conditions, metav1.Condition{
						Type:               railframev1alpha1.ConditionReady,
						Status:             metav1.ConditionTrue,
						ObservedGeneration: vp.Generation,
						Reason:             "Ready",
						Message:            fmt.Sprintf("Discovered %d composition(s) in %s", len(manifest.Compositions), projectName),
					})
				}
				if err := updateVideoProjectStatus(r.Context(), call, rawObj, vp); err != nil {
					addon.Fail(w, http.StatusInternalServerError, "StatusUpdateFailed", err.Error())
					return
				}

				addon.Result(w, map[string]any{
					"videoProject":        vp.Name,
					"projectName":         projectName,
					"browserInstance":     browserName,
					"activeCompositionId": manifest.ActiveCompositionID,
					"compositions":        manifest.Compositions,
					"audioTracks":         manifest.AudioTracks,
					"sequences":           manifest.Sequences,
					"source":              source,
				})
			},
		},
		{
			Resource: "videoprojects",
			Name:     "capture-frame",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !requirePOST(w, r) {
					return
				}
				if !requireAllowed(w, r.Context(), call, videoProjects, call.Name, "", "get") {
					return
				}
				var in struct {
					CompositionID  string          `json:"compositionId"`
					Frame          int             `json:"frame"`
					Frames         []int           `json:"frames"`
					PropsJSON      string          `json:"propsJson"`
					Props          json.RawMessage `json:"props"`
					Width          int             `json:"width"`
					Height         int             `json:"height"`
					Format         string          `json:"format"`
					SaveStoryboard bool            `json:"saveStoryboard"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				framesToCapture := in.Frames
				if len(framesToCapture) == 0 {
					if in.Frame < 0 {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "frame must be >= 0")
						return
					}
					framesToCapture = []int{in.Frame}
				} else {
					if len(framesToCapture) > 4 {
						addon.Fail(w, http.StatusBadRequest, "BadInput", "at most 4 frames may be captured per capture-frame call")
						return
					}
					for _, f := range framesToCapture {
						if f < 0 {
							addon.Fail(w, http.StatusBadRequest, "BadInput", "all frames must be >= 0")
							return
						}
					}
				}

				vp, _, err := getVideoProject(r.Context(), call, call.Name)
				if err != nil {
					writeKubeError(w, err)
					return
				}

				projectName := resolveProjectName(vp)
				if !requireAllowed(w, r.Context(), call, appsclient.ProjectsGVR, projectName, "", "get") {
					return
				}
				if !requireAllowed(w, r.Context(), call, appsclient.InstancesGVR, vp.Spec.BrowserInstanceRef, "", "get") {
					return
				}
				if in.SaveStoryboard {
					if !requireAllowed(w, r.Context(), call, videoProjects, call.Name, "", "update") {
						return
					}
				}

				compID := resolveCompositionID(vp, in.CompositionID)
				width, height, duration := compositionDimensions(vp, compID, in.Width, in.Height)
				format := normalizeImageFormat(in.Format)
				propsJSON := normalizePropsInput(in.PropsJSON, in.Props)

				target, browserName, err := resolveRenderTarget(r.Context(), call, vp, projectName)
				if err != nil {
					writeRenderTargetError(w, err)
					return
				}

				var captured []render.FrameResult
				err = renderer.CaptureFrames(r.Context(), call.Config, browserName, target, compID, framesToCapture, propsJSON, width, height, format, nil, func(fr render.FrameResult) error {
					captured = append(captured, fr)
					return nil
				})
				if err != nil {
					addon.Fail(w, http.StatusServiceUnavailable, "CaptureFailed", err.Error())
					return
				}

				var renderID string
				if in.SaveStoryboard && db != nil && len(captured) > 0 {
					fps := compositionFPS(vp, compID)
					kfs := make([]renders.KeyframeInput, 0, len(captured))
					for _, fr := range captured {
						kfs = append(kfs, renders.KeyframeInput{
							Frame:     fr.Frame,
							MediaType: fr.MediaType,
							Data:      fr.Data,
						})
					}
					rec, err := renders.Create(r.Context(), db.Workspace(call.Cluster), renders.Render{
						VideoProjectUID: string(vp.UID),
						VideoProject:    vp.Name,
						CompositionID:   compID,
						Mode:            "storyboard",
						FPS:             fps,
						Width:           width,
						Height:          height,
						DurationFrames:  duration,
						PropsJSON:       propsJSON,
						CreatedBy:       callerDisplayName(r.Context(), call),
					}, kfs)
					if err != nil {
						addon.Fail(w, http.StatusInternalServerError, "PersistRenderFailed", err.Error())
						return
					}
					renderID = rec.ID
				}

				if len(in.Frames) == 0 && len(captured) > 0 {
					fr := captured[0]
					out := map[string]any{
						"compositionId": compID,
						"frame":         fr.Frame,
						"width":         fr.Width,
						"height":        fr.Height,
						"mediaType":     fr.MediaType,
						"imageBase64":   base64.StdEncoding.EncodeToString(fr.Data),
					}
					if renderID != "" {
						out["renderId"] = renderID
					}
					addon.Result(w, out)
					return
				}

				frameItems := make([]map[string]any, 0, len(captured))
				for _, fr := range captured {
					b64 := base64.StdEncoding.EncodeToString(fr.Data)
					frameItems = append(frameItems, map[string]any{
						"frame":       fr.Frame,
						"width":       fr.Width,
						"height":      fr.Height,
						"mediaType":   fr.MediaType,
						"mimeType":    fr.MediaType,
						"imageBase64": b64,
						"dataBase64":  b64,
					})
				}
				out := map[string]any{
					"compositionId": compID,
					"frames":        frameItems,
				}
				if renderID != "" {
					out["renderId"] = renderID
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "videoprojects",
			Name:     "capture-frames",
			ReadOnly: true,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !requirePOST(w, r) {
					return
				}
				if !requireAllowed(w, r.Context(), call, videoProjects, call.Name, "", "get") {
					return
				}
				var in struct {
					CompositionID string          `json:"compositionId"`
					StartFrame    int             `json:"startFrame"`
					EndFrame      int             `json:"endFrame"`
					Step          int             `json:"step"`
					Frames        []int           `json:"frames"`
					PropsJSON     string          `json:"propsJson"`
					Props         json.RawMessage `json:"props"`
					Width         int             `json:"width"`
					Height        int             `json:"height"`
					Format        string          `json:"format"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}

				vp, _, err := getVideoProject(r.Context(), call, call.Name)
				if err != nil {
					writeKubeError(w, err)
					return
				}

				projectName := resolveProjectName(vp)
				if !requireAllowed(w, r.Context(), call, appsclient.ProjectsGVR, projectName, "", "get") {
					return
				}
				if !requireAllowed(w, r.Context(), call, appsclient.InstancesGVR, vp.Spec.BrowserInstanceRef, "", "get") {
					return
				}

				compID := resolveCompositionID(vp, in.CompositionID)
				width, height, duration := compositionDimensions(vp, compID, in.Width, in.Height)
				format := normalizeImageFormat(in.Format)
				propsJSON := normalizePropsInput(in.PropsJSON, in.Props)

				frames := in.Frames
				if len(frames) == 0 {
					start := in.StartFrame
					if start < 0 {
						start = 0
					}
					end := in.EndFrame
					if end <= 0 {
						end = duration - 1
					}
					if end < start {
						end = start
					}
					step := in.Step
					if step <= 0 {
						step = 1
					}
					for f := start; f <= end; f += step {
						frames = append(frames, f)
					}
				}
				if len(frames) == 0 {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "no frames requested")
					return
				}
				if len(frames) > maxCaptureStreamFrames {
					addon.Fail(w, http.StatusBadRequest, "BadInput", fmt.Sprintf("requested %d frames exceeds limit of %d", len(frames), maxCaptureStreamFrames))
					return
				}

				target, browserName, err := resolveRenderTarget(r.Context(), call, vp, projectName)
				if err != nil {
					writeRenderTargetError(w, err)
					return
				}

				w.Header().Set("Content-Type", "application/x-ndjson")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Accel-Buffering", "no")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)

				flusher, _ := w.(http.Flusher)
				writeLine := func(v any) error {
					b, err := json.Marshal(v)
					if err != nil {
						return err
					}
					b = append(b, '\n')
					if _, err := w.Write(b); err != nil {
						return err
					}
					if flusher != nil {
						flusher.Flush()
					}
					return nil
				}

				startSent := false
				sendStart := func(m *render.Manifest) error {
					if startSent {
						return nil
					}
					startSent = true
					var audioTracks []render.AudioTrackManifest
					var sequences []render.SequenceMarker
					if m != nil {
						audioTracks = m.AudioTracks
						sequences = m.Sequences
					}
					return writeLine(map[string]any{
						"type":          "start",
						"compositionId": compID,
						"totalFrames":   len(frames),
						"width":         width,
						"height":        height,
						"format":        format,
						"audioTracks":   audioTracks,
						"sequences":     sequences,
					})
				}

				captured := 0
				sendFrame := func(fr render.FrameResult) error {
					if !startSent {
						_ = sendStart(nil)
					}
					idx := captured
					captured++
					return writeLine(map[string]any{
						"type":        "frame",
						"index":       idx,
						"frame":       fr.Frame,
						"width":       fr.Width,
						"height":      fr.Height,
						"mediaType":   fr.MediaType,
						"imageBase64": base64.StdEncoding.EncodeToString(fr.Data),
					})
				}
				sendComplete := func(m *render.Manifest) error {
					if m == nil || (len(m.AudioTracks) == 0 && len(m.Sequences) == 0) {
						return nil
					}
					return writeLine(map[string]any{
						"type":        "audioManifest",
						"audioTracks": m.AudioTracks,
						"sequences":   m.Sequences,
					})
				}
				if fmr, ok := renderer.(render.FinalManifestRenderer); ok {
					err = fmr.CaptureFramesWithCompletion(r.Context(), call.Config, browserName, target, compID, frames, propsJSON, width, height, format, func(m *render.Manifest) error {
						return sendStart(m)
					}, sendFrame, sendComplete)
				} else {
					err = renderer.CaptureFrames(r.Context(), call.Config, browserName, target, compID, frames, propsJSON, width, height, format, func(m *render.Manifest) error {
						return sendStart(m)
					}, sendFrame)
				}
				if !startSent {
					_ = sendStart(nil)
				}
				if err != nil {
					_ = writeLine(map[string]any{
						"type":     "error",
						"error":    err.Error(),
						"captured": captured,
					})
					return
				}
				_ = writeLine(map[string]any{
					"type":     "done",
					"captured": captured,
				})
			},
		},
	}
}

var (
	folderOrItemRegex = regexp.MustCompile(`(?s)<Folder\b([^>]*)>|</Folder>|<(Composition|Still)\b([^>]*)/?>`)
	strAttrRegex      = regexp.MustCompile(`(\w+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	numAttrRegex      = regexp.MustCompile(`(\w+)\s*=\s*\{\s*(\d+)\s*\}`)
)

// ParseCompositionsFromRootTSX statically extracts <Composition ... /> and
// <Still ... /> metadata (including enclosing <Folder name="..."> paths) from
// src/Root.tsx as a fallback when the live Vite preview is not yet running.
func ParseCompositionsFromRootTSX(source string) []railframev1alpha1.CompositionSummary {
	matches := folderOrItemRegex.FindAllStringSubmatch(source, -1)
	if len(matches) == 0 {
		return nil
	}
	var folders []string
	out := make([]railframev1alpha1.CompositionSummary, 0, len(matches))
	parseStrAttrs := func(raw string) map[string]string {
		res := map[string]string{}
		for _, sm := range strAttrRegex.FindAllStringSubmatch(raw, -1) {
			val := sm[2]
			if val == "" {
				val = sm[3]
			}
			res[sm[1]] = val
		}
		return res
	}
	for _, m := range matches {
		token := m[0]
		if strings.HasPrefix(token, "</Folder") {
			if len(folders) > 0 {
				folders = folders[:len(folders)-1]
			}
			continue
		}
		if strings.HasPrefix(token, "<Folder") {
			attrs := parseStrAttrs(m[1])
			name := strings.TrimSpace(attrs["name"])
			if name != "" {
				folders = append(folders, name)
			}
			continue
		}
		tag := m[2]
		attrsRaw := m[3]
		strAttrs := parseStrAttrs(attrsRaw)
		numAttrs := map[string]int{}
		for _, nm := range numAttrRegex.FindAllStringSubmatch(attrsRaw, -1) {
			if n, err := strconv.Atoi(nm[2]); err == nil {
				numAttrs[nm[1]] = n
			}
		}
		id := strings.TrimSpace(strAttrs["id"])
		if id == "" {
			continue
		}
		isStill := tag == "Still"
		kind := "composition"
		if isStill {
			kind = "still"
		}
		fps := numAttrs["fps"]
		if fps <= 0 {
			if isStill {
				fps = 1
			} else {
				fps = 30
			}
		}
		width := numAttrs["width"]
		if width <= 0 {
			width = 1280
		}
		height := numAttrs["height"]
		if height <= 0 {
			height = 720
		}
		duration := numAttrs["durationInFrames"]
		if duration <= 0 {
			if isStill {
				duration = 1
			} else {
				duration = 150
			}
		}
		title := strings.TrimSpace(strAttrs["title"])
		if title == "" {
			title = id
		}
		out = append(out, railframev1alpha1.CompositionSummary{
			ID:               id,
			Title:            title,
			Kind:             kind,
			Folder:           strings.Join(folders, "/"),
			FPS:              fps,
			Width:            width,
			Height:           height,
			DurationInFrames: duration,
		})
	}
	return out
}

func writeRenderTargetError(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case errors.Is(err, appsclient.ErrBrowserProvisioning):
		w.Header().Set("Retry-After", "5")
		addon.Fail(w, http.StatusServiceUnavailable, "BrowserProvisioning", msg)
	case strings.Contains(strings.ToLower(msg), "not ready") || strings.Contains(strings.ToLower(msg), "no preview url"):
		addon.Fail(w, http.StatusConflict, "PreviewNotReady", msg)
	default:
		addon.Fail(w, http.StatusServiceUnavailable, "PreviewUnavailable", msg)
	}
}

func normalizePropsInput(propsJSON string, propsRaw json.RawMessage) string {
	if strings.TrimSpace(propsJSON) != "" {
		return strings.TrimSpace(propsJSON)
	}
	trimmed := strings.TrimSpace(string(propsRaw))
	if trimmed != "" && trimmed != "null" {
		return trimmed
	}
	return ""
}

func callerDisplayName(ctx context.Context, call addon.Call) string {
	createdBy := ""
	if call.Caller != nil {
		createdBy = call.Caller.GetName()
	}
	if id, err := call.ResolveCaller(ctx); err == nil {
		if id.Email != "" {
			return id.Email
		}
		if id.DisplayName != "" {
			return id.DisplayName
		}
	}
	return createdBy
}

func requirePOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s expects POST", r.Method))
	return false
}

func requireAllowed(w http.ResponseWriter, ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, subresource, verb string) bool {
	err := call.RequireAllowed(ctx, gvr, name, subresource, verb)
	if err == nil {
		return true
	}
	if errors.Is(err, addon.ErrForbidden) {
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
		return false
	}
	addon.Fail(w, http.StatusBadGateway, "AccessReviewFailed", err.Error())
	return false
}

func getVideoProject(ctx context.Context, call addon.Call, name string) (*railframev1alpha1.VideoProject, *unstructured.Unstructured, error) {
	rawObj, err := call.Workspace.Resource(videoProjects).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, nil, err
	}
	var vp railframev1alpha1.VideoProject
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(rawObj.Object, &vp); err != nil {
		return nil, nil, err
	}
	return &vp, rawObj, nil
}

func updateVideoProjectStatus(ctx context.Context, call addon.Call, rawObj *unstructured.Unstructured, vp *railframev1alpha1.VideoProject) error {
	updatedMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(vp)
	if err != nil {
		return err
	}
	next := rawObj.DeepCopy()
	next.Object["status"] = updatedMap["status"]
	_, err = call.Workspace.Resource(videoProjects).UpdateStatus(ctx, next, metav1.UpdateOptions{})
	return err
}

func writeKubeError(w http.ResponseWriter, err error) {
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
		return
	}
	addon.Fail(w, http.StatusServiceUnavailable, "KubeError", err.Error())
}

func resolveProjectName(vp *railframev1alpha1.VideoProject) string {
	if vp.Status.ProjectName != "" {
		return vp.Status.ProjectName
	}
	if strings.TrimSpace(vp.Spec.ProjectRef) != "" {
		return strings.TrimSpace(vp.Spec.ProjectRef)
	}
	return vp.Name
}

func resolveCompositionID(vp *railframev1alpha1.VideoProject, requested string) string {
	if strings.TrimSpace(requested) != "" {
		return strings.TrimSpace(requested)
	}
	if strings.TrimSpace(vp.Spec.DefaultComposition) != "" {
		return strings.TrimSpace(vp.Spec.DefaultComposition)
	}
	if len(vp.Status.Compositions) > 0 {
		return vp.Status.Compositions[0].ID
	}
	return ""
}

func compositionFPS(vp *railframev1alpha1.VideoProject, compID string) int {
	for _, c := range vp.Status.Compositions {
		if c.ID == compID && c.FPS > 0 {
			return c.FPS
		}
	}
	return 30
}

func compositionDimensions(vp *railframev1alpha1.VideoProject, compID string, reqWidth, reqHeight int) (int, int, int) {
	width, height, duration := 1280, 720, 150
	for _, c := range vp.Status.Compositions {
		if c.ID == compID || (compID == "" && c.ID != "") {
			if c.Width > 0 {
				width = c.Width
			}
			if c.Height > 0 {
				height = c.Height
			}
			if c.DurationInFrames > 0 {
				duration = c.DurationInFrames
			}
			break
		}
	}
	if reqWidth > 0 {
		width = reqWidth
	}
	if reqHeight > 0 {
		height = reqHeight
	}
	return width, height, duration
}

func normalizeImageFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "png":
		return "png"
	default:
		return "jpeg"
	}
}

func resolveRenderTarget(ctx context.Context, call addon.Call, vp *railframev1alpha1.VideoProject, projectName string) (appsclient.PreviewTarget, string, error) {
	info, err := appsclient.GetProject(ctx, call.Workspace, projectName)
	if err != nil {
		return appsclient.PreviewTarget{}, "", err
	}
	browserName := vp.Status.BrowserInstance
	if browserName == "" {
		browserName, err = appsclient.ResolveBrowser(ctx, call.Workspace, vp.Spec.BrowserInstanceRef)
		if err != nil {
			return appsclient.PreviewTarget{}, "", err
		}
	}
	target, err := appsclient.ResolvePreviewTarget(ctx, call.Config, projectName, info.PreviewURL, info.PreviewPrivate)
	if err != nil {
		return appsclient.PreviewTarget{}, "", err
	}
	return *target, browserName, nil
}
