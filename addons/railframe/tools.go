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
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/internal/appsclient"
	"github.com/railgrid/addon-samples/addons/railframe/internal/render"
	"github.com/railgrid/addon-samples/addons/railframe/renders"
)

const maxToolImageBytes = 2 << 20

var slugInvalidRegex = regexp.MustCompile(`[^a-z0-9]+`)

func slugifyProjectName(displayName string) string {
	s := strings.ToLower(strings.TrimSpace(displayName))
	s = slugInvalidRegex.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if s == "" {
		return "video-project"
	}
	return s
}

func boolPtr(v bool) *bool { return &v }

func toolReadOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:  true,
		OpenWorldHint: boolPtr(false),
	}
}

func toolMutate() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(false),
	}
}

func tools(db *database.DB, renderer render.Renderer) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "create_video_project",
			Title:       "Create Video Project",
			Description: "Create a Railframe VideoProject backed by a new or existing apps.ai.railgrid.ai simple-webapp Project.",
			Annotations: toolMutate(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"displayName"},
				"properties": map[string]any{
					"name": map[string]any{
						"type":        "string",
						"description": "Optional DNS-1123 kebab-case name for the VideoProject (derived from displayName if omitted).",
					},
					"displayName": map[string]any{
						"type":        "string",
						"description": "Human-readable title for the VideoProject.",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "Optional summary of the video project.",
					},
					"projectRef": map[string]any{
						"type":        "string",
						"description": "Optional existing apps.ai.railgrid.ai Project name to attach instead of creating a new one.",
					},
					"seedTemplate": map[string]any{
						"type":        "string",
						"enum":        []string{"marketing-demo", "blank"},
						"description": "Starter template when creating a new project (defaults to marketing-demo).",
					},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var in struct {
					Name         string `json:"name"`
					DisplayName  string `json:"displayName"`
					Description  string `json:"description"`
					ProjectRef   string `json:"projectRef"`
					SeedTemplate string `json:"seedTemplate"`
				}
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
				in.DisplayName = strings.TrimSpace(in.DisplayName)
				in.Name = strings.TrimSpace(in.Name)
				if in.Name == "" && in.DisplayName != "" {
					in.Name = slugifyProjectName(in.DisplayName)
				}
				in.ProjectRef = strings.TrimSpace(in.ProjectRef)
				if in.Name == "" || in.DisplayName == "" {
					return nil, errors.New("displayName is required")
				}
				if err := call.RequireAllowed(ctx, videoProjects, "", "", "create"); err != nil {
					return nil, err
				}
				if in.ProjectRef != "" {
					if err := call.RequireAllowed(ctx, appsclient.ProjectsGVR, in.ProjectRef, "", "get"); err != nil {
						return nil, err
					}
				} else {
					if err := call.RequireAllowed(ctx, appsclient.StudiosGVR, "", "create-project", "create"); err != nil {
						return nil, err
					}
				}

				seed := strings.TrimSpace(in.SeedTemplate)
				if seed == "" {
					seed = railframev1alpha1.SeedMarketingDemo
				}

				spec := map[string]any{
					"displayName":  in.DisplayName,
					"seedTemplate": seed,
				}
				if in.Description != "" {
					spec["description"] = in.Description
				}
				if in.ProjectRef != "" {
					spec["projectRef"] = in.ProjectRef
				}

				obj := &unstructured.Unstructured{
					Object: map[string]any{
						"apiVersion": railframev1alpha1.SchemeGroupVersion.String(),
						"kind":       "VideoProject",
						"metadata": map[string]any{
							"name": in.Name,
						},
						"spec": spec,
					},
				}

				created, err := call.Workspace.Resource(videoProjects).Create(ctx, obj, metav1.CreateOptions{})
				if err != nil {
					if apierrors.IsAlreadyExists(err) {
						return nil, fmt.Errorf("VideoProject %q already exists", in.Name)
					}
					return nil, err
				}

				return map[string]any{
					"videoProject": created.GetName(),
					"name":         created.GetName(),
					"displayName":  in.DisplayName,
					"projectRef":   in.ProjectRef,
					"seedTemplate": seed,
					"message":      "VideoProject created. The controller is provisioning the backing apps project, Railframe runtime, and headless browser; check its status or list_compositions shortly.",
				}, nil
			},
		},
		{
			Name:        "list_compositions",
			Title:       "List Compositions",
			Description: "List registered React/TSX compositions for a VideoProject, optionally refreshing live from its running preview.",
			Annotations: toolReadOnly(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"videoProject"},
				"properties": map[string]any{
					"videoProject": map[string]any{
						"type":        "string",
						"description": "Name of the VideoProject resource.",
					},
					"refresh": map[string]any{
						"type":        "boolean",
						"description": "If true, inspect the running preview with Playwright to refresh compositions.",
					},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var in struct {
					VideoProject string `json:"videoProject"`
					Refresh      bool   `json:"refresh"`
				}
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
				in.VideoProject = strings.TrimSpace(in.VideoProject)
				if in.VideoProject == "" {
					return nil, errors.New("videoProject is required")
				}
				if err := call.RequireAllowed(ctx, videoProjects, in.VideoProject, "", "get"); err != nil {
					return nil, err
				}

				vp, rawObj, err := getVideoProject(ctx, call, in.VideoProject)
				if err != nil {
					return nil, err
				}

				var audioTracks []render.AudioTrackManifest
				var sequences []render.SequenceMarker
				if in.Refresh || len(vp.Status.Compositions) == 0 {
					if err := call.RequireAllowed(ctx, videoProjects, in.VideoProject, "", "update"); err != nil {
						return nil, err
					}
					projectName := resolveProjectName(vp)
					if err := call.RequireAllowed(ctx, appsclient.ProjectsGVR, projectName, "", "get"); err != nil {
						return nil, err
					}
					if err := call.RequireAllowed(ctx, appsclient.InstancesGVR, vp.Spec.BrowserInstanceRef, "", "get"); err != nil {
						return nil, err
					}
					target, browserName, err := resolveRenderTarget(ctx, call, vp, projectName)
					if err != nil {
						if !in.Refresh {
							// Non-refresh call falls back to static Root.tsx scan if preview isn't ready.
							if rootSrc, _, found, rErr := appsclient.ReadFileContent(ctx, call.Config, projectName, "src/Root.tsx"); found && rErr == nil {
								if parsed := ParseCompositionsFromRootTSX(rootSrc); len(parsed) > 0 {
									vp.Status.Compositions = parsed
								}
							}
						} else {
							return nil, err
						}
					} else {
						manifest, err := renderer.InspectManifest(ctx, call.Config, browserName, target)
						if err != nil {
							return nil, err
						}
						audioTracks = manifest.AudioTracks
						sequences = manifest.Sequences
						vp.Status.ObservedGeneration = vp.Generation
						vp.Status.Phase = "Ready"
						vp.Status.ProjectName = projectName
						vp.Status.BrowserInstance = browserName
						vp.Status.Compositions = manifest.Compositions
						apimeta.SetStatusCondition(&vp.Status.Conditions, metav1.Condition{
							Type:               railframev1alpha1.ConditionReady,
							Status:             metav1.ConditionTrue,
							ObservedGeneration: vp.Generation,
							Reason:             "Ready",
							Message:            fmt.Sprintf("Discovered %d composition(s) in %s", len(manifest.Compositions), projectName),
						})
						if err := updateVideoProjectStatus(ctx, call, rawObj, vp); err != nil {
							return nil, err
						}
					}
				}

				return map[string]any{
					"videoProject":    vp.Name,
					"phase":           vp.Status.Phase,
					"projectName":     resolveProjectName(vp),
					"previewUrl":      vp.Status.PreviewURL,
					"browserInstance": vp.Status.BrowserInstance,
					"compositions":    vp.Status.Compositions,
					"audioTracks":     audioTracks,
					"sequences":       sequences,
				}, nil
			},
		},
		{
			Name:        "capture_frame",
			Title:       "Capture Frame",
			Description: "Seek a Railframe composition to 1-4 exact frame(s) in Playwright and return visual JPEG screenshots.",
			Annotations: toolReadOnly(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"videoProject"},
				"properties": map[string]any{
					"videoProject": map[string]any{
						"type":        "string",
						"description": "Name of the VideoProject resource.",
					},
					"compositionId": map[string]any{
						"type":        "string",
						"description": "Composition ID to render (defaults to the project's default/first composition).",
					},
					"frame": map[string]any{
						"type":        "integer",
						"description": "Zero-based frame number to seek and capture (used when frames array is omitted).",
					},
					"frames": map[string]any{
						"type":        "array",
						"description": "Optional 1 to 4 zero-based frame numbers to capture in a single Playwright session.",
						"items":       map[string]any{"type": "integer"},
						"minItems":    1,
						"maxItems":    4,
					},
					"width": map[string]any{
						"type":        "integer",
						"description": "Optional override viewport width.",
					},
					"height": map[string]any{
						"type":        "integer",
						"description": "Optional override viewport height.",
					},
					"propsJson": map[string]any{
						"type":        "string",
						"description": "Optional JSON object string overriding the composition's defaultProps.",
					},
					"format": map[string]any{
						"type":        "string",
						"enum":        []string{"jpeg", "png"},
						"description": "Image format (jpeg default for smaller payloads; png for lossless stills).",
					},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var in struct {
					VideoProject  string          `json:"videoProject"`
					CompositionID string          `json:"compositionId"`
					Frame         int             `json:"frame"`
					Frames        []int           `json:"frames"`
					Width         int             `json:"width"`
					Height        int             `json:"height"`
					PropsJSON     string          `json:"propsJson"`
					Props         json.RawMessage `json:"props"`
					Format        string          `json:"format"`
				}
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
				in.VideoProject = strings.TrimSpace(in.VideoProject)
				if in.VideoProject == "" {
					return nil, errors.New("videoProject is required")
				}
				frames := in.Frames
				if len(frames) == 0 {
					if in.Frame < 0 {
						return nil, errors.New("frame must be >= 0")
					}
					frames = []int{in.Frame}
				} else {
					if len(frames) > 4 {
						return nil, errors.New("at most 4 frames may be captured per capture_frame call")
					}
					for _, f := range frames {
						if f < 0 {
							return nil, errors.New("all frames must be >= 0")
						}
					}
				}
				if err := call.RequireAllowed(ctx, videoProjects, in.VideoProject, "", "get"); err != nil {
					return nil, err
				}

				vp, _, err := getVideoProject(ctx, call, in.VideoProject)
				if err != nil {
					return nil, err
				}
				projectName := resolveProjectName(vp)
				if err := call.RequireAllowed(ctx, appsclient.ProjectsGVR, projectName, "", "get"); err != nil {
					return nil, err
				}
				if err := call.RequireAllowed(ctx, appsclient.InstancesGVR, vp.Spec.BrowserInstanceRef, "", "get"); err != nil {
					return nil, err
				}

				compID := resolveCompositionID(vp, in.CompositionID)
				width, height, _ := compositionDimensions(vp, compID, in.Width, in.Height)
				propsJSON := normalizePropsInput(in.PropsJSON, in.Props)
				target, browserName, err := resolveRenderTarget(ctx, call, vp, projectName)
				if err != nil {
					return nil, err
				}

				format := normalizeImageFormat(in.Format)
				var captured []render.FrameResult
				err = renderer.CaptureFrames(ctx, call.Config, browserName, target, compID, frames, propsJSON, width, height, format, nil, func(fr render.FrameResult) error {
					captured = append(captured, fr)
					return nil
				})
				if err != nil {
					return nil, err
				}

				images := make([]addon.ToolImage, 0, len(captured))
				frameSummaries := make([]map[string]any, 0, len(captured))
				for _, fr := range captured {
					frameSummaries = append(frameSummaries, map[string]any{
						"frame":     fr.Frame,
						"width":     fr.Width,
						"height":    fr.Height,
						"mediaType": fr.MediaType,
						"bytes":     len(fr.Data),
					})
					if len(fr.Data) > 0 && len(fr.Data) <= maxToolImageBytes {
						images = append(images, addon.ToolImage{MediaType: fr.MediaType, Data: fr.Data})
					}
				}

				val := map[string]any{
					"videoProject":  vp.Name,
					"compositionId": compID,
					"frames":        frameSummaries,
					"width":         width,
					"height":        height,
				}
				if len(captured) == 1 {
					val["frame"] = captured[0].Frame
					val["mediaType"] = captured[0].MediaType
					val["bytes"] = len(captured[0].Data)
				}
				return addon.ToolResult{
					Value:  val,
					Images: images,
				}, nil
			},
		},
		{
			Name:        "record_storyboard",
			Title:       "Record Storyboard",
			Description: "Capture evenly spaced keyframes across a composition, store the storyboard render in Postgres, and return up to 4 preview images.",
			Annotations: toolMutate(),
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"videoProject"},
				"properties": map[string]any{
					"videoProject": map[string]any{
						"type":        "string",
						"description": "Name of the VideoProject resource.",
					},
					"compositionId": map[string]any{
						"type":        "string",
						"description": "Composition ID to capture.",
					},
					"keyframeCount": map[string]any{
						"type":        "integer",
						"description": "Number of evenly spaced keyframes to capture (1..24, default 6).",
					},
					"startFrame": map[string]any{
						"type":        "integer",
						"description": "Start frame (default 0).",
					},
					"endFrame": map[string]any{
						"type":        "integer",
						"description": "End frame (default durationInFrames - 1).",
					},
					"propsJson": map[string]any{
						"type":        "string",
						"description": "Optional JSON props override.",
					},
				},
			},
			Handle: func(ctx context.Context, call addon.Call, raw json.RawMessage) (any, error) {
				var in struct {
					VideoProject  string          `json:"videoProject"`
					CompositionID string          `json:"compositionId"`
					KeyframeCount int             `json:"keyframeCount"`
					Count         int             `json:"count"`
					StartFrame    int             `json:"startFrame"`
					EndFrame      int             `json:"endFrame"`
					PropsJSON     string          `json:"propsJson"`
					Props         json.RawMessage `json:"props"`
				}
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
				in.VideoProject = strings.TrimSpace(in.VideoProject)
				if in.VideoProject == "" {
					return nil, errors.New("videoProject is required")
				}
				if err := call.RequireAllowed(ctx, videoProjects, in.VideoProject, "", "update"); err != nil {
					return nil, err
				}

				vp, _, err := getVideoProject(ctx, call, in.VideoProject)
				if err != nil {
					return nil, err
				}
				projectName := resolveProjectName(vp)
				if err := call.RequireAllowed(ctx, appsclient.ProjectsGVR, projectName, "", "get"); err != nil {
					return nil, err
				}
				if err := call.RequireAllowed(ctx, appsclient.InstancesGVR, vp.Spec.BrowserInstanceRef, "", "get"); err != nil {
					return nil, err
				}

				compID := resolveCompositionID(vp, in.CompositionID)
				width, height, duration := compositionDimensions(vp, compID, 0, 0)
				fps := compositionFPS(vp, compID)
				propsJSON := normalizePropsInput(in.PropsJSON, in.Props)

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
				count := in.KeyframeCount
				if count <= 0 {
					count = in.Count
				}
				if count <= 0 {
					count = 6
				}
				if count > 24 {
					count = 24
				}

				frames := appsclient.SampleFrames(start, end, count)
				target, browserName, err := resolveRenderTarget(ctx, call, vp, projectName)
				if err != nil {
					return nil, err
				}

				var captured []render.FrameResult
				var kfs []renders.KeyframeInput
				err = renderer.CaptureFrames(ctx, call.Config, browserName, target, compID, frames, propsJSON, width, height, "jpeg", nil, func(fr render.FrameResult) error {
					captured = append(captured, fr)
					kfs = append(kfs, renders.KeyframeInput{
						Frame:     fr.Frame,
						MediaType: fr.MediaType,
						Data:      fr.Data,
					})
					return nil
				})
				if err != nil {
					return nil, err
				}

				var renderID string
				if db != nil {
					createdBy := call.Caller.GetName()
					if id, err := call.ResolveCaller(ctx); err == nil {
						if id.Email != "" {
							createdBy = id.Email
						} else if id.DisplayName != "" {
							createdBy = id.DisplayName
						}
					}
					rec, err := renders.Create(ctx, db.Workspace(call.Cluster), renders.Render{
						VideoProjectUID: string(vp.UID),
						VideoProject:    vp.Name,
						CompositionID:   compID,
						Mode:            "storyboard",
						FPS:             fps,
						Width:           width,
						Height:          height,
						DurationFrames:  end - start + 1,
						PropsJSON:       propsJSON,
						CreatedBy:       createdBy,
					}, kfs)
					if err != nil {
						return nil, err
					}
					renderID = rec.ID
				}

				var images []addon.ToolImage
				attachedFrames := []int{}
				if len(captured) > 0 {
					idxs := appsclient.SampleFrames(0, len(captured)-1, 4)
					for _, idx := range idxs {
						fr := captured[idx]
						if len(fr.Data) > 0 && len(fr.Data) <= maxToolImageBytes {
							images = append(images, addon.ToolImage{
								MediaType: fr.MediaType,
								Data:      fr.Data,
							})
							attachedFrames = append(attachedFrames, fr.Frame)
						}
					}
				}

				return addon.ToolResult{
					Value: map[string]any{
						"renderId":       renderID,
						"videoProject":   vp.Name,
						"compositionId":  compID,
						"frames":         frames,
						"attachedFrames": attachedFrames,
						"width":          width,
						"height":         height,
					},
					Images: images,
				}, nil
			},
		},
	}
}
