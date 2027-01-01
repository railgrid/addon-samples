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

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/addon-samples/addons/webhook-router/deliveries"
)

// deliveryReader abstracts the read queries behind /deliveries and /stats so
// handlers can be unit-tested without a live Postgres instance.
type deliveryReader interface {
	List(ctx context.Context, cluster string, filter deliveries.Filter) ([]deliveries.Delivery, error)
	Stats(ctx context.Context, cluster string) (deliveries.Stats, error)
}

type postgresDeliveryReader struct {
	db *database.DB
}

func (p postgresDeliveryReader) List(ctx context.Context, cluster string, filter deliveries.Filter) ([]deliveries.Delivery, error) {
	return deliveries.List(ctx, p.db.Workspace(cluster), filter)
}

func (p postgresDeliveryReader) Stats(ctx context.Context, cluster string) (deliveries.Stats, error) {
	return deliveries.StatsSummary(ctx, p.db.Workspace(cluster))
}

// endpointAuthorizer checks RBAC permissions for a caller against kcp.
type endpointAuthorizer func(ctx context.Context, call addon.Call, verb, resource, name string) error

// endpoints returns the add-on's workspace backend endpoints:
//
//	GET .../deliveries?endpoint=&eventType=&verified=&limit=50
//	GET .../stats
func endpoints(db *database.DB) []addon.Endpoint {
	return endpointsWithReader(postgresDeliveryReader{db: db}, checkWebhookPermission)
}

func endpointsWithReader(reader deliveryReader, authorize endpointAuthorizer) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "deliveries",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				filter, err := parseDeliveriesFilter(r.URL.Query())
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				verb := "list"
				if filter.Endpoint != "" {
					verb = "get"
				}
				if err := authorize(r.Context(), call, verb, webhookEndpoints.Resource, filter.Endpoint); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				found, err := reader.List(r.Context(), call.Cluster, filter)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"deliveries": found})
			},
		},
		{
			Name: "stats",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := authorize(r.Context(), call, "list", webhookEndpoints.Resource, ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				stats, err := reader.Stats(r.Context(), call.Cluster)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, stats)
			},
		},
	}
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func parseDeliveriesFilter(query url.Values) (deliveries.Filter, error) {
	filter := deliveries.Filter{
		Endpoint:  strings.TrimSpace(query.Get("endpoint")),
		EventType: strings.TrimSpace(query.Get("eventType")),
		Limit:     50,
	}
	if raw := strings.TrimSpace(query.Get("verified")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return deliveries.Filter{}, fmt.Errorf("verified must be true or false")
		}
		filter.Verified = &parsed
	}
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 500 {
			return deliveries.Filter{}, fmt.Errorf("limit must be an integer between 1 and 500")
		}
		filter.Limit = limit
	}
	return filter, nil
}

func checkWebhookPermission(ctx context.Context, call addon.Call, verb, resource, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    webhookEndpoints.Group,
		Version:  webhookEndpoints.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("asking whether you may %s %s failed: %w", verb, resource, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " " + resource + " in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
