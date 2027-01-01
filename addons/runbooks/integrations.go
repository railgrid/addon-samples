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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	sigsyaml "sigs.k8s.io/yaml"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	runbooksv1alpha1 "github.com/railgrid/addon-samples/addons/runbooks/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/runbooks/runbooks"
)

const (
	maxIntegrationItems     = 50
	defaultWorksuiteLibrary = "default"

	annotationTargetKind      = "runbooks.samples.railgrid.ai/target-kind"
	annotationTargetName      = "runbooks.samples.railgrid.ai/target-name"
	annotationTargetLabel     = "runbooks.samples.railgrid.ai/target-label"
	annotationAuditDoc        = "runbooks.samples.railgrid.ai/audit-doc"
	annotationAuditDocTitle   = "runbooks.samples.railgrid.ai/audit-doc-title"
	annotationAuditDocLibrary = "runbooks.samples.railgrid.ai/audit-doc-library"
	annotationFactoryWorkItem = "runbooks.samples.railgrid.ai/factory-workitem"
	annotationFactoryPipeline = "runbooks.samples.railgrid.ai/factory-pipeline"
	annotationFactoryStepID   = "runbooks.samples.railgrid.ai/factory-step-id"
)

var (
	edgesKubernetesGVR = schema.GroupVersionResource{Group: "edges.railgrid.ai", Version: "v1alpha1", Resource: "kubernetesclusters"}
	edgesLinuxGVR      = schema.GroupVersionResource{Group: "edges.railgrid.ai", Version: "v1alpha1", Resource: "linuxservers"}
	edgesMacOSGVR      = schema.GroupVersionResource{Group: "edges.railgrid.ai", Version: "v1alpha1", Resource: "macosservers"}
	edgesWindowsGVR    = schema.GroupVersionResource{Group: "edges.railgrid.ai", Version: "v1alpha1", Resource: "windowsservers"}

	infraInstancesGVR = schema.GroupVersionResource{Group: "infrastructure.railgrid.ai", Version: "v1alpha1", Resource: "instances"}
	infraTemplatesGVR = schema.GroupVersionResource{Group: "infrastructure.railgrid.ai", Version: "v1alpha1", Resource: "templates"}

	codeRepositoriesGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePullRequestsGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}

	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}

	factoryPipelinesGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "pipelines"}
	factoryWorkItemsGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "workitems"}

	agentsAgentsGVR = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentsRunsGVR   = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}
)

// verbCaller allows unit tests to stub cross-addon verbcall transports without
// standing up a live kcp virtual workspace.
type verbCaller func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error

var callVerb verbCaller = verbcall.Call

type callError struct {
	Status  int
	Code    string
	Message string
}

func (e *callError) Error() string { return e.Message }

// isPlatformUnavailable reports whether an error indicates an optional platform
// add-on API is unbound, missing, or not permitted in the workspace.
func isPlatformUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsUnauthorized(err) ||
		apierrors.IsMethodNotSupported(err) ||
		meta.IsNoMatchError(err) {
		return true
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		if ve.Status == http.StatusNotFound ||
			ve.Status == http.StatusForbidden ||
			ve.Status == http.StatusUnauthorized ||
			ve.Status == http.StatusMethodNotAllowed {
			return true
		}
		code := strings.ToLower(ve.Code)
		if strings.Contains(code, "notfound") || strings.Contains(code, "forbidden") || strings.Contains(code, "denied") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no matches for kind") ||
		strings.Contains(msg, "the server could not find the requested resource") ||
		strings.Contains(msg, "could not find the requested resource") ||
		strings.Contains(msg, "is forbidden") ||
		strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "http 403") ||
		strings.Contains(msg, "http 401") ||
		strings.Contains(msg, "http 405")
}

func unavailableReason(err error) string {
	if err == nil {
		return ""
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		switch ve.Status {
		case http.StatusForbidden, http.StatusUnauthorized:
			return "permission not granted in this workspace"
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			return "not bound or endpoint unavailable in this workspace"
		}
		if ve.Message != "" {
			return ve.Message
		}
	}
	switch {
	case meta.IsNoMatchError(err):
		return "not bound in this workspace"
	case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
		return "permission not granted in this workspace"
	case apierrors.IsNotFound(err):
		return "resource not available in this workspace"
	default:
		msg := err.Error()
		if len(msg) > 180 {
			msg = msg[:180] + "…"
		}
		return msg
	}
}

func nestedString(u *unstructured.Unstructured, fields ...string) string {
	v, ok, _ := unstructured.NestedString(u.Object, fields...)
	if !ok {
		return ""
	}
	return v
}

func nestedBool(u *unstructured.Unstructured, fields ...string) bool {
	v, ok, _ := unstructured.NestedBool(u.Object, fields...)
	if !ok {
		return false
	}
	return v
}

func nestedInt(u *unstructured.Unstructured, fields ...string) int {
	v, ok, _ := unstructured.NestedInt64(u.Object, fields...)
	if !ok {
		return 0
	}
	return int(v)
}

// --- GET /integrations response shapes ---

type edgeTargetSummary struct {
	Name              string `json:"name"`
	Kind              string `json:"kind"` // kubernetescluster | linuxserver | macosserver | windowsserver
	Phase             string `json:"phase,omitempty"`
	Connected         bool   `json:"connected"`
	Hostname          string `json:"hostname,omitempty"`
	AgentVersion      string `json:"agentVersion,omitempty"`
	LastHeartbeatTime string `json:"lastHeartbeatTime,omitempty"`
	URL               string `json:"url,omitempty"`
}

type edgesIntegrationStatus struct {
	Available       bool                `json:"available"`
	Reason          string              `json:"reason,omitempty"`
	TotalCount      int                 `json:"totalCount"`
	ConnectedCount  int                 `json:"connectedCount"`
	KubernetesCount int                 `json:"kubernetesCount"`
	LinuxCount      int                 `json:"linuxCount"`
	MacOSCount      int                 `json:"macosCount"`
	WindowsCount    int                 `json:"windowsCount"`
	Targets         []edgeTargetSummary `json:"targets"`
}

