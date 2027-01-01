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
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const (
	worksuiteGroup   = "worksuite.railgrid.ai"
	worksuiteVersion = "v1alpha1"
	agentsGroup      = "agents.ai.railgrid.ai"
	agentsVersion    = "v1alpha1"
	codeGroup        = "code.railgrid.ai"
	codeVersion      = "v1alpha1"

	defaultWorksuiteLibrary = "default"
)

var (
	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: worksuiteGroup, Version: worksuiteVersion, Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: worksuiteGroup, Version: worksuiteVersion, Resource: "documentlibraries"}
	agentsAgentsGVR       = schema.GroupVersionResource{Group: agentsGroup, Version: agentsVersion, Resource: "agents"}
	agentsRunsGVR         = schema.GroupVersionResource{Group: agentsGroup, Version: agentsVersion, Resource: "runs"}
	codeRepositoriesGVR   = schema.GroupVersionResource{Group: codeGroup, Version: codeVersion, Resource: "repositories"}
)

// IntegrationResource is a compact summary item returned by GET /integrations.
type IntegrationResource struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

// IntegrationStatus describes live availability of one optional platform add-on.
type IntegrationStatus struct {
	Available bool                  `json:"available"`
	Group     string                `json:"group"`
	Count     int                   `json:"count"`
	Extra     map[string]int        `json:"extra,omitempty"`
	Items     []IntegrationResource `json:"items,omitempty"`
	Libraries []string              `json:"libraries,omitempty"`
	Reason    string                `json:"reason,omitempty"`
}

// IntegrationsResponse is returned by GET /integrations and get_integrations_status.
type IntegrationsResponse struct {
	Worksuite IntegrationStatus `json:"worksuite"`
	Agents    IntegrationStatus `json:"agents"`
	Code      IntegrationStatus `json:"code"`
}

// CreatedDocRef identifies a Worksuite Document created via verbcall.
type CreatedDocRef struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	UID   string `json:"uid,omitempty"`
}

// WorksuiteDocResult is returned by deals/create-brief and accounts/create-qbr-doc.
type WorksuiteDocResult struct {
	Available bool           `json:"available"`
	Library   string         `json:"library"`
	Document  *CreatedDocRef `json:"document,omitempty"`
	Title     string         `json:"title"`
	Markdown  string         `json:"markdown"`
	Reason    string         `json:"reason,omitempty"`
	Activity  any            `json:"activity,omitempty"`
}

// isOptionalAPIUnavailable treats absent CRDs, unbound APIs, and missing RBAC
// grants on optional integrations as cleanly unavailable rather than HTTP 500.
func isOptionalAPIUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) || apierrors.IsForbidden(err) || apierrors.IsMethodNotSupported(err) || meta.IsNoMatchError(err) {
		return true
	}
	var vErr *verbcall.Error
	if errors.As(err, &vErr) {
		if vErr.Status == http.StatusNotFound || vErr.Status == http.StatusForbidden || vErr.Status == http.StatusMethodNotAllowed {
			return true
		}
		code := strings.ToLower(vErr.Code)
		if strings.Contains(code, "notfound") || strings.Contains(code, "forbidden") || strings.Contains(code, "denied") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no matches for kind") ||
		strings.Contains(msg, "could not find the requested resource") ||
		strings.Contains(msg, "is forbidden") ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "http 403")
}

func unavailableReason(err error) string {
	if apierrors.IsForbidden(err) {
		return "permission denied in this workspace"
	}
	var vErr *verbcall.Error
	if errors.As(err, &vErr) {
		if vErr.Status == http.StatusForbidden {
			return "permission denied in this workspace"
		}
		if vErr.Message != "" {
			return vErr.Message
		}
	}
	return "not bound or unavailable in this workspace"
}

func probeIntegrations(ctx context.Context, dyn dynamic.Interface) IntegrationsResponse {
	return IntegrationsResponse{
		Worksuite: probeWorksuite(ctx, dyn),
		Agents:    probeAgents(ctx, dyn),
		Code:      probeCode(ctx, dyn),
	}
}

func probeWorksuite(ctx context.Context, dyn dynamic.Interface) IntegrationStatus {
	st := IntegrationStatus{Group: worksuiteGroup}
	if dyn == nil {
		st.Reason = "workspace client unavailable"
		return st
	}
	docs, err := dyn.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(docs.Items)
	items := make([]IntegrationResource, 0, min(len(docs.Items), 12))
	for _, d := range docs.Items {
		title, _ := nestedString(d.Object, "spec", "title")
		if len(items) < 12 {
			items = append(items, IntegrationResource{Name: d.GetName(), Title: title})
		}
	}
	st.Items = items

	libs, libErr := dyn.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{Limit: 20})
	if libErr == nil {
		libNames := make([]string, 0, len(libs.Items))
		for _, l := range libs.Items {
			libNames = append(libNames, l.GetName())
		}
		sort.Strings(libNames)
		if len(libNames) == 0 {
			// Worksuite serves documentlibraries/default virtually when 0 CRs exist.
			libNames = []string{defaultWorksuiteLibrary}
		}
		st.Libraries = libNames
		st.Extra = map[string]int{"libraries": len(libs.Items)}
	} else if isOptionalAPIUnavailable(libErr) {
		st.Libraries = []string{defaultWorksuiteLibrary}
		st.Extra = map[string]int{"libraries": 0}
	}
	return st
}

