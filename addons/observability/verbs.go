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
	"fmt"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/observability/controllers"
	"github.com/railgrid/addon-samples/addons/observability/providers"
	"github.com/railgrid/addon-samples/addons/observability/silence"
)

var secretsGVR = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}

type queryInput struct {
	Kind         string `json:"kind"`
	Query        string `json:"query"`
	RangeMinutes int    `json:"rangeMinutes,omitempty"`
}

type noteInput struct {
	Note string `json:"note"`
}

func verbs() []addon.Verb {
	return []addon.Verb{
		{
			Resource: "telemetrysources",
			Name:     "query",
			ReadOnly: true,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if r.Method != http.MethodPost {
					w.Header().Set("Allow", http.MethodPost)
					addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "query accepts POST only")
					return
				}
				var in queryInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				req, err := providers.NormalizeQueryRequest(providers.QueryRequest{
					Kind:         in.Kind,
					Query:        in.Query,
					RangeMinutes: in.RangeMinutes,
				})
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, err := executeSourceQuery(r.Context(), call.Workspace, call.Name, req)
				if err != nil {
					if apierrors.IsNotFound(err) {
						addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
						return
					}
					addon.Fail(w, http.StatusBadGateway, "QueryFailed", err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "silencerequests",
			Name:     "approve",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in noteInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				caller := "operator"
				if call.Caller != nil && call.Caller.GetName() != "" {
					caller = call.Caller.GetName()
				}
				sr, err := mutateSilenceStatus(r.Context(), call.Workspace, call.Name, func(sr *obsv1alpha1.SilenceRequest) error {
					return silence.Approve(sr, caller, in.Note, time.Now())
				})
				if err != nil {
					failSilenceError(w, err)
					return
				}
				addon.Result(w, sr)
			},
		},
		{
			Resource: "silencerequests",
			Name:     "reject",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in noteInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				sr, err := mutateSilenceStatus(r.Context(), call.Workspace, call.Name, func(sr *obsv1alpha1.SilenceRequest) error {
					return silence.Reject(sr, in.Note)
				})
				if err != nil {
					failSilenceError(w, err)
					return
				}
				addon.Result(w, sr)
			},
		},
		{
			Resource: "silencerequests",
			Name:     "revoke",
			ReadOnly: false,
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				var in noteInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				sr, err := mutateSilenceStatus(r.Context(), call.Workspace, call.Name, func(sr *obsv1alpha1.SilenceRequest) error {
					return silence.Revoke(sr, in.Note)
				})
				if err != nil {
					failSilenceError(w, err)
					return
				}
				addon.Result(w, sr)
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "this verb accepts POST only")
	return false
}

func failSilenceError(w http.ResponseWriter, err error) {
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
		return
	}
	if strings.Contains(err.Error(), "only ") || strings.Contains(err.Error(), "non-empty note") {
		addon.Fail(w, http.StatusConflict, "InvalidTransition", err.Error())
		return
	}
	addon.Fail(w, http.StatusInternalServerError, "InternalError", err.Error())
}

func executeSourceQuery(ctx context.Context, ws dynamic.Interface, sourceName string, req providers.QueryRequest) (*providers.QueryResult, error) {
	unstr, err := ws.Resource(telemetrySources).Get(ctx, sourceName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var src obsv1alpha1.TelemetrySource
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(unstr.Object, &src); err != nil {
		return nil, fmt.Errorf("decode telemetry source %s: %w", sourceName, err)
	}
	creds, err := readDynamicCredentials(ctx, ws, src.Spec.SecretRef)
	if err != nil {
		return nil, err
	}
	prov, err := providers.New(src.Spec.Provider, src.Spec.BaseURL, creds, nil)
	if err != nil {
		return nil, fmt.Errorf("%s", providers.RedactSecrets(err.Error(), creds))
	}
	res, err := prov.Query(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s", providers.RedactSecrets(err.Error(), creds))
	}
	return res, nil
}

func readDynamicCredentials(ctx context.Context, ws dynamic.Interface, secretRef string) (providers.Credentials, error) {
	ref := strings.TrimSpace(secretRef)
	if ref == "" {
		return providers.Credentials{}, nil
	}
	sec, err := ws.Resource(secretsGVR).Namespace(controllers.DefaultSecretNamespace).Get(ctx, ref, metav1.GetOptions{})
	if err != nil {
		return providers.Credentials{}, fmt.Errorf("read secret %s/%s: %w", controllers.DefaultSecretNamespace, ref, err)
	}
	if sec.GetLabels()[controllers.OwnerLabelKey] != controllers.OwnerLabelValue {
		return providers.Credentials{}, fmt.Errorf("secret %s/%s must carry label %s=%s", controllers.DefaultSecretNamespace, ref, controllers.OwnerLabelKey, controllers.OwnerLabelValue)
	}
	dataMap, _, _ := unstructured.NestedStringMap(sec.Object, "data")
	return decodeSecretCredentials(dataMap), nil
}

func decodeSecretCredentials(data map[string]string) providers.Credentials {
	// dynamic client returns base64-encoded strings inside Secret.data
	return providers.Credentials{
		APIKey: pickBase64(data, "apiKey", "api_key", "DD_API_KEY"),
		AppKey: pickBase64(data, "appKey", "app_key", "DD_APPLICATION_KEY"),
		Token:  pickBase64(data, "token", "bearerToken", "PROMETHEUS_TOKEN"),
	}
}

func mutateSilenceStatus(ctx context.Context, ws dynamic.Interface, name string, mutate func(*obsv1alpha1.SilenceRequest) error) (*obsv1alpha1.SilenceRequest, error) {
	unstr, err := ws.Resource(silenceRequests).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var sr obsv1alpha1.SilenceRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(unstr.Object, &sr); err != nil {
		return nil, fmt.Errorf("decode silence request %s: %w", name, err)
	}
	if err := mutate(&sr); err != nil {
		return nil, err
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&sr)
	if err != nil {
		return nil, err
	}
	updated, err := ws.Resource(silenceRequests).UpdateStatus(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out obsv1alpha1.SilenceRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