type infraInstanceSummary struct {
	Name         string `json:"name"`
	Template     string `json:"template,omitempty"`
	Phase        string `json:"phase,omitempty"`
	NetworkPhase string `json:"networkPhase,omitempty"`
	URL          string `json:"url,omitempty"`
	Ready        bool   `json:"ready"`
}

type infraTemplateSummary struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Category    string `json:"category,omitempty"`
	Version     string `json:"version,omitempty"`
	Exposure    string `json:"exposure,omitempty"`
}

type infrastructureIntegrationStatus struct {
	Available     bool                   `json:"available"`
	Reason        string                 `json:"reason,omitempty"`
	InstanceCount int                    `json:"instanceCount"`
	TemplateCount int                    `json:"templateCount"`
	ReadyCount    int                    `json:"readyCount"`
	Instances     []infraInstanceSummary `json:"instances"`
	Templates     []infraTemplateSummary `json:"templates"`
}

type codeRepoSummary struct {
	Name          string `json:"name"`
	RepoName      string `json:"repoName,omitempty"`
	Owner         string `json:"owner,omitempty"`
	DefaultBranch string `json:"defaultBranch,omitempty"`
	HTMLURL       string `json:"htmlURL,omitempty"`
}

type codePRSummary struct {
	Name          string `json:"name"`
	RepositoryRef string `json:"repositoryRef,omitempty"`
	Number        int    `json:"number,omitempty"`
	Title         string `json:"title,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Base          string `json:"base,omitempty"`
	Phase         string `json:"phase,omitempty"`
	HTMLURL       string `json:"htmlURL,omitempty"`
	Merged        bool   `json:"merged,omitempty"`
}

type codeIntegrationStatus struct {
	Available        bool              `json:"available"`
	Reason           string            `json:"reason,omitempty"`
	RepositoryCount  int               `json:"repositoryCount"`
	PullRequestCount int               `json:"pullRequestCount"`
	Repositories     []codeRepoSummary `json:"repositories"`
	PullRequests     []codePRSummary   `json:"pullRequests"`
}

type worksuiteLibrarySummary struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

type worksuiteDocSummary struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

type worksuiteIntegrationStatus struct {
	Available     bool                      `json:"available"`
	Reason        string                    `json:"reason,omitempty"`
	LibraryCount  int                       `json:"libraryCount"`
	DocumentCount int                       `json:"documentCount"`
	Libraries     []worksuiteLibrarySummary `json:"libraries"`
	Documents     []worksuiteDocSummary     `json:"documents"`
}

type factoryPipelineSummary struct {
	Name          string `json:"name"`
	DisplayName   string `json:"displayName,omitempty"`
	RepositoryRef string `json:"repositoryRef,omitempty"`
	Ready         bool   `json:"ready"`
}

type factoryWorkItemSummary struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	PipelineRef string `json:"pipelineRef,omitempty"`
	State       string `json:"state,omitempty"`
	Phase       string `json:"phase,omitempty"`
	PRURL       string `json:"prURL,omitempty"`
}

type factoryIntegrationStatus struct {
	Available     bool                     `json:"available"`
	Reason        string                   `json:"reason,omitempty"`
	PipelineCount int                      `json:"pipelineCount"`
	WorkItemCount int                      `json:"workItemCount"`
	Pipelines     []factoryPipelineSummary `json:"pipelines"`
	WorkItems     []factoryWorkItemSummary `json:"workItems"`
}

type agentSummary struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
}

type agentsIntegrationStatus struct {
	Available  bool           `json:"available"`
	Reason     string         `json:"reason,omitempty"`
	AgentCount int            `json:"agentCount"`
	RunCount   int            `json:"runCount"`
	Agents     []agentSummary `json:"agents"`
}

type integrationsResponse struct {
	Edges          edgesIntegrationStatus          `json:"edges"`
	Infrastructure infrastructureIntegrationStatus `json:"infrastructure"`
	Code           codeIntegrationStatus           `json:"code"`
	Worksuite      worksuiteIntegrationStatus      `json:"worksuite"`
	Factory        factoryIntegrationStatus        `json:"factory"`
	Agents         agentsIntegrationStatus         `json:"agents"`
}

func probeEdges(ctx context.Context, call addon.Call) edgesIntegrationStatus {
	out := edgesIntegrationStatus{
		Targets: []edgeTargetSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}

	type kindSpec struct {
		gvr  schema.GroupVersionResource
		kind string
	}
	specs := []kindSpec{
		{gvr: edgesKubernetesGVR, kind: "kubernetescluster"},
		{gvr: edgesLinuxGVR, kind: "linuxserver"},
		{gvr: edgesMacOSGVR, kind: "macosserver"},
		{gvr: edgesWindowsGVR, kind: "windowsserver"},
	}

	var firstErr error
	anyOK := false
	for _, s := range specs {
		list, err := call.Workspace.Resource(s.gvr).List(ctx, metav1.ListOptions{})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		anyOK = true
		switch s.kind {
		case "kubernetescluster":
			out.KubernetesCount = len(list.Items)
		case "linuxserver":
			out.LinuxCount = len(list.Items)
		case "macosserver":
			out.MacOSCount = len(list.Items)
		case "windowsserver":
			out.WindowsCount = len(list.Items)
		}
		out.TotalCount += len(list.Items)
		for i := range list.Items {
			item := &list.Items[i]
			connected := nestedBool(item, "status", "connected")
			if connected {
				out.ConnectedCount++
			}
			if len(out.Targets) >= maxIntegrationItems {
				continue
			}
			phase := nestedString(item, "status", "phase")
			if phase == "" && connected {
				phase = "Ready"
			}
			url := nestedString(item, "status", "URL")
			if url == "" {
				url = nestedString(item, "status", "url")
			}
			out.Targets = append(out.Targets, edgeTargetSummary{
				Name:              item.GetName(),
				Kind:              s.kind,
				Phase:             phase,
				Connected:         connected,
				Hostname:          nestedString(item, "status", "hostname"),
				AgentVersion:      nestedString(item, "status", "agentVersion"),
				LastHeartbeatTime: nestedString(item, "status", "lastHeartbeatTime"),
				URL:               url,
			})
		}
	}

	if !anyOK {
		out.Reason = unavailableReason(firstErr)
		return out
	}
	out.Available = true
	sort.Slice(out.Targets, func(i, j int) bool {
		if out.Targets[i].Connected != out.Targets[j].Connected {
			return out.Targets[i].Connected
		}
		if out.Targets[i].Kind != out.Targets[j].Kind {
			return out.Targets[i].Kind < out.Targets[j].Kind
		}
		return out.Targets[i].Name < out.Targets[j].Name
	})
	return out
}

func instanceIsReady(u *unstructured.Unstructured) bool {
	if strings.EqualFold(nestedString(u, "status", "phase"), "Ready") {
		return true
	}
	conds, ok, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	if !ok {
		return false
	}
	for _, raw := range conds {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		t, _ := m["type"].(string)
		s, _ := m["status"].(string)
		if t == "Ready" && strings.EqualFold(s, "True") {
			return true
		}
	}
	return false
}

func probeInfrastructure(ctx context.Context, call addon.Call) infrastructureIntegrationStatus {
	out := infrastructureIntegrationStatus{
		Instances: []infraInstanceSummary{},
		Templates: []infraTemplateSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}

	insts, instErr := call.Workspace.Resource(infraInstancesGVR).List(ctx, metav1.ListOptions{})
	tmpls, tmplErr := call.Workspace.Resource(infraTemplatesGVR).List(ctx, metav1.ListOptions{})
	if instErr != nil && tmplErr != nil {
		out.Reason = unavailableReason(instErr)
		return out
	}
	out.Available = true
	if instErr == nil {
		out.InstanceCount = len(insts.Items)
		for i := range insts.Items {
			item := &insts.Items[i]
			ready := instanceIsReady(item)
			if ready {
				out.ReadyCount++
			}
			if len(out.Instances) >= maxIntegrationItems {
				continue
			}
			tmpl := nestedString(item, "spec", "template")
			if tmpl == "" {
				tmpl = nestedString(item, "status", "template")
			}
			url := nestedString(item, "status", "url")
			if url == "" {
				url = nestedString(item, "status", "URL")
			}
			out.Instances = append(out.Instances, infraInstanceSummary{
				Name:         item.GetName(),
				Template:     tmpl,
				Phase:        nestedString(item, "status", "phase"),
				NetworkPhase: nestedString(item, "status", "railgridNetworkPhase"),
				URL:          url,
				Ready:        ready,
			})
		}
		sort.Slice(out.Instances, func(i, j int) bool { return out.Instances[i].Name < out.Instances[j].Name })
	}
	if tmplErr == nil {
		out.TemplateCount = len(tmpls.Items)
		for i := range tmpls.Items {
			if len(out.Templates) >= maxIntegrationItems {
				break
			}
			item := &tmpls.Items[i]
			dn := nestedString(item, "spec", "displayName")
			if dn == "" {
				dn = item.GetName()
			}
			out.Templates = append(out.Templates, infraTemplateSummary{
				Name:        item.GetName(),
				DisplayName: dn,
				Category:    nestedString(item, "spec", "category"),
				Version:     nestedString(item, "spec", "version"),
				Exposure:    nestedString(item, "spec", "exposure"),
			})
		}
		sort.Slice(out.Templates, func(i, j int) bool { return out.Templates[i].Name < out.Templates[j].Name })
	}
	return out
}

func probeCode(ctx context.Context, call addon.Call) codeIntegrationStatus {
	out := codeIntegrationStatus{
		Repositories: []codeRepoSummary{},
		PullRequests: []codePRSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	repos, reposErr := call.Workspace.Resource(codeRepositoriesGVR).List(ctx, metav1.ListOptions{})
	prs, prsErr := call.Workspace.Resource(codePullRequestsGVR).List(ctx, metav1.ListOptions{})
	if reposErr != nil && prsErr != nil {
		out.Reason = unavailableReason(reposErr)
		return out
	}
	out.Available = true
	if reposErr == nil {
		out.RepositoryCount = len(repos.Items)
		for i := range repos.Items {
			if len(out.Repositories) >= maxIntegrationItems {
				break
			}
			r := &repos.Items[i]
			out.Repositories = append(out.Repositories, codeRepoSummary{
				Name:          r.GetName(),
				RepoName:      nestedString(r, "spec", "name"),
				Owner:         nestedString(r, "spec", "owner"),
				DefaultBranch: nestedString(r, "spec", "defaultBranch"),
				HTMLURL:       nestedString(r, "status", "htmlURL"),
			})
		}
		sort.Slice(out.Repositories, func(i, j int) bool { return out.Repositories[i].Name < out.Repositories[j].Name })
	}
	if prsErr == nil {
		out.PullRequestCount = len(prs.Items)
		for i := range prs.Items {
			if len(out.PullRequests) >= maxIntegrationItems {
				break
			}
			pr := &prs.Items[i]
			out.PullRequests = append(out.PullRequests, codePRSummary{
				Name:          pr.GetName(),
				RepositoryRef: nestedString(pr, "spec", "repositoryRef"),
				Number:        nestedInt(pr, "status", "number"),
				Title:         nestedString(pr, "spec", "title"),
				Branch:        nestedString(pr, "spec", "branch"),
				Base:          nestedString(pr, "spec", "base"),
				Phase:         nestedString(pr, "status", "phase"),
				HTMLURL:       nestedString(pr, "status", "htmlURL"),
				Merged:        nestedBool(pr, "status", "merged"),
			})
		}
		sort.Slice(out.PullRequests, func(i, j int) bool { return out.PullRequests[i].Name < out.PullRequests[j].Name })
	}
	return out
}

func probeWorksuite(ctx context.Context, call addon.Call) worksuiteIntegrationStatus {
	out := worksuiteIntegrationStatus{
		Libraries: []worksuiteLibrarySummary{},
		Documents: []worksuiteDocSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	docs, docsErr := call.Workspace.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{})
	libs, libsErr := call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{})
	if docsErr != nil && libsErr != nil {
		out.Reason = unavailableReason(docsErr)
		return out
	}
	out.Available = true
	if libsErr == nil {
		out.LibraryCount = len(libs.Items)
		for i := range libs.Items {
			if len(out.Libraries) >= maxIntegrationItems {
				break
			}
			lib := &libs.Items[i]
			out.Libraries = append(out.Libraries, worksuiteLibrarySummary{
				Name:  lib.GetName(),
				Title: nestedString(lib, "spec", "title"),
			})
		}
		sort.Slice(out.Libraries, func(i, j int) bool { return out.Libraries[i].Name < out.Libraries[j].Name })
	}
	if docsErr == nil {
		out.DocumentCount = len(docs.Items)
		for i := range docs.Items {
			if len(out.Documents) >= maxIntegrationItems {
				break
			}
			doc := &docs.Items[i]
			out.Documents = append(out.Documents, worksuiteDocSummary{
				Name:  doc.GetName(),
				Title: nestedString(doc, "spec", "title"),
			})
		}
		sort.Slice(out.Documents, func(i, j int) bool { return out.Documents[i].Name < out.Documents[j].Name })
	}
	// Worksuite serves documentlibraries/default virtually when 0 DocumentLibrary CRs exist.
	if out.DocumentCount == 0 && call.Config != nil {
		lib := defaultWorksuiteLibrary
		if len(out.Libraries) > 0 && out.Libraries[0].Name != "" {
			lib = out.Libraries[0].Name
		}
		var listResp struct {
			Items []struct {
				Name  string `json:"name"`
				Title string `json:"title"`
			} `json:"items"`
		}
		if err := callVerb(ctx, call.Config, worksuiteLibrariesGVR, lib, "list-documents", map[string]any{}, &listResp); err == nil && len(listResp.Items) > 0 {
			out.DocumentCount = len(listResp.Items)
			for i, item := range listResp.Items {
				if i >= maxIntegrationItems {
					break
				}
				out.Documents = append(out.Documents, worksuiteDocSummary{
					Name:  item.Name,
					Title: item.Title,
				})
			}
		}
	}
	return out
}

func probeFactory(ctx context.Context, call addon.Call) factoryIntegrationStatus {
	out := factoryIntegrationStatus{
		Pipelines: []factoryPipelineSummary{},
		WorkItems: []factoryWorkItemSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	pipes, err := call.Workspace.Resource(factoryPipelinesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		out.Reason = unavailableReason(err)
		return out
	}
	out.Available = true
	out.PipelineCount = len(pipes.Items)
	for i := range pipes.Items {
		if len(out.Pipelines) >= maxIntegrationItems {
			break
		}
		p := &pipes.Items[i]
		out.Pipelines = append(out.Pipelines, factoryPipelineSummary{
			Name:          p.GetName(),
			DisplayName:   nestedString(p, "spec", "displayName"),
			RepositoryRef: nestedString(p, "spec", "repositoryRef"),
			Ready:         nestedBool(p, "status", "ready"),
		})
	}
	sort.Slice(out.Pipelines, func(i, j int) bool { return out.Pipelines[i].Name < out.Pipelines[j].Name })

	if items, wiErr := call.Workspace.Resource(factoryWorkItemsGVR).List(ctx, metav1.ListOptions{}); wiErr == nil {
		out.WorkItemCount = len(items.Items)
		for i := range items.Items {
			if len(out.WorkItems) >= maxIntegrationItems {
				break
			}
			wi := &items.Items[i]
			out.WorkItems = append(out.WorkItems, factoryWorkItemSummary{
				Name:        wi.GetName(),
				Title:       nestedString(wi, "spec", "title"),
				PipelineRef: nestedString(wi, "spec", "pipelineRef"),
				State:       nestedString(wi, "spec", "state"),
				Phase:       nestedString(wi, "status", "phase"),
				PRURL:       nestedString(wi, "status", "pullRequest", "url"),
			})
		}
		sort.Slice(out.WorkItems, func(i, j int) bool { return out.WorkItems[i].Name < out.WorkItems[j].Name })
	}
	return out
}

func probeAgents(ctx context.Context, call addon.Call) agentsIntegrationStatus {
	out := agentsIntegrationStatus{
		Agents: []agentSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	agentsList, agentsErr := call.Workspace.Resource(agentsAgentsGVR).List(ctx, metav1.ListOptions{})
	if agentsErr != nil {
		out.Reason = unavailableReason(agentsErr)
		return out
	}
	out.Available = true
	out.AgentCount = len(agentsList.Items)
	for i := range agentsList.Items {
		if len(out.Agents) >= maxIntegrationItems {
			break
		}
		a := &agentsList.Items[i]
		out.Agents = append(out.Agents, agentSummary{
			Name:        a.GetName(),
			DisplayName: nestedString(a, "spec", "displayName"),
			Description: nestedString(a, "spec", "description"),
		})
	}
	sort.Slice(out.Agents, func(i, j int) bool { return out.Agents[i].Name < out.Agents[j].Name })

	if runsList, runsErr := call.Workspace.Resource(agentsRunsGVR).List(ctx, metav1.ListOptions{}); runsErr == nil {
		out.RunCount = len(runsList.Items)
	}
	return out
}

func gatherIntegrations(ctx context.Context, call addon.Call) integrationsResponse {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var resp integrationsResponse
	var wg sync.WaitGroup
	wg.Add(6)
	go func() { defer wg.Done(); resp.Edges = probeEdges(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Infrastructure = probeInfrastructure(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Code = probeCode(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Worksuite = probeWorksuite(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Factory = probeFactory(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Agents = probeAgents(probeCtx, call) }()
	wg.Wait()
	return resp
}

func resolveWorksuiteLibrary(ctx context.Context, call addon.Call, requested string) string {
	if trimmed := strings.TrimSpace(requested); trimmed != "" {
		return trimmed
	}
	if call.Workspace != nil {
		if list, err := call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{}); err == nil && len(list.Items) > 0 {
			sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].GetName() < list.Items[j].GetName() })
			return list.Items[0].GetName()
		}
	}
	// Never pre-GET documentlibraries/default; Worksuite serves it virtually.
	return defaultWorksuiteLibrary
}

func suffixedDNSName(prefix, raw string) string {
	base := sanitizeDNSName(prefix + "-" + raw)
	if len(base) > 54 {
		base = strings.TrimRight(base[:54], "-")
	}
	if base == "" {
		base = "item"
	}
	return base + "-" + shortRand()
}

// --- Verb: POST runbookexecutions/{name}/publish-audit-doc ---

type publishAuditDocInput struct {
	Library         string `json:"library,omitempty"`
	Title           string `json:"title,omitempty"`
	RootCause       string `json:"rootCause,omitempty"`
	FollowUpActions string `json:"followUpActions,omitempty"`
	IncludeCommands bool   `json:"includeCommands,omitempty"`
}

type publishAuditDocResult struct {
	Available       bool                              `json:"available"`
	Reason          string                            `json:"reason,omitempty"`
	Document        string                            `json:"document,omitempty"`
	Title           string                            `json:"title"`
	Library         string                            `json:"library"`
	PreviewMarkdown string                            `json:"previewMarkdown"`
	Execution       *runbooksv1alpha1.RunbookExecution `json:"execution,omitempty"`
}

func buildAuditReportMarkdown(detail runbooks.ExecutionDetailResponse, in publishAuditDocInput) string {
	exec := detail.Execution
	rb := detail.Runbook
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Post-Execution Audit Report: %s", exec.Spec.Title)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> **Execution:** `%s` · **Runbook:** `%s` · **State:** `%s` · **Environment:** `%s`\n\n",
		exec.Name,
		exec.Spec.RunbookRef,
		strings.ToUpper(exec.Spec.State),
		strings.ToUpper(exec.Spec.Environment),
	)

	b.WriteString("## Execution Summary\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	if rb != nil {
		fmt.Fprintf(&b, "| Runbook | %s (`%s`) |\n", rb.Spec.Title, rb.Name)
		fmt.Fprintf(&b, "| Service / Owner | `%s` / %s |\n", rb.Spec.Service, rb.Spec.Owner)
		fmt.Fprintf(&b, "| Severity / Category | `%s` / `%s` |\n", strings.ToUpper(rb.Spec.Severity), rb.Spec.Category)
	}
	if exec.Spec.IncidentRef != "" {
		fmt.Fprintf(&b, "| Incident Reference | `%s` |\n", exec.Spec.IncidentRef)
	}
	if tKind := exec.Annotations[annotationTargetKind]; tKind != "" {
		tName := exec.Annotations[annotationTargetName]
		fmt.Fprintf(&b, "| Target Resource | `%s/%s` |\n", tKind, tName)
	}
	fmt.Fprintf(&b, "| Triggered By | %s |\n", exec.Spec.TriggeredBy)
	if exec.Spec.StartedAt != nil {
		fmt.Fprintf(&b, "| Started At | %s |\n", exec.Spec.StartedAt.Time.UTC().Format(time.RFC3339))
	}
	if exec.Spec.FinishedAt != nil {
		fmt.Fprintf(&b, "| Finished At | %s |\n", exec.Spec.FinishedAt.Time.UTC().Format(time.RFC3339))
	}
	fmt.Fprintf(&b, "| Elapsed Duration | %ds (%dm est., variance %+ds) |\n", detail.ElapsedSeconds, detail.EstimatedMinutes, detail.SLAVarianceSeconds)
	fmt.Fprintf(&b, "| Step Progress | %s (%d completed, %d skipped, %d failed, %d pending of %d) |\n\n",
		runbooks.FormatBpsPercent(detail.Progress.ProgressBps),
		detail.Progress.CompletedSteps,
		detail.Progress.SkippedSteps,
		detail.Progress.FailedSteps,
		detail.Progress.PendingSteps,
		detail.Progress.TotalSteps,
	)

	if strings.TrimSpace(exec.Spec.Summary) != "" {
		b.WriteString("### Outcome & Operator Handoff\n\n")
		b.WriteString(strings.TrimSpace(exec.Spec.Summary))
		b.WriteString("\n\n")
	}
	if strings.TrimSpace(exec.Spec.AbortReason) != "" {
		fmt.Fprintf(&b, "### Abort Reason\n\n%s\n\n", strings.TrimSpace(exec.Spec.AbortReason))
	}

	b.WriteString("## Step-by-Step Execution Ledger\n\n")
	b.WriteString("| # | Step | Role | Status | Approval | Duration | Est. | Operator | Notes / Override |\n")
	b.WriteString("| ---: | --- | --- | --- | --- | ---: | ---: | --- | --- |\n")
	for _, s := range detail.Steps {
		approval := "No"
		if s.RequiresApproval {
			approval = "Required"
		}
		noteParts := []string{}
		if strings.TrimSpace(s.OutputNote) != "" {
			noteParts = append(noteParts, strings.ReplaceAll(strings.TrimSpace(s.OutputNote), "\n", " "))
		}
		if strings.TrimSpace(s.OverrideReason) != "" {
			noteParts = append(noteParts, "OVERRIDE: "+strings.ReplaceAll(strings.TrimSpace(s.OverrideReason), "\n", " "))
		}
		note := strings.Join(noteParts, " · ")
		if note == "" {
			note = "—"
		}
		note = strings.ReplaceAll(note, "|", "\\|")
		op := s.Operator
		if op == "" {
			op = "—"
		}
		role := s.OwnerRole
		if role == "" {
			role = "—"
		}
		fmt.Fprintf(&b, "| %d | %s (`%s`) | %s | `%s` | %s | %ds | %dm | %s | %s |\n",
			s.StepOrder,
			strings.ReplaceAll(s.Title, "|", "\\|"),
			s.StepID,
			role,
			s.Status,
			approval,
			s.DurationSeconds,
			s.ExpectedMinutes,
			op,
			note,
		)
	}
	b.WriteString("\n")

	if in.IncludeCommands {
		hasCmd := false
		for _, s := range detail.Steps {
			if strings.TrimSpace(s.Command) != "" || strings.TrimSpace(s.RollbackNote) != "" {
				hasCmd = true
				break
			}
		}
		if hasCmd {
			b.WriteString("## Commands & Rollback Guards\n\n")
			for _, s := range detail.Steps {
				if strings.TrimSpace(s.Command) == "" && strings.TrimSpace(s.RollbackNote) == "" {
					continue
				}
				fmt.Fprintf(&b, "### %d. %s\n\n", s.StepOrder, s.Title)
				if strings.TrimSpace(s.Command) != "" {
					fmt.Fprintf(&b, "```sh\n%s\n```\n\n", strings.TrimSpace(s.Command))
				}
				if strings.TrimSpace(s.RollbackNote) != "" {
					fmt.Fprintf(&b, "- **Rollback Guard:** %s\n\n", strings.TrimSpace(s.RollbackNote))
				}
			}
		}
	}

	b.WriteString("## Root Cause & Contributing Factors\n\n")
	if strings.TrimSpace(in.RootCause) != "" {
		b.WriteString(strings.TrimSpace(in.RootCause))
		b.WriteString("\n\n")
	} else {
		b.WriteString("_Summarize the triggering fault, detection latency, and operational bottlenecks observed during this execution._\n\n")
	}

	b.WriteString("## Follow-Up & Automation Actions\n\n")
	if strings.TrimSpace(in.FollowUpActions) != "" {
		b.WriteString(strings.TrimSpace(in.FollowUpActions))
		b.WriteString("\n\n")
	} else {
		b.WriteString("- [ ] Review failed or slow steps for automation via Draft Factory WorkItem\n")
		b.WriteString("- [ ] Verify rollback notes and Edge/Infra diagnostic commands remain current\n")
		b.WriteString("- [ ] Update correlated Statuspage incident & monitoring thresholds\n")
	}
	return b.String()
}

func doPublishAuditDoc(ctx context.Context, ws database.Workspace, call addon.Call, execName string, in publishAuditDocInput) (*publishAuditDocResult, error) {
	if strings.TrimSpace(execName) == "" {
		return nil, badInputError{msg: "execution name is required"}
	}
	detail, err := loadExecutionDetail(ctx, ws, call, execName)
	if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Post-Execution Audit Report: %s", detail.Execution.Spec.Title)
	}
	library := resolveWorksuiteLibrary(ctx, call, in.Library)
	docName := suffixedDNSName("audit", detail.Execution.Name)
	markdown := buildAuditReportMarkdown(detail, in)

	if call.Config == nil {
		return &publishAuditDocResult{
			Available:       false,
			Reason:          "workspace verbcall client is not configured",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Execution:       &detail.Execution,
		}, nil
	}

	var out struct {
		Document struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"document"`
	}
	err = callVerb(ctx, call.Config, worksuiteLibrariesGVR, library, "create-document", map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}, &out)
	if err != nil {
		if isPlatformUnavailable(err) {
			return &publishAuditDocResult{
				Available:       false,
				Reason:          fmt.Sprintf("Worksuite is unavailable via add-on service account: %s", unavailableReason(err)),
				Document:        docName,
				Title:           title,
				Library:         library,
				PreviewMarkdown: markdown,
				Execution:       &detail.Execution,
			}, nil
		}
		var ve *verbcall.Error
		if errors.As(err, &ve) && ve.Status >= 400 && ve.Status < 500 {
			return nil, &callError{
				Status:  ve.Status,
				Code:    "WorksuitePublishFailed",
				Message: ve.Error(),
			}
		}
		return nil, &callError{
			Status:  http.StatusBadGateway,
			Code:    "WorksuitePublishFailed",
			Message: err.Error(),
		}
	}

	finalName := out.Document.Name
	if finalName == "" {
		finalName = docName
	}
	finalTitle := out.Document.Title
	if finalTitle == "" {
		finalTitle = title
	}

	execCopy := detail.Execution.DeepCopy()
	if execCopy.Annotations == nil {
		execCopy.Annotations = map[string]string{}
	}
	execCopy.Annotations[annotationAuditDoc] = finalName
	execCopy.Annotations[annotationAuditDocTitle] = finalTitle
	execCopy.Annotations[annotationAuditDocLibrary] = library
	if updated, uErr := updateExecution(ctx, call, execCopy); uErr == nil {
		execCopy = updated
	}

	return &publishAuditDocResult{
		Available:       true,
		Document:        finalName,
		Title:           finalTitle,
		Library:         library,
		PreviewMarkdown: markdown,
		Execution:       execCopy,
	}, nil
}

