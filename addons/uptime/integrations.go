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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	uptimev1alpha1 "github.com/railgrid/addon-samples/addons/uptime/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/uptime/uptime"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const maxIntegrationItems = 50

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

var (
	edgesClustersGVR = schema.GroupVersionResource{
		Group:    "edges.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "kubernetesclusters",
	}
	edgesServersGVR = schema.GroupVersionResource{
		Group:    "edges.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "linuxservers",
	}
	infraInstancesGVR = schema.GroupVersionResource{
		Group:    "infrastructure.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "instances",
	}
	worksuiteDocumentsGVR = schema.GroupVersionResource{
		Group:    "worksuite.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "documents",
	}
	worksuiteLibrariesGVR = schema.GroupVersionResource{
		Group:    "worksuite.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "documentlibraries",
	}
	factoryPipelinesGVR = schema.GroupVersionResource{
		Group:    "factory.providers.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "pipelines",
	}
	factoryWorkItemsGVR = schema.GroupVersionResource{
		Group:    "factory.providers.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "workitems",
	}
	agentsAgentsGVR = schema.GroupVersionResource{
		Group:    "agents.ai.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "agents",
	}
	agentsRunsGVR = schema.GroupVersionResource{
		Group:    "agents.ai.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "runs",
	}
)

type badInputError struct {
	msg string
}

func (e badInputError) Error() string { return e.msg }

// isPlatformUnavailable reports whether an error indicates an optional platform
// add-on API is absent, unbound, or forbidden in the caller's workspace.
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
		return ve.Status == http.StatusNotFound ||
			ve.Status == http.StatusForbidden ||
			ve.Status == http.StatusUnauthorized ||
			ve.Status == http.StatusMethodNotAllowed
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no matches for kind") ||
		strings.Contains(msg, "the server could not find the requested resource") ||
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
	switch {
	case meta.IsNoMatchError(err):
		return "not bound in this workspace"
	case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
		return "permission not granted in this workspace"
	case apierrors.IsNotFound(err):
		return "resource not available in this workspace"
	default:
		var ve *verbcall.Error
		if errors.As(err, &ve) {
			if ve.Status == http.StatusForbidden || ve.Status == http.StatusUnauthorized {
				return "permission not granted in this workspace"
			}
			if ve.Status == http.StatusNotFound || ve.Status == http.StatusMethodNotAllowed {
				return "resource not available in this workspace"
			}
		}
		msg := err.Error()
		if len(msg) > 180 {
			msg = msg[:180] + "…"
		}
		return msg
	}
}

