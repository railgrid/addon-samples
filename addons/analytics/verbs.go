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

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	"github.com/railgrid/addon-samples/addons/analytics/controllers"
	"github.com/railgrid/addon-samples/addons/analytics/providers"
)

// verbs registers the add-on's object verbs:
//
//	POST .../analyticssources/<name>/run-query   (ReadOnly: true)
//	POST .../savedinsights/<name>/refresh        (recomputes & writes a new snapshot)
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: analyticsSources.Resource,
			Name:     "run-query",
			ReadOnly: true,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in providers.QueryInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				valid, err := providers.ValidateQuery(in)
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				src, err := controllers.GetAnalyticsSource(r.Context(), call.Workspace, call.Name)
				if err != nil {
					if apierrors.IsNotFound(err) {
						addon.Fail(w, http.StatusNotFound, "NotFound", "AnalyticsSource not found")
						return
					}
					addon.Fail(w, http.StatusInternalServerError, "LoadFailed", err.Error())
					return
				}
				provider, err := controllers.BuildProvider(r.Context(), call.Workspace, src)
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "ProviderConfigError", err.Error())
					return
				}
				res, err := provider.RunQuery(r.Context(), valid)
				if err != nil {
					addon.Fail(w, http.StatusBadGateway, "ProviderError", err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: savedInsights.Resource,
			Name:     "refresh",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				snap, err := controllers.RefreshInsightDynamic(r.Context(), call.Workspace, db.Workspace(call.Cluster), call.Name)
				if err != nil {
					if apierrors.IsNotFound(err) {
						addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
						return
					}
					addon.Fail(w, http.StatusBadGateway, "RefreshFailed", err.Error())
					return
				}
				addon.Result(w, snap)
			},
		},
	}
}