func probeAgents(ctx context.Context, dyn dynamic.Interface) IntegrationStatus {
	st := IntegrationStatus{Group: agentsGroup}
	if dyn == nil {
		st.Reason = "workspace client unavailable"
		return st
	}
	agentsList, err := dyn.Resource(agentsAgentsGVR).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(agentsList.Items)
	items := make([]IntegrationResource, 0, min(len(agentsList.Items), 12))
	for _, a := range agentsList.Items {
		title, _ := nestedString(a.Object, "spec", "displayName")
		if title == "" {
			title = a.GetName()
		}
		if len(items) < 12 {
			items = append(items, IntegrationResource{Name: a.GetName(), Title: title})
		}
	}
	st.Items = items

	if runs, runErr := dyn.Resource(agentsRunsGVR).List(ctx, metav1.ListOptions{Limit: 50}); runErr == nil {
		st.Extra = map[string]int{"runs": len(runs.Items)}
	}
	return st
}

func probeCode(ctx context.Context, dyn dynamic.Interface) IntegrationStatus {
	st := IntegrationStatus{Group: codeGroup}
	if dyn == nil {
		st.Reason = "workspace client unavailable"
		return st
	}
	repos, err := dyn.Resource(codeRepositoriesGVR).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(repos.Items)
	items := make([]IntegrationResource, 0, min(len(repos.Items), 12))
	for _, r := range repos.Items {
		title, _ := nestedString(r.Object, "spec", "fullName")
		if title == "" {
			title = r.GetName()
		}
		if len(items) < 12 {
			items = append(items, IntegrationResource{Name: r.GetName(), Title: title})
		}
	}
	st.Items = items
	return st
}

func discoverWorksuiteLibrary(ctx context.Context, dyn dynamic.Interface) string {
	if dyn == nil {
		return defaultWorksuiteLibrary
	}
	libs, err := dyn.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{Limit: 20})
	if err != nil || len(libs.Items) == 0 {
		// Worksuite serves documentlibraries/default virtually when 0 CRs exist.
		return defaultWorksuiteLibrary
	}
	names := make([]string, 0, len(libs.Items))
	for _, l := range libs.Items {
		names = append(names, l.GetName())
	}
	sort.Strings(names)
	return names[0]
}

// verbCaller allows unit tests to inject a stub Worksuite verbcall transport.
type verbCaller func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error

var callVerb verbCaller = verbcall.Call

// createWorksuiteDocument writes a Markdown document into Worksuite via
// documentlibraries/<lib>/create-document. If Worksuite is not bound or
// rejects due to missing permissions/CRDs, returns available=false cleanly
// along with the ready-to-copy Markdown rather than failing with HTTP 500.
func createWorksuiteDocument(ctx context.Context, call addon.Call, requestedLib, docName, title, markdown string) (WorksuiteDocResult, error) {
	lib := strings.TrimSpace(requestedLib)
	if lib == "" {
		lib = discoverWorksuiteLibrary(ctx, call.Workspace)
	}
	res := WorksuiteDocResult{
		Library:  lib,
		Title:    title,
		Markdown: markdown,
	}
	if call.Config == nil {
		res.Reason = "workspace verb client is not configured"
		return res, nil
	}
	input := map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}
	var out struct {
		Document *struct {
			Name  string `json:"name"`
			Title string `json:"title"`
			UID   string `json:"uid"`
		} `json:"document"`
	}
	err := callVerb(ctx, call.Config, worksuiteLibrariesGVR, lib, "create-document", input, &out)
	if err != nil {
		if isOptionalAPIUnavailable(err) {
			res.Reason = unavailableReason(err)
			return res, nil
		}
		return res, fmt.Errorf("creating worksuite document in library %q: %w", lib, err)
	}
	res.Available = true
	if out.Document != nil {
		res.Document = &CreatedDocRef{
			Name:  out.Document.Name,
			Title: out.Document.Title,
			UID:   out.Document.UID,
		}
		if res.Document.Title == "" {
			res.Document.Title = title
		}
	} else {
		res.Document = &CreatedDocRef{Name: docName, Title: title}
	}
	return res, nil
}

func nestedString(obj map[string]any, keys ...string) (string, bool) {
	cur := any(obj)
	for _, k := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return "", false
		}
		cur, ok = m[k]
		if !ok {
			return "", false
		}
	}
	s, ok := cur.(string)
	return s, ok
}