// --- Verb: POST runbooks/{name}/automate-step-workitem ---

type automateStepWorkItemInput struct {
	StepID             string   `json:"stepId,omitempty"`
	PipelineRef        string   `json:"pipelineRef,omitempty"`
	Title              string   `json:"title,omitempty"`
	Notes              string   `json:"notes,omitempty"`
	TargetKind         string   `json:"targetKind,omitempty"`
	TargetName         string   `json:"targetName,omitempty"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
}

type automateStepWorkItemResult struct {
	Available          bool                      `json:"available"`
	Created            bool                      `json:"created"`
	SchemaLag          bool                      `json:"schemaLag,omitempty"`
	Reason             string                    `json:"reason,omitempty"`
	Remediation        string                    `json:"remediation,omitempty"`
	WorkItem           string                    `json:"workItem,omitempty"`
	PipelineRef        string                    `json:"pipelineRef,omitempty"`
	State              string                    `json:"state"` // ALWAYS "Draft"
	Title              string                    `json:"title"`
	StepID             string                    `json:"stepId"`
	StepTitle          string                    `json:"stepTitle"`
	AcceptanceCriteria []string                  `json:"acceptanceCriteria,omitempty"`
	ManifestYAML       string                    `json:"manifestYAML,omitempty"`
	ManifestJSON       string                    `json:"manifestJSON,omitempty"`
	Runbook            *runbooksv1alpha1.Runbook `json:"runbook,omitempty"`
}

func isFactoryDraftSchemaLag(err error) bool {
	if err == nil {
		return false
	}
	if !apierrors.IsInvalid(err) && !apierrors.IsBadRequest(err) {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "draft") ||
		strings.Contains(msg, "spec.state") ||
		(strings.Contains(msg, "state") && (strings.Contains(msg, "unsupported value") || strings.Contains(msg, "supported values") || strings.Contains(msg, "enum")))
}

func formatManifestPayloads(obj map[string]any) (yamlText, jsonText string) {
	if rawJSON, err := json.MarshalIndent(obj, "", "  "); err == nil {
		jsonText = string(rawJSON)
	}
	if rawYAML, err := sigsyaml.Marshal(obj); err == nil {
		yamlText = string(rawYAML)
	}
	return yamlText, jsonText
}

func doAutomateStepWorkItem(ctx context.Context, call addon.Call, runbookName string, in automateStepWorkItemInput) (*automateStepWorkItemResult, error) {
	if strings.TrimSpace(runbookName) == "" {
		return nil, badInputError{msg: "runbook name is required"}
	}
	rb, err := getRunbook(ctx, call, runbookName)
	if err != nil {
		return nil, err
	}
	if len(rb.Spec.Steps) == 0 {
		return nil, badInputError{msg: fmt.Sprintf("runbook %q has no steps to automate", runbookName)}
	}

	// Enforce parent/child ownership: requested stepId MUST belong to this runbook.
	var step *runbooksv1alpha1.RunbookStep
	reqStepID := strings.TrimSpace(in.StepID)
	if reqStepID == "" {
		step = &rb.Spec.Steps[0]
	} else {
		for i := range rb.Spec.Steps {
			if rb.Spec.Steps[i].ID == reqStepID {
				step = &rb.Spec.Steps[i]
				break
			}
		}
		if step == nil {
			return nil, fmt.Errorf("%w: step %q does not belong to runbook %q", runbooks.ErrStepNotFound, reqStepID, runbookName)
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Automate runbook step: %s (%s)", step.Title, rb.Spec.Service)
	}
	if len(title) > 200 {
		title = title[:197] + "..."
	}

	criteria := make([]string, 0, len(in.AcceptanceCriteria)+4)
	for _, c := range in.AcceptanceCriteria {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			criteria = append(criteria, trimmed)
		}
	}
	if len(criteria) == 0 {
		criteria = []string{
			fmt.Sprintf("Automated script or job replaces manual step `%s` for `%s`", step.ID, rb.Spec.Service),
			"Idempotent dry-run mode verifies pre-conditions before mutating target state",
			"Rollback path matches the runbook rollback guard and is covered by automated tests",
			"Execution emits structured audit logs compatible with RunbookExecution step notes",
		}
	}

	var desc strings.Builder
	fmt.Fprintf(&desc, "## Automate Manual Runbook Step\n\n")
	fmt.Fprintf(&desc, "- **Runbook:** `%s` (%s)\n", rb.Name, rb.Spec.Title)
	fmt.Fprintf(&desc, "- **Service / Owner:** `%s` / %s\n", rb.Spec.Service, rb.Spec.Owner)
	fmt.Fprintf(&desc, "- **Severity / Category:** `%s` / `%s`\n", rb.Spec.Severity, rb.Spec.Category)
	fmt.Fprintf(&desc, "- **Step ID:** `%s` — %s\n", step.ID, step.Title)
	if step.OwnerRole != "" {
		fmt.Fprintf(&desc, "- **Owner Role:** %s\n", step.OwnerRole)
	}
	if step.RequiresApproval {
		desc.WriteString("- **Approval Gate:** Required — retain explicit human approval before production execution\n")
	}
	if tKind := strings.TrimSpace(in.TargetKind); tKind != "" && strings.TrimSpace(in.TargetName) != "" {
		fmt.Fprintf(&desc, "- **Target Resource:** `%s/%s`\n", tKind, strings.TrimSpace(in.TargetName))
	}
	if strings.TrimSpace(step.Description) != "" {
		fmt.Fprintf(&desc, "\n### Current Manual Procedure\n\n%s\n", strings.TrimSpace(step.Description))
	}
	if strings.TrimSpace(step.Command) != "" {
		fmt.Fprintf(&desc, "\n### Reference Command\n\n```sh\n%s\n```\n", strings.TrimSpace(step.Command))
	}
	if strings.TrimSpace(step.RollbackNote) != "" {
		fmt.Fprintf(&desc, "\n### Rollback Guard\n\n%s\n", strings.TrimSpace(step.RollbackNote))
	}
	if strings.TrimSpace(in.Notes) != "" {
		fmt.Fprintf(&desc, "\n### SRE Automation Notes\n\n%s\n", strings.TrimSpace(in.Notes))
	}

	// Discover pipelineRef cleanly before creating.
	pipelineRef := strings.TrimSpace(in.PipelineRef)
	if pipelineRef == "" {
		if call.Workspace == nil {
			pipelineRef = "default"
		} else {
			pipes, listErr := call.Workspace.Resource(factoryPipelinesGVR).List(ctx, metav1.ListOptions{})
			if listErr != nil {
				if isPlatformUnavailable(listErr) {
					wiObj := buildDraftWorkItemObject(suffixedDNSName("rb-auto", step.ID), "default", title, desc.String(), criteria, rb.Name, step.ID)
					yamlText, jsonText := formatManifestPayloads(wiObj)
					return &automateStepWorkItemResult{
						Available:          false,
						Created:            false,
						Reason:             fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(listErr)),
						State:              "Draft",
						PipelineRef:        "default",
						Title:              title,
						StepID:             step.ID,
						StepTitle:          step.Title,
						AcceptanceCriteria: criteria,
						ManifestYAML:       yamlText,
						ManifestJSON:       jsonText,
						Runbook:            rb,
					}, nil
				}
				return nil, listErr
			}
			if len(pipes.Items) > 0 {
				sort.Slice(pipes.Items, func(i, j int) bool { return pipes.Items[i].GetName() < pipes.Items[j].GetName() })
				pipelineRef = pipes.Items[0].GetName()
			}
		}
	}

	wiName := suffixedDNSName("rb-auto", step.ID)
	effectivePipe := pipelineRef
	if effectivePipe == "" {
		effectivePipe = "default"
	}
	wiObj := buildDraftWorkItemObject(wiName, effectivePipe, title, desc.String(), criteria, rb.Name, step.ID)
	yamlText, jsonText := formatManifestPayloads(wiObj)

	if pipelineRef == "" {
		return &automateStepWorkItemResult{
			Available:          false,
			Created:            false,
			Reason:             "Factory is connected, but no Pipelines exist in this workspace yet. Create a Factory Pipeline or copy the Draft manifest below.",
			State:              "Draft",
			Title:              title,
			StepID:             step.ID,
			StepTitle:          step.Title,
			AcceptanceCriteria: criteria,
			ManifestYAML:       yamlText,
			ManifestJSON:       jsonText,
			Runbook:            rb,
		}, nil
	}

	if call.Workspace == nil {
		return &automateStepWorkItemResult{
			Available:          false,
			Created:            false,
			Reason:             "workspace client unavailable",
			State:              "Draft",
			PipelineRef:        pipelineRef,
			Title:              title,
			StepID:             step.ID,
			StepTitle:          step.Title,
			AcceptanceCriteria: criteria,
			ManifestYAML:       yamlText,
			ManifestJSON:       jsonText,
			Runbook:            rb,
		}, nil
	}

	created, err := call.Workspace.Resource(factoryWorkItemsGVR).Create(ctx, &unstructured.Unstructured{Object: wiObj}, metav1.CreateOptions{})
	if err != nil {
		if isPlatformUnavailable(err) {
			return &automateStepWorkItemResult{
				Available:          false,
				Created:            false,
				Reason:             fmt.Sprintf("Factory WorkItem creation is unavailable in this workspace: %s", unavailableReason(err)),
				State:              "Draft",
				PipelineRef:        pipelineRef,
				Title:              title,
				StepID:             step.ID,
				StepTitle:          step.Title,
				AcceptanceCriteria: criteria,
				ManifestYAML:       yamlText,
				ManifestJSON:       jsonText,
				Runbook:            rb,
			}, nil
		}
		if isFactoryDraftSchemaLag(err) {
			return &automateStepWorkItemResult{
				Available:          false,
				Created:            false,
				SchemaLag:          true,
				Reason:             fmt.Sprintf("Factory WorkItem CRD rejected state \"Draft\" (schema lag): %v", err),
				Remediation:        "This workspace's Factory WorkItem CRD does not yet permit spec.state: \"Draft\". Runbooks never submits \"Active\" WorkItems automatically to avoid unintended autonomous PRs. Upgrade Factory or apply this Draft manifest once updated.",
				State:              "Draft",
				PipelineRef:        pipelineRef,
				Title:              title,
				StepID:             step.ID,
				StepTitle:          step.Title,
				AcceptanceCriteria: criteria,
				ManifestYAML:       yamlText,
				ManifestJSON:       jsonText,
				Runbook:            rb,
			}, nil
		}
		return nil, err
	}

	createdName := created.GetName()
	if createdName == "" {
		createdName = wiName
	}

	rbCopy := rb.DeepCopy()
	if rbCopy.Annotations == nil {
		rbCopy.Annotations = map[string]string{}
	}
	rbCopy.Annotations[annotationFactoryWorkItem] = createdName
	rbCopy.Annotations[annotationFactoryPipeline] = pipelineRef
	rbCopy.Annotations[annotationFactoryStepID] = step.ID
	if updated, uErr := updateRunbook(ctx, call, rbCopy); uErr == nil {
		rbCopy = updated
	}

	return &automateStepWorkItemResult{
		Available:          true,
		Created:            true,
		SchemaLag:          false,
		WorkItem:           createdName,
		PipelineRef:        pipelineRef,
		State:              "Draft",
		Title:              title,
		StepID:             step.ID,
		StepTitle:          step.Title,
		AcceptanceCriteria: criteria,
		ManifestYAML:       yamlText,
		ManifestJSON:       jsonText,
		Runbook:            rbCopy,
	}, nil
}

// buildDraftWorkItemObject constructs a Factory WorkItem strictly pinned to
// spec.state: "Draft" (NEVER "Active").
func buildDraftWorkItemObject(name, pipelineRef, title, description string, criteria []string, runbookName, stepID string) map[string]any {
	const forcedDraftState = "Draft"
	criteriaAny := make([]any, len(criteria))
	for i, c := range criteria {
		criteriaAny[i] = c
	}
	return map[string]any{
		"apiVersion": factoryWorkItemsGVR.Group + "/" + factoryWorkItemsGVR.Version,
		"kind":       "WorkItem",
		"metadata": map[string]any{
			"name": name,
			"annotations": map[string]any{
				"runbooks.samples.railgrid.ai/runbook": runbookName,
				"runbooks.samples.railgrid.ai/step-id": stepID,
			},
		},
		"spec": map[string]any{
			"pipelineRef":        pipelineRef,
			"title":              title,
			"description":        description,
			"acceptanceCriteria": criteriaAny,
			"state":              forcedDraftState,
			"source": map[string]any{
				"kind":     "runbooks",
				"issueKey": fmt.Sprintf("%s/%s", runbookName, stepID),
			},
		},
	}
}
