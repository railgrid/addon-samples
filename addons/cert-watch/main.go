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

// The cert-watch add-on monitors TLS certificate expiration, chain validity,
// DNS resolution, and optional HTTP status for WatchedEndpoint objects in
// every workspace that binds it.
package main

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	certsv1alpha1 "github.com/railgrid/addon-samples/addons/cert-watch/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/cert-watch/controllers"
	"github.com/railgrid/addon-samples/addons/cert-watch/probe"
	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
)

//go:embed crds/*.yaml
var crdFiles embed.FS

func crds() fs.FS {
	files, err := fs.Sub(crdFiles, "crds")
	if err != nil {
		panic(err)
	}
	return files
}

//go:embed all:portal/dist
var portalDist embed.FS

func portalFiles() fs.FS {
	files, err := fs.Sub(portalDist, "portal/dist")
	if err != nil {
		panic(err)
	}
	return files
}

var (
	watchedEndpoints = certsv1alpha1.SchemeGroupVersion.WithResource("watchedendpoints")
	defaultProber    = probe.NewMultiProber()
)

func loadEndpoint(ctx context.Context, call addon.Call) (*certsv1alpha1.WatchedEndpoint, error) {
	object, err := call.Workspace.Resource(watchedEndpoints).Get(ctx, call.Name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var ep certsv1alpha1.WatchedEndpoint
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, &ep); err != nil {
		return nil, err
	}
	return &ep, nil
}

func persistEndpointStatus(ctx context.Context, call addon.Call, ep *certsv1alpha1.WatchedEndpoint) (*certsv1alpha1.WatchedEndpoint, error) {
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ep)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(watchedEndpoints).UpdateStatus(ctx, &unstructured.Unstructured{Object: obj}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out certsv1alpha1.WatchedEndpoint
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// checkNow runs an immediate TLS probe for the endpoint, persists updated status,
// and returns the probe result.
func checkNow(w http.ResponseWriter, r *http.Request, call addon.Call) {
	if r.Method != http.MethodPost {
		addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "check-now requires POST")
		return
	}
	ep, err := loadEndpoint(r.Context(), call)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no WatchedEndpoint "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the WatchedEndpoint failed")
		return
	}

	res := defaultProber.Probe(r.Context(), probe.RequestFromEndpoint(ep, time.Now().UTC()))
	controllers.ApplyProbeResult(ep, res)
	if _, err := persistEndpointStatus(r.Context(), call, ep); err != nil {
		addon.Fail(w, http.StatusBadGateway, "StatusUpdateFailed", "updating WatchedEndpoint status failed: "+err.Error())
		return
	}
	addon.Result(w, map[string]any{
		"name":   ep.Name,
		"result": res,
	})
}

// inspectChain returns parsed certificate chain details for the endpoint without mutating status.
func inspectChain(w http.ResponseWriter, r *http.Request, call addon.Call) {
	if r.Method != http.MethodGet {
		addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "inspect-chain requires GET")
		return
	}
	ep, err := loadEndpoint(r.Context(), call)
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no WatchedEndpoint "+call.Name)
		return
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the WatchedEndpoint failed")
		return
	}

	res := defaultProber.Probe(r.Context(), probe.RequestFromEndpoint(ep, time.Now().UTC()))
	addon.Result(w, res)
}

func main() {
	addon.Main(definition())
}

// definition is the add-on: everything it is, in one value, which main runs
// and main_test.go checks installs.
func definition() addon.Addon {
	return addon.Addon{
		Name:        "cert-watch",
		Group:       certsv1alpha1.GroupName,
		Version:     certsv1alpha1.Version,
		AddToScheme: certsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "TLS certificate expiration monitoring with live/mock probing, chain inspection, and MCP tools.",
		},
		Verbs: []addon.Verb{
			{Resource: "watchedendpoints", Name: "check-now", Handle: checkNow},
			{Resource: "watchedendpoints", Name: "inspect-chain", ReadOnly: true, Handle: inspectChain},
		},
		Tools:       tools,
		Controllers: []func(mcmanager.Manager) error{controllers.SetupWatchedEndpoints},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Cert Watch", Path: "watchedendpoints"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "watchedendpoints", PathTemplate: "watchedendpoints/{name}"},
			},
		},
	}
}
