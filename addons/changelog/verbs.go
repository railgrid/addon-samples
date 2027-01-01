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
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	changelogv1alpha1 "github.com/railgrid/addon-samples/addons/changelog/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/changelog/changelog"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: releaseNotesGVR.Resource,
			Name:     "publish",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					PublishedAt string `json:"publishedAt"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				updated, err := publishReleaseNote(r.Context(), call, call.Name, in.PublishedAt)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"releaseNote": updated})
			},
		},
		{
			Resource: releaseNotesGVR.Resource,
			Name:     "unpublish",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct{}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				updated, err := unpublishReleaseNote(r.Context(), call, call.Name)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"releaseNote": updated})
			},
		},
		{
			Resource: releaseNotesGVR.Resource,
			Name:     "react",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Emoji string `json:"emoji"`
					Actor string `json:"actor"`
					Mode  string `json:"mode"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				actor := strings.TrimSpace(in.Actor)
				if actor == "" {
					actor = callerIdentity(call)
				}
				result, err := reactToReleaseNote(r.Context(), db, call, call.Name, actor, in.Emoji, in.Mode)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, result)
			},
		},
		{
			Resource: releaseNotesGVR.Resource,
			Name:     "record-view",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Viewer string `json:"viewer"`
					Source string `json:"source"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				viewer := strings.TrimSpace(in.Viewer)
				if viewer == "" {
					viewer = callerIdentity(call)
				}
				rn, err := getReleaseNote(r.Context(), call, call.Name)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				count, err := changelog.RecordView(r.Context(), db.Workspace(call.Cluster), string(rn.UID), rn.Name, viewer, in.Source, time.Now().UTC())
				if err != nil {
					if strings.Contains(err.Error(), "unsupported view source") {
						addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
						return
					}
					databaseFailed(w, r, err)
					return
				}
				patchReleaseStatusCounts(r.Context(), call, rn, &count, nil)
				addon.Result(w, map[string]any{"releaseName": rn.Name, "viewCount": count})
			},
		},
		{
			Resource: releaseNotesGVR.Resource,
			Name:     "publish-announcement-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, releaseNotesGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in AnnouncementDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				rn, err := getReleaseNote(r.Context(), call, call.Name)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				res, err := createAnnouncementDoc(r.Context(), db, call, rn, in)
				if err != nil {
					writeActionError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: productAreasGVR.Resource,
			Name:     "subscribe",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccess(r.Context(), call, productAreasGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Email    string `json:"email"`
					AllAreas bool   `json:"allAreas"`
					Active   *bool  `json:"active"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				areaRef := call.Name
				if in.AllAreas || call.Name == "all" {
					areaRef = changelog.AllAreas
				} else if _, err := getProductArea(r.Context(), call, call.Name); err != nil {
					writeActionError(w, r, err)
					return
				}
				active := true
				if in.Active != nil {
					active = *in.Active
				}
				sub, created, err := changelog.Subscribe(r.Context(), db.Workspace(call.Cluster), in.Email, areaRef, active)
				if err != nil {
					if strings.Contains(err.Error(), "email") {
						addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
						return
					}
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"subscriber": sub, "created": created})
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is POST-only: %s is not served", call.Resource, r.Method))
	return false
}

func callerIdentity(call addon.Call) string {
	if call.Caller != nil && strings.TrimSpace(call.Caller.GetName()) != "" {
		return strings.TrimSpace(call.Caller.GetName())
	}
	return "anonymous"
}

func publishReleaseNote(ctx context.Context, call addon.Call, name, publishedAtRaw string) (*changelogv1alpha1.ReleaseNote, error) {
	rn, err := getReleaseNote(ctx, call, name)
	if err != nil {
		return nil, err
	}
	rn.Spec.State = changelogv1alpha1.StatePublished
	if strings.TrimSpace(publishedAtRaw) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(publishedAtRaw))
		if err != nil {
			return nil, fmt.Errorf("bad input: publishedAt must be RFC 3339")
		}
		ts := metav1.NewTime(t.UTC())
		rn.Spec.PublishedAt = &ts
	} else if rn.Spec.PublishedAt == nil || rn.Spec.PublishedAt.IsZero() {
		ts := metav1.NewTime(time.Now().UTC())
		rn.Spec.PublishedAt = &ts
	}
	return updateReleaseNote(ctx, call, rn)
}

func unpublishReleaseNote(ctx context.Context, call addon.Call, name string) (*changelogv1alpha1.ReleaseNote, error) {
	rn, err := getReleaseNote(ctx, call, name)
	if err != nil {
		return nil, err
	}
	rn.Spec.State = changelogv1alpha1.StateDraft
	return updateReleaseNote(ctx, call, rn)
}

