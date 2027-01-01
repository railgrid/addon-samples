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

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	wikiv1alpha1 "github.com/railgrid/addon-samples/addons/wiki/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/wiki/wiki"
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "docpages",
			Name:     "save-revision",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Title        string `json:"title"`
					Summary      string `json:"summary"`
					BodyMarkdown string `json:"bodyMarkdown"`
					ChangeNote   string `json:"changeNote"`
					SpaceRef     string `json:"spaceRef"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				page, err := getDocPage(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				title := strings.TrimSpace(in.Title)
				if title == "" {
					title = page.Spec.Title
				}
				summary := in.Summary
				if summary == "" && in.Title == "" {
					summary = page.Spec.Summary
				}
				spaceRef := strings.TrimSpace(in.SpaceRef)
				if spaceRef == "" {
					spaceRef = page.Spec.SpaceRef
				}
				editor := callerName(call)
				rev, err := wiki.CreateRevision(r.Context(), db.Workspace(call.Cluster), wiki.CreateRevisionInput{
					PageUID:      string(page.UID),
					PageName:     page.Name,
					SpaceRef:     spaceRef,
					Title:        title,
					BodyMarkdown: in.BodyMarkdown,
					Summary:      summary,
					ChangeNote:   strings.TrimSpace(in.ChangeNote),
					Editor:       editor,
				})
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				page.Spec.Title = title
				page.Spec.Summary = summary
				page.Spec.BodyMarkdown = in.BodyMarkdown
				page.Spec.SpaceRef = spaceRef
				updated, err := updateDocPage(r.Context(), call, page)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				stats, _ := wiki.GetPageStats(r.Context(), db.Workspace(call.Cluster), string(page.UID))
				addon.Result(w, map[string]any{"page": updated, "revision": rev, "stats": stats})
			},
		},
		{
			Resource: "docpages",
			Name:     "publish",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					ChangeNote string `json:"changeNote"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				page, err := getDocPage(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				now := metav1.Now()
				page.Spec.State = wikiv1alpha1.PageStatePublished
				page.Spec.LastPublishedAt = &now
				// Ensure at least v1 exists in Postgres when publishing.
				ws := db.Workspace(call.Cluster)
				if stats, err := wiki.GetPageStats(r.Context(), ws, string(page.UID)); err == nil && stats.RevisionCount == 0 {
					note := strings.TrimSpace(in.ChangeNote)
					if note == "" {
						note = "Initial published version"
					}
					_, _ = wiki.CreateRevision(r.Context(), ws, wiki.CreateRevisionInput{
						PageUID:      string(page.UID),
						PageName:     page.Name,
						SpaceRef:     page.Spec.SpaceRef,
						Title:        page.Spec.Title,
						BodyMarkdown: page.Spec.BodyMarkdown,
						Summary:      page.Spec.Summary,
						ChangeNote:   note,
						Editor:       callerName(call),
					})
				}
				updated, err := updateDocPage(r.Context(), call, page)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				addon.Result(w, map[string]any{"page": updated})
			},
		},
		{
			Resource: "docpages",
			Name:     "revert-revision",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Version int `json:"version"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if in.Version <= 0 {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "version must be a positive integer")
					return
				}
				page, err := getDocPage(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				ws := db.Workspace(call.Cluster)
				rev, err := wiki.RevertToRevision(r.Context(), ws, string(page.UID), page.Name, page.Spec.SpaceRef, in.Version, callerName(call))
				if errors.Is(err, wiki.ErrNotFound) {
					addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
					return
				}
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				page.Spec.Title = rev.Title
				page.Spec.Summary = rev.Summary
				page.Spec.BodyMarkdown = rev.BodyMarkdown
				updated, err := updateDocPage(r.Context(), call, page)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				stats, _ := wiki.GetPageStats(r.Context(), ws, string(page.UID))
				addon.Result(w, map[string]any{"page": updated, "revision": rev, "stats": stats})
			},
		},
		{
			Resource: "docpages",
			Name:     "archive",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Archived *bool `json:"archived"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				page, err := getDocPage(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				shouldArchive := page.Spec.State != wikiv1alpha1.PageStateArchived
				if in.Archived != nil {
					shouldArchive = *in.Archived
				}
				if shouldArchive {
					page.Spec.State = wikiv1alpha1.PageStateArchived
				} else {
					page.Spec.State = wikiv1alpha1.PageStateDraft
				}
				updated, err := updateDocPage(r.Context(), call, page)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				addon.Result(w, map[string]any{"page": updated})
			},
		},
		{
			Resource: "docpages",
			Name:     "record-view",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Source string `json:"source"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				page, err := getDocPage(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				ws := db.Workspace(call.Cluster)
				view, err := wiki.RecordView(r.Context(), ws, string(page.UID), page.Name, callerName(call), in.Source)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				stats, err := wiki.GetPageStats(r.Context(), ws, string(page.UID))
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"view": view, "viewCount": stats.ViewCount, "viewedAt": time.Now().UTC()})
			},
		},
		{
			Resource: "docpages",
			Name:     "export-to-worksuite",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessDocPages(r.Context(), call, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in ExportWorksuiteInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				page, err := getDocPage(r.Context(), call, call.Name)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				res, err := exportDocPageToWorksuite(r.Context(), db, call, page, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only, not %s", call.Resource, r.Method))
	return false
}

func callerName(call addon.Call) string {
	if call.Caller != nil && call.Caller.GetName() != "" {
		return call.Caller.GetName()
	}
	return "unknown"
}

var checkResourceAccess = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func mayAccessDocPages(ctx context.Context, call addon.Call, name, verb string) error {
	allowed, err := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    docpagesRes.Group,
		Version:  docpagesRes.Version,
		Resource: docpagesRes.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s docpages failed: %w", verb, err)
	}
	if !allowed {
		return fmt.Errorf("you are not allowed to %s docpages in this workspace", verb)
	}
	return nil
}

func mayAccessSpaces(ctx context.Context, call addon.Call, name, verb string) error {
	allowed, err := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    spacesRes.Group,
		Version:  spacesRes.Version,
		Resource: spacesRes.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s spaces failed: %w", verb, err)
	}
	if !allowed {
		return fmt.Errorf("you are not allowed to %s spaces in this workspace", verb)
	}
	return nil
}

func getDocPage(ctx context.Context, call addon.Call, name string) (*wikiv1alpha1.DocPage, error) {
	u, err := call.Workspace.Resource(docpagesRes).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var page wikiv1alpha1.DocPage
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

func updateDocPage(ctx context.Context, call addon.Call, page *wikiv1alpha1.DocPage) (*wikiv1alpha1.DocPage, error) {
	raw, err := json.Marshal(page)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: m}
	updated, err := call.Workspace.Resource(docpagesRes).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out wikiv1alpha1.DocPage
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func createDocPageObj(ctx context.Context, call addon.Call, page *wikiv1alpha1.DocPage) (*wikiv1alpha1.DocPage, error) {
	raw, err := json.Marshal(page)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: m}
	created, err := call.Workspace.Resource(docpagesRes).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out wikiv1alpha1.DocPage
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listDocPages(ctx context.Context, call addon.Call) ([]wikiv1alpha1.DocPage, error) {
	ul, err := call.Workspace.Resource(docpagesRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]wikiv1alpha1.DocPage, 0, len(ul.Items))
	for _, item := range ul.Items {
		var p wikiv1alpha1.DocPage
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func listSpaces(ctx context.Context, call addon.Call) ([]wikiv1alpha1.Space, error) {
	ul, err := call.Workspace.Resource(spacesRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]wikiv1alpha1.Space, 0, len(ul.Items))
	for _, item := range ul.Items {
		var s wikiv1alpha1.Space
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func handleKubeError(w http.ResponseWriter, err error) {
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		status := vcErr.Status
		if status >= 400 && status < 500 {
			code := vcErr.Code
			if code == "" {
				code = http.StatusText(status)
			}
			addon.Fail(w, status, code, vcErr.Message)
			return
		}
		addon.Fail(w, http.StatusBadGateway, "UpstreamError", vcErr.Error())
		return
	}
	switch {
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	default:
		addon.Fail(w, http.StatusBadGateway, "UpstreamError", err.Error())
	}
}
