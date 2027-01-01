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
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/railframe/renders"
)

// endpoints are the add-on's workspace-scoped backend resources:
//
//	GET    .../renders[?videoProject=&limit=]   list render history & storyboard keyframes
//	POST   .../renders                          record a completed client MP4 or storyboard render
//	DELETE .../renders/<id>                     delete a render record (and cascade keyframes)
//	GET    .../thumbnails/<id>                  serve raw image bytes for a keyframe thumbnail
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "renders",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				switch r.Method {
				case http.MethodGet:
					handleListRenders(w, r, call, db)
				case http.MethodPost:
					handleCreateRender(w, r, call, db)
				case http.MethodDelete:
					handleDeleteRender(w, r, call, db)
				default:
					w.Header().Set("Allow", "GET, POST, DELETE")
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is not served on %s", r.Method, call.Resource))
				}
			},
		},
		{
			Name: "thumbnails",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodGet {
					w.Header().Set("Allow", http.MethodGet)
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
					return
				}
				if !mayReadVideoProjects(w, r.Context(), call, "") {
					return
				}
				id := strings.TrimSpace(call.Name)
				if id == "" {
					id = strings.TrimSpace(r.URL.Query().Get("id"))
				}
				if id == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "thumbnail id is required")
					return
				}
				mediaType, data, found, err := renders.GetKeyframe(r.Context(), db.Workspace(call.Cluster), id)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				if !found {
					addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("thumbnail %q not found", id))
					return
				}
				if mediaType == "" {
					mediaType = "image/jpeg"
				}
				w.Header().Set("Content-Type", mediaType)
				w.Header().Set("Cache-Control", "private, max-age=3600")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
			},
		},
	}
}

func handleListRenders(w http.ResponseWriter, r *http.Request, call addon.Call, db *database.DB) {
	vpName := strings.TrimSpace(r.URL.Query().Get("videoProject"))
	if !mayReadVideoProjects(w, r.Context(), call, vpName) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := renders.List(r.Context(), db.Workspace(call.Cluster), vpName, limit)
	if err != nil {
		databaseFailed(w, r, err)
		return
	}
	addon.Result(w, map[string]any{"renders": items})
}

func handleCreateRender(w http.ResponseWriter, r *http.Request, call addon.Call, db *database.DB) {
	var in struct {
		VideoProject    string `json:"videoProject"`
		VideoProjectUID string `json:"videoProjectUid"`
		CompositionID   string `json:"compositionId"`
		Mode            string `json:"mode"`
		FPS             int    `json:"fps"`
		Width           int    `json:"width"`
		Height          int    `json:"height"`
		DurationFrames  int    `json:"durationFrames"`
		Codec           string `json:"codec"`
		FileSizeBytes   int64  `json:"fileSizeBytes"`
		PropsJSON       string `json:"propsJson"`
		Keyframes       []struct {
			Frame       int    `json:"frame"`
			MediaType   string `json:"mediaType"`
			ImageBase64 string `json:"imageBase64"`
		} `json:"keyframes"`
	}
	if err := addon.Input(r, &in); err != nil {
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
		return
	}
	if strings.TrimSpace(in.VideoProject) == "" || strings.TrimSpace(in.CompositionID) == "" {
		addon.Fail(w, http.StatusBadRequest, "BadInput", "videoProject and compositionId are required")
		return
	}
	if !requireAllowed(w, r.Context(), call, videoProjects, in.VideoProject, "", "update") {
		return
	}

	vpUID := strings.TrimSpace(in.VideoProjectUID)
	if vpUID == "" {
		obj, err := call.Workspace.Resource(videoProjects).Get(r.Context(), in.VideoProject, metav1.GetOptions{})
		if err != nil {
			if apierrors.IsNotFound(err) {
				addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("VideoProject %q not found", in.VideoProject))
				return
			}
			addon.Fail(w, http.StatusBadGateway, "KubeError", err.Error())
			return
		}
		vpUID = string(obj.GetUID())
	}

	var kfs []renders.KeyframeInput
	for _, kf := range in.Keyframes {
		if strings.TrimSpace(kf.ImageBase64) == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(kf.ImageBase64))
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", fmt.Sprintf("invalid base64 keyframe at frame %d", kf.Frame))
			return
		}
		kfs = append(kfs, renders.KeyframeInput{
			Frame:     kf.Frame,
			MediaType: kf.MediaType,
			Data:      raw,
		})
	}

	createdBy := call.Caller.GetName()
	if id, err := call.ResolveCaller(r.Context()); err == nil {
		if id.Email != "" {
			createdBy = id.Email
		} else if id.DisplayName != "" {
			createdBy = id.DisplayName
		}
	}

	created, err := renders.Create(r.Context(), db.Workspace(call.Cluster), renders.Render{
		VideoProjectUID: vpUID,
		VideoProject:    in.VideoProject,
		CompositionID:   in.CompositionID,
		Mode:            in.Mode,
		FPS:             in.FPS,
		Width:           in.Width,
		Height:          in.Height,
		DurationFrames:  in.DurationFrames,
		Codec:           in.Codec,
		FileSizeBytes:   in.FileSizeBytes,
		PropsJSON:       in.PropsJSON,
		CreatedBy:       createdBy,
	}, kfs)
	if err != nil {
		if errors.Is(err, database.ErrNotReady) {
			databaseFailed(w, r, err)
			return
		}
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
		return
	}

	addon.Result(w, map[string]any{"render": created})
}

func handleDeleteRender(w http.ResponseWriter, r *http.Request, call addon.Call, db *database.DB) {
	id := strings.TrimSpace(call.Name)
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if id == "" {
		addon.Fail(w, http.StatusBadRequest, "BadInput", "render id is required")
		return
	}
	if !requireAllowed(w, r.Context(), call, videoProjects, "", "", "update") {
		return
	}
	deleted, err := renders.Delete(r.Context(), db.Workspace(call.Cluster), id)
	if err != nil {
		databaseFailed(w, r, err)
		return
	}
	if !deleted {
		addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("render %q not found", id))
		return
	}
	addon.Result(w, map[string]any{"deleted": true, "id": id})
}

func mayReadVideoProjects(w http.ResponseWriter, ctx context.Context, call addon.Call, name string) bool {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	return requireAllowed(w, ctx, call, videoProjects, name, "", verb)
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
