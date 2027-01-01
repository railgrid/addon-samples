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

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	golinksv1alpha1 "github.com/railgrid/addon-samples/addons/go-links/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/go-links/golinks"
)

func onlyMethod(w http.ResponseWriter, r *http.Request, call addon.Call, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s only serves %s, not %s", call.Resource, method, r.Method))
	return false
}

func mayAccess(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, verb, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s %s failed: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, gvr.Resource)
	}
	return nil
}

func mayReadShortLinks(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	return mayAccess(ctx, call, shortLinksGVR, verb, name)
}

func mayReadCollections(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	return mayAccess(ctx, call, linkCollectionsGVR, verb, name)
}

func listShortLinks(ctx context.Context, call addon.Call) ([]golinksv1alpha1.ShortLink, error) {
	list, err := call.Workspace.Resource(shortLinksGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]golinksv1alpha1.ShortLink, 0, len(list.Items))
	for _, item := range list.Items {
		var link golinksv1alpha1.ShortLink
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &link); err != nil {
			return nil, fmt.Errorf("decoding ShortLink %s: %w", item.GetName(), err)
		}
		out = append(out, link)
	}
	return out, nil
}

func getShortLink(ctx context.Context, call addon.Call, name string) (*golinksv1alpha1.ShortLink, *unstructured.Unstructured, error) {
	raw, err := call.Workspace.Resource(shortLinksGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, nil, err
	}
	var link golinksv1alpha1.ShortLink
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw.Object, &link); err != nil {
		return nil, nil, fmt.Errorf("decoding ShortLink %s: %w", name, err)
	}
	return &link, raw, nil
}

func listLinkCollections(ctx context.Context, call addon.Call) ([]golinksv1alpha1.LinkCollection, error) {
	list, err := call.Workspace.Resource(linkCollectionsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]golinksv1alpha1.LinkCollection, 0, len(list.Items))
	for _, item := range list.Items {
		var col golinksv1alpha1.LinkCollection
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &col); err != nil {
			return nil, fmt.Errorf("decoding LinkCollection %s: %w", item.GetName(), err)
		}
		out = append(out, col)
	}
	return out, nil
}

func findShortLinkBySlug(links []golinksv1alpha1.ShortLink, normalizedSlug string) *golinksv1alpha1.ShortLink {
	for i := range links {
		s, err := golinks.NormalizeSlug(links[i].Spec.Slug)
		if err != nil {
			s = strings.ToLower(strings.TrimSpace(links[i].Spec.Slug))
		}
		if s == normalizedSlug {
			return &links[i]
		}
	}
	return nil
}

func linkState(link *golinksv1alpha1.ShortLink, now time.Time) (status string, expired bool) {
	expired, _ = golinks.IsExpired(link.Spec.ExpiresAt, now)
	if link.Spec.Archived {
		return "archived", expired
	}
	if expired {
		return "expired", true
	}
	return "active", false
}

func callerActor(call addon.Call, override string) string {
	if s := strings.TrimSpace(override); s != "" {
		return golinks.NormalizeActor(s)
	}
	if call.Caller != nil && strings.TrimSpace(call.Caller.GetName()) != "" {
		return golinks.NormalizeActor(call.Caller.GetName())
	}
	return ""
}

func updateLinkClickStatus(ctx context.Context, call addon.Call, raw *unstructured.Unstructured, stats golinks.LinkStats) {
	if raw == nil {
		return
	}
	cp := raw.DeepCopy()
	statusMap, _, _ := unstructured.NestedMap(cp.Object, "status")
	if statusMap == nil {
		statusMap = map[string]any{}
	}
	statusMap["clickCount"] = stats.ClickCount
	statusMap["uniqueActors"] = stats.UniqueActors
	if stats.LastClickedAt != nil {
		statusMap["lastClickedAt"] = stats.LastClickedAt.UTC().Format(time.RFC3339)
	}
	if err := unstructured.SetNestedMap(cp.Object, statusMap, "status"); err != nil {
		return
	}
	if _, err := call.Workspace.Resource(shortLinksGVR).UpdateStatus(ctx, cp, metav1.UpdateOptions{}); err != nil {
		klog.FromContext(ctx).V(2).Info("Best-effort status update after click skipped", "link", raw.GetName(), "err", err.Error())
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "Database operation failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this request now; try again shortly")
}

func handleKubeError(w http.ResponseWriter, err error) {
	switch {
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		addon.Fail(w, http.StatusGatewayTimeout, "Timeout", err.Error())
	default:
		addon.Fail(w, http.StatusInternalServerError, "InternalError", err.Error())
	}
}