// writeMappedError maps *verbcall.Error and Kubernetes API errors to accurate
// 4xx/502 responses instead of misleading 503 DatabaseUnavailable.
func writeMappedError(w http.ResponseWriter, err error) {
	var bi badInputError
	if errors.As(err, &bi) {
		addon.Fail(w, http.StatusBadRequest, "BadInput", bi.Error())
		return
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		status := ve.Status
		if status < 400 || status >= 500 {
			status = http.StatusBadGateway
		}
		code := ve.Code
		if code == "" {
			code = "UpstreamError"
		}
		addon.Fail(w, status, code, ve.Error())
		return
	}
	switch {
	case apierrors.IsBadRequest(err) || apierrors.IsInvalid(err):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsConflict(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case apierrors.IsMethodNotSupported(err):
		addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", err.Error())
	default:
		addon.Fail(w, http.StatusBadGateway, "UpstreamError", err.Error())
	}
}

type edgeNodeSummary struct {
	Name              string `json:"name"`
	Kind              string `json:"kind"`
	Connected         bool   `json:"connected"`
	Phase             string `json:"phase,omitempty"`
	Hostname          string `json:"hostname,omitempty"`
	AgentVersion      string `json:"agentVersion,omitempty"`
	LastHeartbeatTime string `json:"lastHeartbeatTime,omitempty"`
}

type edgesIntegrationStatus struct {
	Available       bool              `json:"available"`
	Reason          string            `json:"reason,omitempty"`
	ClusterCount    int               `json:"clusterCount"`
	ServerCount     int               `json:"serverCount"`
	ConnectedCount  int               `json:"connectedCount"`
	DisconnectedCnt int               `json:"disconnectedCount"`
	Clusters        []edgeNodeSummary `json:"clusters"`
	Servers         []edgeNodeSummary `json:"servers"`
}

type infraInstanceSummary struct {
	Name         string `json:"name"`
	Template     string `json:"template,omitempty"`
	Phase        string `json:"phase,omitempty"`
	NetworkPhase string `json:"networkPhase,omitempty"`
	Message      string `json:"message,omitempty"`
	Ready        bool   `json:"ready"`
}

type infrastructureIntegrationStatus struct {
	Available     bool                   `json:"available"`
	Reason        string                 `json:"reason,omitempty"`
	InstanceCount int                    `json:"instanceCount"`
	ReadyCount    int                    `json:"readyCount"`
	FailedCount   int                    `json:"failedCount"`
	Instances     []infraInstanceSummary `json:"instances"`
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
	Worksuite      worksuiteIntegrationStatus      `json:"worksuite"`
	Factory        factoryIntegrationStatus        `json:"factory"`
	Agents         agentsIntegrationStatus         `json:"agents"`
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

func instanceIsReady(u *unstructured.Unstructured) bool {
	phase := strings.ToLower(nestedString(u, "status", "phase"))
	if phase == "ready" || phase == "running" {
		return true
	}
	conds, found, err := unstructured.NestedSlice(u.Object, "status", "conditions")
	if err != nil || !found {
		return false
	}
	for _, raw := range conds {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := m["type"].(string); t == "Ready" {
			if st, _ := m["status"].(string); st == "True" {
				return true
			}
		}
	}
	return false
}

func probeEdges(ctx context.Context, call addon.Call) edgesIntegrationStatus {
	out := edgesIntegrationStatus{
		Clusters: []edgeNodeSummary{},
		Servers:  []edgeNodeSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	canClusters := mayAccess(ctx, call, edgesClustersGVR, "list", "") == nil
	canServers := mayAccess(ctx, call, edgesServersGVR, "list", "") == nil
	if !canClusters && !canServers {
		out.Reason = "permission not granted in this workspace"
		return out
	}
	var (
		clusters *unstructured.UnstructuredList
		servers  *unstructured.UnstructuredList
		cErr     error = errors.New("forbidden")
		sErr     error = errors.New("forbidden")
	)
	if canClusters {
		clusters, cErr = call.Workspace.Resource(edgesClustersGVR).List(ctx, metav1.ListOptions{})
	}
	if canServers {
		servers, sErr = call.Workspace.Resource(edgesServersGVR).List(ctx, metav1.ListOptions{})
	}
	if cErr != nil && sErr != nil {
		if canClusters {
			out.Reason = unavailableReason(cErr)
		} else {
			out.Reason = unavailableReason(sErr)
		}
		return out
	}
	out.Available = true
	if cErr == nil {
		out.ClusterCount = len(clusters.Items)
		for i := range clusters.Items {
			c := &clusters.Items[i]
			conn := nestedBool(c, "status", "connected")
			if conn {
				out.ConnectedCount++
			} else {
				out.DisconnectedCnt++
			}
			if len(out.Clusters) < maxIntegrationItems {
				out.Clusters = append(out.Clusters, edgeNodeSummary{
					Name:              c.GetName(),
					Kind:              "kubernetescluster",
					Connected:         conn,
					Phase:             nestedString(c, "status", "phase"),
					Hostname:          nestedString(c, "status", "hostname"),
					AgentVersion:      nestedString(c, "status", "agentVersion"),
					LastHeartbeatTime: nestedString(c, "status", "lastHeartbeatTime"),
				})
			}
		}
		sort.Slice(out.Clusters, func(i, j int) bool { return out.Clusters[i].Name < out.Clusters[j].Name })
	}
	if sErr == nil {
		out.ServerCount = len(servers.Items)
		for i := range servers.Items {
			s := &servers.Items[i]
			conn := nestedBool(s, "status", "connected")
			if conn {
				out.ConnectedCount++
			} else {
				out.DisconnectedCnt++
			}
			if len(out.Servers) < maxIntegrationItems {
				out.Servers = append(out.Servers, edgeNodeSummary{
					Name:              s.GetName(),
					Kind:              "linuxserver",
					Connected:         conn,
					Phase:             nestedString(s, "status", "phase"),
					Hostname:          nestedString(s, "status", "hostname"),
					AgentVersion:      nestedString(s, "status", "agentVersion"),
					LastHeartbeatTime: nestedString(s, "status", "lastHeartbeatTime"),
				})
			}
		}
		sort.Slice(out.Servers, func(i, j int) bool { return out.Servers[i].Name < out.Servers[j].Name })
	}
	return out
}

func probeInfrastructure(ctx context.Context, call addon.Call) infrastructureIntegrationStatus {
	out := infrastructureIntegrationStatus{
		Instances: []infraInstanceSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	if err := mayAccess(ctx, call, infraInstancesGVR, "list", ""); err != nil {
		out.Reason = "permission not granted in this workspace"
		return out
	}
	instances, err := call.Workspace.Resource(infraInstancesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		out.Reason = unavailableReason(err)
		return out
	}
	out.Available = true
	out.InstanceCount = len(instances.Items)
	for i := range instances.Items {
		inst := &instances.Items[i]
		ready := instanceIsReady(inst)
		phase := nestedString(inst, "status", "phase")
		if ready {
			out.ReadyCount++
		} else if strings.EqualFold(phase, "failed") || strings.EqualFold(phase, "error") {
			out.FailedCount++
		}
		if len(out.Instances) < maxIntegrationItems {
			tmpl := nestedString(inst, "status", "template")
			if tmpl == "" {
				tmpl = nestedString(inst, "spec", "template")
			}
			out.Instances = append(out.Instances, infraInstanceSummary{
				Name:         inst.GetName(),
				Template:     tmpl,
				Phase:        phase,
				NetworkPhase: nestedString(inst, "status", "railgridNetworkPhase"),
				Message:      nestedString(inst, "status", "message"),
				Ready:        ready,
			})
		}
	}
	sort.Slice(out.Instances, func(i, j int) bool { return out.Instances[i].Name < out.Instances[j].Name })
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
	canDocs := mayAccess(ctx, call, worksuiteDocumentsGVR, "list", "") == nil
	canLibs := mayAccess(ctx, call, worksuiteLibrariesGVR, "list", "") == nil
	if !canDocs && !canLibs {
		out.Reason = "permission not granted in this workspace"
		return out
	}
	var (
		docs    *unstructured.UnstructuredList
		libs    *unstructured.UnstructuredList
		docsErr error = errors.New("forbidden")
		libsErr error = errors.New("forbidden")
	)
	if canDocs {
		docs, docsErr = call.Workspace.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{})
	}
	if canLibs {
		libs, libsErr = call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{})
	}
	if docsErr != nil && libsErr != nil {
		if canDocs {
			out.Reason = unavailableReason(docsErr)
		} else {
			out.Reason = unavailableReason(libsErr)
		}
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
	// Worksuite serves documentlibraries/default virtually when zero DocumentLibrary CRs exist.
	if out.DocumentCount == 0 && canDocs && call.Config != nil {
		lib := "default"
		if len(out.Libraries) > 0 && out.Libraries[0].Name != "" {
			lib = out.Libraries[0].Name
		}
		if mayAccessSubresource(ctx, call, worksuiteLibrariesGVR, "list-documents", "create", lib) == nil {
			var listResp struct {
				Items []struct {
					Name  string `json:"name"`
					Title string `json:"title"`
				} `json:"items"`
			}
			if err := verbcall.Call(ctx, call.Config, worksuiteLibrariesGVR, lib, "list-documents", map[string]any{}, &listResp); err == nil && len(listResp.Items) > 0 {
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
	if err := mayAccess(ctx, call, factoryPipelinesGVR, "list", ""); err != nil {
		out.Reason = "permission not granted in this workspace"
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

	if mayAccess(ctx, call, factoryWorkItemsGVR, "list", "") == nil {
		items, wiErr := call.Workspace.Resource(factoryWorkItemsGVR).List(ctx, metav1.ListOptions{})
		if wiErr == nil {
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
	if err := mayAccess(ctx, call, agentsAgentsGVR, "list", ""); err != nil {
		out.Reason = "permission not granted in this workspace"
		return out
	}
	agentsList, err := call.Workspace.Resource(agentsAgentsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		out.Reason = unavailableReason(err)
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

	if mayAccess(ctx, call, agentsRunsGVR, "list", "") == nil {
		if runsList, rErr := call.Workspace.Resource(agentsRunsGVR).List(ctx, metav1.ListOptions{}); rErr == nil {
			out.RunCount = len(runsList.Items)
		}
	}
	return out
}

func gatherIntegrations(ctx context.Context, call addon.Call) integrationsResponse {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var resp integrationsResponse
	var wg sync.WaitGroup
	wg.Add(5)
	go func() { defer wg.Done(); resp.Edges = probeEdges(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Infrastructure = probeInfrastructure(probeCtx, call) }()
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
	if call.Workspace != nil && mayAccess(ctx, call, worksuiteLibrariesGVR, "list", "") == nil {
		if list, err := call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{}); err == nil && len(list.Items) > 0 {
			sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].GetName() < list.Items[j].GetName() })
			return list.Items[0].GetName()
		}
	}
	// Worksuite serves documentlibraries/default virtually when no CR exists.
	return "default"
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func slugifyIntegrationName(prefix, raw string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-"), "-")
	if len(s) > 32 {
		s = strings.TrimRight(s[:32], "-")
	}
	if s == "" {
		s = "item"
	}
	return fmt.Sprintf("%s-%s-%s", prefix, s, randomHex(3))
}

type publishSLAReportRequest struct {
	Library string `json:"library,omitempty"`
	Title   string `json:"title,omitempty"`
	Days    int    `json:"days,omitempty"`
	Notes   string `json:"notes,omitempty"`
}

type publishSLAReportResult struct {
	Available       bool   `json:"available"`
	Reason          string `json:"reason,omitempty"`
	Document        string `json:"document,omitempty"`
	Title           string `json:"title"`
	Library         string `json:"library"`
	PreviewMarkdown string `json:"previewMarkdown,omitempty"`
	Monitor         string `json:"monitor"`
}

func buildSLAReportMarkdown(mon *uptimev1alpha1.UptimeMonitor, checks []uptime.Check, in publishSLAReportRequest, now time.Time) string {
	days := in.Days
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		days = 365
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		name := mon.Spec.DisplayName
		if name == "" {
			name = mon.Name
		}
		title = fmt.Sprintf("SLA Report (%dd): %s", days, name)
	}

	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	var total, up, degraded, down int
	var latencies []int
	var failures []uptime.Check
	for _, c := range checks {
		if c.CheckedAt.Before(cutoff) {
			continue
		}
		total++
		switch c.Status {
		case uptime.CheckStatusUp:
			up++
		case uptime.CheckStatusDegraded:
			degraded++
		case uptime.CheckStatusDown:
			down++
			if len(failures) < 10 {
				failures = append(failures, c)
			}
		}
		if c.LatencyMs > 0 {
			latencies = append(latencies, c.LatencyMs)
		}
	}

	uptimeStr := mon.Status.Uptime30d
	if uptimeStr == "" {
		uptimeStr = "—"
	}
	if total > 0 {
		uptimeStr = uptime.FormatUptime((float64(up+degraded) / float64(total)) * 100.0)
	}
	p50 := uptime.Percentile(latencies, 50)
	p95 := uptime.Percentile(latencies, 95)
	p99 := uptime.Percentile(latencies, 99)

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> **Monitor:** `%s` · **Type:** `%s` · **Target:** `%s`\n", mon.Name, mon.Spec.CheckType, mon.Spec.Target)
	fmt.Fprintf(&b, "> **Window:** Last %d days (generated %s UTC) · **State:** `%s`\n\n", days, now.UTC().Format(time.RFC3339), mon.Status.State)

	b.WriteString("## Availability & Latency Summary\n\n")
	b.WriteString("| Metric | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Availability (%dd) | %s |\n", days, uptimeStr)
	fmt.Fprintf(&b, "| Total Checks | %d |\n", total)
	fmt.Fprintf(&b, "| Up / Degraded / Down | %d / %d / %d |\n", up, degraded, down)
	fmt.Fprintf(&b, "| P50 Latency | %d ms |\n", p50)
	fmt.Fprintf(&b, "| P95 Latency | %d ms |\n", p95)
	fmt.Fprintf(&b, "| P99 Latency | %d ms |\n", p99)
	if mon.Status.SSLDaysRemaining != nil {
		fmt.Fprintf(&b, "| SSL Days Remaining | %d d |\n", *mon.Status.SSLDaysRemaining)
	}
	b.WriteString("\n")

	if strings.TrimSpace(in.Notes) != "" {
		b.WriteString("## Executive Notes\n\n")
		b.WriteString(strings.TrimSpace(in.Notes))
		b.WriteString("\n\n")
	}

	b.WriteString("## Notable Incidents / Failures\n\n")
	if len(failures) == 0 {
		b.WriteString("_No failed (`down`) checks recorded in this window._\n\n")
	} else {
		for _, f := range failures {
			msg := strings.ReplaceAll(strings.TrimSpace(f.ErrorMessage), "\n", " ")
			if msg == "" {
				msg = "Probe failed"
			}
			fmt.Fprintf(&b, "- **%s** (`%s`, HTTP %d, %d ms): %s\n",
				f.CheckedAt.UTC().Format(time.RFC3339),
				f.Region,
				f.StatusCode,
				f.LatencyMs,
				msg,
			)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Recommended Follow-ups\n\n")
	b.WriteString("- [ ] Review alert policy thresholds and p95 latency budget\n")
	b.WriteString("- [ ] Validate regional probe coverage for customer-critical endpoints\n")
	b.WriteString("- [ ] Track corrective actions as a Draft Factory WorkItem\n\n")
	b.WriteString("---\n_Generated by Railgrid Uptime (zero external SaaS keys)._\n")
	return b.String()
}

func performPublishSLAReport(ctx context.Context, db *database.DB, call addon.Call, monitorName string, in publishSLAReportRequest) (*publishSLAReportResult, error) {
	if strings.TrimSpace(monitorName) == "" {
		return nil, badInputError{"monitor name is required"}
	}
	mon, err := getMonitor(ctx, call, monitorName)
	if err != nil {
		return nil, err
	}
	days := in.Days
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		return nil, badInputError{"days must be between 1 and 365"}
	}
	now := time.Now().UTC()
	var checks []uptime.Check
	if db != nil {
		if rows, cErr := uptime.ListChecksSince(ctx, db.Workspace(call.Cluster), string(mon.UID), now.Add(-time.Duration(days)*24*time.Hour), 2000); cErr == nil {
			checks = rows
		}
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		label := mon.Spec.DisplayName
		if label == "" {
			label = mon.Name
		}
		title = fmt.Sprintf("SLA Report (%dd): %s", days, label)
	}
	library := resolveWorksuiteLibrary(ctx, call, in.Library)
	docName := slugifyIntegrationName("sla", mon.Name)
	markdown := buildSLAReportMarkdown(mon, checks, in, now)

	if err := mayAccess(ctx, call, worksuiteDocumentsGVR, "create", ""); err != nil {
		return &publishSLAReportResult{
			Available:       false,
			Reason:          "permission not granted to create Worksuite documents in this workspace",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Monitor:         mon.Name,
		}, nil
	}
	if err := mayAccessSubresource(ctx, call, worksuiteLibrariesGVR, "create-document", "create", library); err != nil {
		return &publishSLAReportResult{
			Available:       false,
			Reason:          "permission not granted to invoke Worksuite create-document in this workspace",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Monitor:         mon.Name,
		}, nil
	}
	if call.Config == nil {
		return &publishSLAReportResult{
			Available:       false,
			Reason:          "workspace verbcall client is not configured",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Monitor:         mon.Name,
		}, nil
	}

	var out struct {
		Document struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"document"`
	}
	// Worksuite serves documentlibraries/default virtually; call create-document directly without pre-GET.
	err = verbcall.Call(ctx, call.Config, worksuiteLibrariesGVR, library, "create-document", map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}, &out)
	if err != nil {
		if isPlatformUnavailable(err) {
			return &publishSLAReportResult{
				Available:       false,
				Reason:          fmt.Sprintf("Worksuite is unavailable in this workspace: %s", unavailableReason(err)),
				Document:        docName,
				Title:           title,
				Library:         library,
				PreviewMarkdown: markdown,
				Monitor:         mon.Name,
			}, nil
		}
		return nil, err
	}

	finalName := out.Document.Name
	if finalName == "" {
		finalName = docName
	}
	finalTitle := out.Document.Title
	if finalTitle == "" {
		finalTitle = title
	}
	if mon.Annotations == nil {
		mon.Annotations = map[string]string{}
	}
	mon.Annotations[uptime.AnnotationSLADoc] = finalName
	mon.Annotations[uptime.AnnotationSLADocTitle] = finalTitle
	if _, err := updateMonitor(ctx, call, mon); err != nil {
		return nil, err
	}

	return &publishSLAReportResult{
		Available: true,
		Document:  finalName,
		Title:     finalTitle,
		Library:   library,
		Monitor:   mon.Name,
	}, nil
}

type createRemediationWorkItemRequest struct {
	PipelineRef        string   `json:"pipelineRef,omitempty"`
	Title              string   `json:"title,omitempty"`
	Description        string   `json:"description,omitempty"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
	Priority           int      `json:"priority,omitempty"`
}

type createRemediationWorkItemResult struct {
	Available    bool   `json:"available"`
	SchemaLag    bool   `json:"schemaLag,omitempty"`
	Reason       string `json:"reason,omitempty"`
	WorkItem     string `json:"workItem,omitempty"`
	Pipeline     string `json:"pipeline,omitempty"`
	State        string `json:"state"`
	Title        string `json:"title"`
	ManifestYAML string `json:"manifestYAML,omitempty"`
	ManifestJSON string `json:"manifestJSON,omitempty"`
	Monitor      string `json:"monitor"`
}

func buildDraftWorkItemManifest(wiName, pipelineRef, title, description, monitorName string, criteria []string, priority int) (map[string]any, string, string) {
	spec := map[string]any{
		"pipelineRef": pipelineRef,
		"title":       title,
		"description": description,
		// SAFETY: Always strictly force Draft state — NEVER Active.
		"state":    "Draft",
		"priority": int64(priority),
		"source": map[string]any{
			"kind":     "uptime",
			"issueKey": monitorName,
		},
	}
	if len(criteria) > 0 {
		items := make([]any, 0, len(criteria))
		for _, c := range criteria {
			if c = strings.TrimSpace(c); c != "" {
				items = append(items, c)
			}
		}
		if len(items) > 0 {
			spec["acceptanceCriteria"] = items
		}
	}
	obj := map[string]any{
		"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
		"kind":       "WorkItem",
		"metadata": map[string]any{
			"name": wiName,
			"annotations": map[string]any{
				"uptime.samples.railgrid.ai/monitor": monitorName,
			},
		},
		"spec": spec,
	}
	jsonBytes, _ := json.MarshalIndent(obj, "", "  ")

	var yamlB strings.Builder
	yamlB.WriteString("apiVersion: factory.providers.railgrid.ai/v1alpha1\n")
	yamlB.WriteString("kind: WorkItem\n")
	yamlB.WriteString("metadata:\n")
	fmt.Fprintf(&yamlB, "  name: %s\n", wiName)
	yamlB.WriteString("  annotations:\n")
	fmt.Fprintf(&yamlB, "    uptime.samples.railgrid.ai/monitor: %q\n", monitorName)
	yamlB.WriteString("spec:\n")
	fmt.Fprintf(&yamlB, "  pipelineRef: %q\n", pipelineRef)
	fmt.Fprintf(&yamlB, "  title: %q\n", title)
	yamlB.WriteString("  state: \"Draft\"\n")
	fmt.Fprintf(&yamlB, "  priority: %d\n", priority)
	yamlB.WriteString("  description: |\n")
	for _, line := range strings.Split(description, "\n") {
		fmt.Fprintf(&yamlB, "    %s\n", line)
	}
	if len(criteria) > 0 {
		yamlB.WriteString("  acceptanceCriteria:\n")
		for _, c := range criteria {
			if c = strings.TrimSpace(c); c != "" {
				fmt.Fprintf(&yamlB, "    - %q\n", c)
			}
		}
	}
	yamlB.WriteString("  source:\n")
	yamlB.WriteString("    kind: \"uptime\"\n")
	fmt.Fprintf(&yamlB, "    issueKey: %q\n", monitorName)
	return obj, yamlB.String(), string(jsonBytes)
}

func performCreateRemediationWorkItem(ctx context.Context, db *database.DB, call addon.Call, monitorName string, in createRemediationWorkItemRequest) (*createRemediationWorkItemResult, error) {
	if strings.TrimSpace(monitorName) == "" {
		return nil, badInputError{"monitor name is required"}
	}
	mon, err := getMonitor(ctx, call, monitorName)
	if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		label := mon.Spec.DisplayName
		if label == "" {
			label = mon.Name
		}
		title = fmt.Sprintf("[Reliability] Remediate %s (%s)", label, mon.Status.State)
	}
	if len(title) > 200 {
		title = title[:197] + "..."
	}

	var descB strings.Builder
	fmt.Fprintf(&descB, "## Reliability Remediation for UptimeMonitor `%s`\n\n", mon.Name)
	fmt.Fprintf(&descB, "- **Target:** `%s` (`%s`)\n", mon.Spec.Target, mon.Spec.CheckType)
	fmt.Fprintf(&descB, "- **State:** `%s` · **30d Uptime:** `%s` · **p95:** `%d ms`\n", mon.Status.State, mon.Status.Uptime30d, mon.Status.P95LatencyMs)
	if mon.Status.SSLDaysRemaining != nil {
		fmt.Fprintf(&descB, "- **SSL Days Remaining:** `%d d`\n", *mon.Status.SSLDaysRemaining)
	}
	if strings.TrimSpace(in.Description) != "" {
		descB.WriteString("\n### Scope\n\n")
		descB.WriteString(strings.TrimSpace(in.Description))
		descB.WriteString("\n")
	}
	if db != nil {
		if checks, cErr := uptime.ListChecks(ctx, db.Workspace(call.Cluster), uptime.CheckFilter{MonitorUID: string(mon.UID), Limit: 5}); cErr == nil && len(checks) > 0 {
			descB.WriteString("\n### Recent Checks\n\n")
			for _, c := range checks {
				msg := strings.ReplaceAll(strings.TrimSpace(c.ErrorMessage), "\n", " ")
				if msg == "" {
					msg = fmt.Sprintf("HTTP %d", c.StatusCode)
				}
				fmt.Fprintf(&descB, "- **%s** (`%s`, %d ms): %s\n", c.CheckedAt.UTC().Format(time.RFC3339), c.Status, c.LatencyMs, msg)
			}
		}
	}

	pipelineRef := strings.TrimSpace(in.PipelineRef)
	if pipelineRef == "" && call.Workspace != nil {
		if err := mayAccess(ctx, call, factoryPipelinesGVR, "list", ""); err != nil {
			wiName := slugifyIntegrationName("up-wi", mon.Name)
			_, yamlStr, jsonStr := buildDraftWorkItemManifest(wiName, "default-pipeline", title, descB.String(), mon.Name, in.AcceptanceCriteria, in.Priority)
			return &createRemediationWorkItemResult{
				Available:    false,
				Reason:       "permission not granted to list Factory pipelines in this workspace",
				Pipeline:     "default-pipeline",
				State:        "Draft",
				Title:        title,
				ManifestYAML: yamlStr,
				ManifestJSON: jsonStr,
				Monitor:      mon.Name,
			}, nil
		}
		pipes, listErr := call.Workspace.Resource(factoryPipelinesGVR).List(ctx, metav1.ListOptions{})
		if listErr != nil {
			if isPlatformUnavailable(listErr) {
				wiName := slugifyIntegrationName("up-wi", mon.Name)
				_, yamlStr, jsonStr := buildDraftWorkItemManifest(wiName, "default-pipeline", title, descB.String(), mon.Name, in.AcceptanceCriteria, in.Priority)
				return &createRemediationWorkItemResult{
					Available:    false,
					Reason:       fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(listErr)),
					Pipeline:     "default-pipeline",
					State:        "Draft",
					Title:        title,
					ManifestYAML: yamlStr,
					ManifestJSON: jsonStr,
					Monitor:      mon.Name,
				}, nil
			}
			return nil, listErr
		}
		if len(pipes.Items) > 0 {
			sort.Slice(pipes.Items, func(i, j int) bool { return pipes.Items[i].GetName() < pipes.Items[j].GetName() })
			pipelineRef = pipes.Items[0].GetName()
		}
	}
	if pipelineRef == "" {
		wiName := slugifyIntegrationName("up-wi", mon.Name)
		_, yamlStr, jsonStr := buildDraftWorkItemManifest(wiName, "default-pipeline", title, descB.String(), mon.Name, in.AcceptanceCriteria, in.Priority)
		return &createRemediationWorkItemResult{
			Available:    false,
			Reason:       "no Factory Pipeline exists in this workspace",
			State:        "Draft",
			Title:        title,
			ManifestYAML: yamlStr,
			ManifestJSON: jsonStr,
			Monitor:      mon.Name,
		}, nil
	}

	wiName := slugifyIntegrationName("up-wi", mon.Name)
	obj, yamlStr, jsonStr := buildDraftWorkItemManifest(wiName, pipelineRef, title, descB.String(), mon.Name, in.AcceptanceCriteria, in.Priority)

	if err := mayAccess(ctx, call, factoryWorkItemsGVR, "create", ""); err != nil {
		return &createRemediationWorkItemResult{
			Available:    false,
			Reason:       "permission not granted to create Factory WorkItems in this workspace",
			Pipeline:     pipelineRef,
			State:        "Draft",
			Title:        title,
			ManifestYAML: yamlStr,
			ManifestJSON: jsonStr,
			Monitor:      mon.Name,
		}, nil
	}
	if call.Workspace == nil {
		return &createRemediationWorkItemResult{
			Available:    false,
			Reason:       "workspace client unavailable",
			Pipeline:     pipelineRef,
			State:        "Draft",
			Title:        title,
			ManifestYAML: yamlStr,
			ManifestJSON: jsonStr,
			Monitor:      mon.Name,
		}, nil
	}

	created, err := call.Workspace.Resource(factoryWorkItemsGVR).Create(ctx, &unstructured.Unstructured{Object: obj}, metav1.CreateOptions{})
	if err != nil {
		if isPlatformUnavailable(err) {
			return &createRemediationWorkItemResult{
				Available:    false,
				Reason:       fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(err)),
				Pipeline:     pipelineRef,
				State:        "Draft",
				Title:        title,
				ManifestYAML: yamlStr,
				ManifestJSON: jsonStr,
				Monitor:      mon.Name,
			}, nil
		}
		lower := strings.ToLower(err.Error())
		if (apierrors.IsInvalid(err) || apierrors.IsBadRequest(err)) &&
			(strings.Contains(lower, "draft") || strings.Contains(lower, "spec.state") || strings.Contains(lower, "supported values")) {
			return &createRemediationWorkItemResult{
				Available:    false,
				SchemaLag:    true,
				Reason:       fmt.Sprintf("Factory WorkItem CRD rejected state \"Draft\" (uptime never auto-creates Active WorkItems): %v", err),
				Pipeline:     pipelineRef,
				State:        "Draft",
				Title:        title,
				ManifestYAML: yamlStr,
				ManifestJSON: jsonStr,
				Monitor:      mon.Name,
			}, nil
		}
		return nil, err
	}

	if mon.Annotations == nil {
		mon.Annotations = map[string]string{}
	}
	mon.Annotations[uptime.AnnotationFactoryWorkItem] = created.GetName()
	mon.Annotations[uptime.AnnotationFactoryPipeline] = pipelineRef
	if _, err := updateMonitor(ctx, call, mon); err != nil {
		return nil, err
	}

	return &createRemediationWorkItemResult{
		Available: true,
		WorkItem:  created.GetName(),
		Pipeline:  pipelineRef,
		State:     "Draft",
		Title:     title,
		Monitor:   mon.Name,
	}, nil
}