func reactToReleaseNote(ctx context.Context, db *database.DB, call addon.Call, name, actor, emoji, mode string) (map[string]any, error) {
	rn, err := getReleaseNote(ctx, call, name)
	if err != nil {
		return nil, err
	}
	added, total, summaries, err := changelog.ToggleReaction(ctx, db.Workspace(call.Cluster), string(rn.UID), rn.Name, actor, emoji, mode)
	if err != nil {
		if strings.Contains(err.Error(), "unsupported") || strings.Contains(err.Error(), "required") {
			return nil, fmt.Errorf("bad input: %w", err)
		}
		return nil, err
	}
	patchReleaseStatusCounts(ctx, call, rn, nil, &total)
	return map[string]any{
		"releaseName":   rn.Name,
		"emoji":         strings.ToLower(strings.TrimSpace(emoji)),
		"added":         added,
		"reactionCount": total,
		"reactions":     summaries,
	}, nil
}

func getReleaseNote(ctx context.Context, call addon.Call, name string) (*changelogv1alpha1.ReleaseNote, error) {
	u, err := call.Workspace.Resource(releaseNotesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var rn changelogv1alpha1.ReleaseNote
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &rn); err != nil {
		return nil, err
	}
	return &rn, nil
}

func updateReleaseNote(ctx context.Context, call addon.Call, rn *changelogv1alpha1.ReleaseNote) (*changelogv1alpha1.ReleaseNote, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(rn)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(changelogv1alpha1.SchemeGroupVersion.WithKind("ReleaseNote"))
	out, err := call.Workspace.Resource(releaseNotesGVR).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var updated changelogv1alpha1.ReleaseNote
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(out.Object, &updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

func patchReleaseStatusCounts(ctx context.Context, call addon.Call, rn *changelogv1alpha1.ReleaseNote, views, reactions *int64) {
	copyObj := rn.DeepCopy()
	if views != nil {
		copyObj.Status.ViewCount = *views
	}
	if reactions != nil {
		copyObj.Status.ReactionCount = *reactions
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(copyObj)
	if err != nil {
		return
	}
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(changelogv1alpha1.SchemeGroupVersion.WithKind("ReleaseNote"))
	_, _ = call.Workspace.Resource(releaseNotesGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
}

func getProductArea(ctx context.Context, call addon.Call, name string) (*changelogv1alpha1.ProductArea, error) {
	u, err := call.Workspace.Resource(productAreasGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var area changelogv1alpha1.ProductArea
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &area); err != nil {
		return nil, err
	}
	return &area, nil
}

func listReleaseNotes(ctx context.Context, call addon.Call) ([]changelogv1alpha1.ReleaseNote, error) {
	ul, err := call.Workspace.Resource(releaseNotesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]changelogv1alpha1.ReleaseNote, 0, len(ul.Items))
	for _, item := range ul.Items {
		var rn changelogv1alpha1.ReleaseNote
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &rn); err != nil {
			return nil, err
		}
		out = append(out, rn)
	}
	return out, nil
}

func listProductAreas(ctx context.Context, call addon.Call) ([]changelogv1alpha1.ProductArea, error) {
	ul, err := call.Workspace.Resource(productAreasGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]changelogv1alpha1.ProductArea, 0, len(ul.Items))
	for _, item := range ul.Items {
		var area changelogv1alpha1.ProductArea
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &area); err != nil {
			return nil, err
		}
		out = append(out, area)
	}
	return out, nil
}

func writeActionError(w http.ResponseWriter, r *http.Request, err error) {
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		switch vcErr.Status {
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			addon.Fail(w, http.StatusBadRequest, "BadInput", vcErr.Message)
			return
		case http.StatusUnauthorized:
			addon.Fail(w, http.StatusUnauthorized, "Unauthorized", vcErr.Message)
			return
		case http.StatusForbidden:
			addon.Fail(w, http.StatusForbidden, "Forbidden", vcErr.Message)
			return
		case http.StatusNotFound:
			addon.Fail(w, http.StatusNotFound, "NotFound", vcErr.Message)
			return
		case http.StatusConflict:
			addon.Fail(w, http.StatusConflict, "Conflict", vcErr.Message)
			return
		case http.StatusMethodNotAllowed:
			addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", vcErr.Message)
			return
		default:
			addon.Fail(w, http.StatusBadGateway, "UpstreamError", vcErr.Message)
			return
		}
	}
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
		return
	}
	if apierrors.IsUnauthorized(err) {
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
		return
	}
	if apierrors.IsForbidden(err) {
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
		return
	}
	if apierrors.IsConflict(err) {
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
		return
	}
	if apierrors.IsMethodNotSupported(err) {
		addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", err.Error())
		return
	}
	if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) || strings.HasPrefix(err.Error(), "bad input:") {
		addon.Fail(w, http.StatusBadRequest, "BadInput", strings.TrimPrefix(err.Error(), "bad input: "))
		return
	}
	databaseFailed(w, r, err)
}
