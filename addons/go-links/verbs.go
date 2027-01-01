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
	"net/http"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/go-links/golinks"
)

// verbs returns the mutating POST-only actions on ShortLink objects:
//
//	POST .../shortlinks/<name>/record-click
//	POST .../shortlinks/<name>/archive
//	POST .../shortlinks/<name>/pin
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "shortlinks",
			Name:     "record-click",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyMethod(w, r, call, http.MethodPost) {
					return
				}
				if err := mayAccess(r.Context(), call, shortLinksGVR, "get", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Actor          string `json:"actor"`
					Referrer       string `json:"referrer"`
					Source         string `json:"source"`
					UserAgent      string `json:"userAgent"`
					UserAgentGroup string `json:"userAgentGroup"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				link, raw, err := getShortLink(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				now := time.Now().UTC()
				state, _ := linkState(link, now)
				if state == "archived" {
					addon.Fail(w, http.StatusConflict, "LinkArchived", "cannot record click: this short link is archived")
					return
				}
				if state == "expired" {
					addon.Fail(w, http.StatusConflict, "LinkExpired", "cannot record click: this short link has expired")
					return
				}
				targetURL, err := golinks.ValidateTargetURL(link.Spec.TargetURL)
				if err != nil {
					addon.Fail(w, http.StatusUnprocessableEntity, "UnsafeTargetURL", err.Error())
					return
				}
				ua := in.UserAgent
				if ua == "" {
					ua = r.UserAgent()
				}
				ref := in.Referrer
				if ref == "" {
					ref = r.Referer()
				}
				source := in.Source
				if source == "" {
					source = "console"
				}
				rec, stats, err := golinks.RecordClick(r.Context(), db.Workspace(call.Cluster), golinks.ClickInput{
					LinkUID:        string(link.UID),
					LinkName:       link.Name,
					Slug:           link.Spec.Slug,
					Actor:          callerActor(call, in.Actor),
					Referrer:       ref,
					Source:         source,
					UserAgent:      ua,
					UserAgentGroup: in.UserAgentGroup,
					ClickedAt:      now,
				})
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				updateLinkClickStatus(r.Context(), call, raw, stats)
				addon.Result(w, map[string]any{
					"id":            rec.ID,
					"name":          link.Name,
					"slug":          rec.Slug,
					"targetURL":     targetURL,
					"clickCount":    stats.ClickCount,
					"uniqueActors":  stats.UniqueActors,
					"lastClickedAt": stats.LastClickedAt,
					"clickedAt":     rec.ClickedAt,
				})
			},
		},
		{
			Resource: "shortlinks",
			Name:     "archive",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyMethod(w, r, call, http.MethodPost) {
					return
				}
				if err := mayAccess(r.Context(), call, shortLinksGVR, "update", call.Name); err != nil {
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
				link, raw, err := getShortLink(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				next := !link.Spec.Archived
				if in.Archived != nil {
					next = *in.Archived
				}
				cp := raw.DeepCopy()
				if err := unstructured.SetNestedField(cp.Object, next, "spec", "archived"); err != nil {
					addon.Fail(w, http.StatusInternalServerError, "InternalError", err.Error())
					return
				}
				if _, err := call.Workspace.Resource(shortLinksGVR).Update(r.Context(), cp, metav1.UpdateOptions{}); err != nil {
					handleKubeError(w, err)
					return
				}
				addon.Result(w, map[string]any{
					"name":     link.Name,
					"slug":     link.Spec.Slug,
					"archived": next,
				})
			},
		},
		{
			Resource: "shortlinks",
			Name:     "pin",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyMethod(w, r, call, http.MethodPost) {
					return
				}
				if err := mayAccess(r.Context(), call, shortLinksGVR, "update", call.Name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in struct {
					Pinned *bool `json:"pinned"`
				}
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				link, raw, err := getShortLink(r.Context(), call, call.Name)
				if err != nil {
					handleKubeError(w, err)
					return
				}
				next := !link.Spec.Pinned
				if in.Pinned != nil {
					next = *in.Pinned
				}
				cp := raw.DeepCopy()
				if err := unstructured.SetNestedField(cp.Object, next, "spec", "pinned"); err != nil {
					addon.Fail(w, http.StatusInternalServerError, "InternalError", err.Error())
					return
				}
				if _, err := call.Workspace.Resource(shortLinksGVR).Update(r.Context(), cp, metav1.UpdateOptions{}); err != nil {
					handleKubeError(w, err)
					return
				}
				addon.Result(w, map[string]any{
					"name":   link.Name,
					"slug":   link.Spec.Slug,
					"pinned": next,
				})
			},
		},
	}
}
