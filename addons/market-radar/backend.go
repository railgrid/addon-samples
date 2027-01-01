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
	"net/url"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	radarv1alpha1 "github.com/railgrid/addon-samples/addons/market-radar/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/market-radar/radar"
)

type queryService struct {
	search func(ctx context.Context, cluster string, f radar.Filter) ([]radar.Item, error)
	digest func(ctx context.Context, cluster string, sinceDays, newestLimit int) (radar.Digest, error)
	allow  func(ctx context.Context, call addon.Call, name string) error
}

func defaultQueryService(db *database.DB) queryService {
	return queryService{
		search: func(ctx context.Context, cluster string, f radar.Filter) ([]radar.Item, error) {
			return radar.Search(ctx, db.Workspace(cluster), f)
		},
		digest: func(ctx context.Context, cluster string, sinceDays, newestLimit int) (radar.Digest, error) {
			return radar.BuildDigest(ctx, db.Workspace(cluster), sinceDays, newestLimit)
		},
		allow: mayReadWatchSources,
	}
}

// endpoints are the add-on's workspace-scoped backend endpoints:
//
//	GET .../items?category=&source=&q=&sinceDays=7   filtered search across all sources
//	GET .../digest?sinceDays=7                       grouped summary counts + newest items
func endpoints(db *database.DB) []addon.Endpoint {
	return endpointsWithService(defaultQueryService(db))
}

func endpointsWithService(svc queryService) []addon.Endpoint {
	return []addon.Endpoint{
		{Name: "items", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			filter, err := parseItemFilter(r.URL.Query())
			if err != nil {
				addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
				return
			}
			if err := svc.allow(r.Context(), call, ""); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			items, err := svc.search(r.Context(), call.Cluster, filter)
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, map[string]any{
				"sinceDays": filter.SinceDays,
				"category":  filter.Category,
				"source":    filter.Source,
				"q":         filter.Query,
				"items":     items,
			})
		}},
		{Name: "digest", Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
			if !onlyGET(w, r, call) {
				return
			}
			sinceDays, err := parseSinceDays(r.URL.Query())
			if err != nil {
				addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
				return
			}
			if err := svc.allow(r.Context(), call, ""); err != nil {
				addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
				return
			}
			digest, err := svc.digest(r.Context(), call.Cluster, sinceDays, 12)
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			addon.Result(w, digest)
		}},
	}
}

// verbs registers custom actions on cluster-scoped WatchSource objects.
func verbs(db *database.DB, fetcher *radar.Fetcher) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "watchsources",
			Name:     "poll-now",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					w.Header().Set("Allow", http.MethodPost)
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("poll-now accepts POST, not %s", r.Method))
					return
				}
				res, err := pollWatchSourceNow(r.Context(), db, fetcher, call, call.Name)
				if err != nil {
					if apierrors.IsNotFound(err) {
						addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("WatchSource %q not found", call.Name))
						return
					}
					if errors.Is(err, database.ErrNotReady) {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, http.StatusBadGateway, "PollFailed", err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

// pollWatchSourceNow loads the named WatchSource via call.Workspace, executes
// an immediate poll into the workspace DB, and persists updated status.
func pollWatchSourceNow(ctx context.Context, db *database.DB, fetcher *radar.Fetcher, call addon.Call, name string) (radar.PollResult, error) {
	if strings.TrimSpace(name) == "" {
		return radar.PollResult{}, errors.New("watch source name is required")
	}
	unstr, err := call.Workspace.Resource(watchSources).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return radar.PollResult{}, err
	}
	var src radarv1alpha1.WatchSource
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(unstr.Object, &src); err != nil {
		return radar.PollResult{}, fmt.Errorf("decoding WatchSource %q: %w", name, err)
	}

	now := time.Now().UTC()
	res, pollErr := radar.PollSource(ctx, db.Workspace(call.Cluster), fetcher, &src, now)
	if pollErr != nil {
		src.Status.LastError = pollErr.Error()
		src.Status.ObservedGeneration = src.Generation
		meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
			Type:               radarv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "PollFailed",
			Message:            pollErr.Error(),
			ObservedGeneration: src.Generation,
		})
		_ = updateWatchSourceStatus(ctx, call, &src)
		return radar.PollResult{}, pollErr
	}

	polledAt := metav1.NewTime(res.LastPolledAt)
	src.Status.LastPolledAt = &polledAt
	src.Status.LastItemCount = res.TotalItems
	src.Status.ContentHash = res.ContentHash
	src.Status.LastError = ""
	src.Status.ObservedGeneration = src.Generation
	meta.SetStatusCondition(&src.Status.Conditions, metav1.Condition{
		Type:               radarv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Polled",
		Message:            fmt.Sprintf("Polled successfully: %d total items (%d new).", res.TotalItems, res.NewItems),
		ObservedGeneration: src.Generation,
	})
	if err := updateWatchSourceStatus(ctx, call, &src); err != nil {
		klog.FromContext(ctx).Error(err, "Failed to update WatchSource status after poll-now", "name", name)
	}
	return res, nil
}

func updateWatchSourceStatus(ctx context.Context, call addon.Call, src *radarv1alpha1.WatchSource) error {
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(src)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(watchSources).UpdateStatus(ctx, &unstructured.Unstructured{Object: obj}, metav1.UpdateOptions{})
	return err
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func parseSinceDays(query url.Values) (int, error) {
	raw := strings.TrimSpace(query.Get("sinceDays"))
	if raw == "" {
		return 7, nil
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < 1 || days > 365 {
		return 0, errors.New("sinceDays must be an integer between 1 and 365")
	}
	return days, nil
}

func parseItemFilter(query url.Values) (radar.Filter, error) {
	sinceDays, err := parseSinceDays(query)
	if err != nil {
		return radar.Filter{}, err
	}
	category := strings.TrimSpace(query.Get("category"))
	switch category {
	case "",
		radarv1alpha1.CategoryCompetitor,
		radarv1alpha1.CategoryEcosystem,
		radarv1alpha1.CategoryRelease,
		radarv1alpha1.CategoryIndustry:
	default:
		return radar.Filter{}, fmt.Errorf("invalid category %q: expected competitor, ecosystem, release, or industry", category)
	}
	limit := 100
	if rawLimit := strings.TrimSpace(query.Get("limit")); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n < 1 || n > 500 {
			return radar.Filter{}, errors.New("limit must be an integer between 1 and 500")
		}
		limit = n
	}
	return radar.Filter{
		Category:  category,
		Source:    strings.TrimSpace(query.Get("source")),
		Query:     strings.TrimSpace(query.Get("q")),
		SinceDays: sinceDays,
		Limit:     limit,
	}, nil
}

func mayReadWatchSources(ctx context.Context, call addon.Call, name string) error {
	verb := "list"
	if name != "" {
		verb = "get"
	}
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group: watchSources.Group, Version: watchSources.Version, Resource: watchSources.Resource, Name: name, Verb: verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s watchsources: %w", verb, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " watchsources in this workspace")
	}
	return nil
}

func mayPollWatchSource(ctx context.Context, call addon.Call, name string) error {
	if err := mayReadWatchSources(ctx, call, name); err != nil {
		return err
	}
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:       watchSources.Group,
		Version:     watchSources.Version,
		Resource:    watchSources.Resource,
		Subresource: "poll-now",
		Name:        name,
		Verb:        "create",
	})
	if err != nil {
		return fmt.Errorf("checking permission to poll watchsource %q: %w", name, err)
	}
	if !allowed {
		return fmt.Errorf("you may not poll watchsource %q in this workspace", name)
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
