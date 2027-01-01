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
	"sort"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/statuspage/statuspage"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const maxIntegrationItems = 50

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

type edgeNodeSummary struct {
	Name              string `json:"name"`
	Kind              string `json:"kind"` // "kubernetescluster" | "linuxserver"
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
	clusters, cErr := call.Workspace.Resource(edgesClustersGVR).List(ctx, metav1.ListOptions{})
	servers, sErr := call.Workspace.Resource(edgesServersGVR).List(ctx, metav1.ListOptions{})
	if cErr != nil && sErr != nil {
		out.Reason = unavailableReason(cErr)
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
	// Worksuite serves documentlibraries/default virtually when zero DocumentLibrary CRs exist.
	if out.DocumentCount == 0 && call.Config != nil {
		lib := "default"
		if len(out.Libraries) > 0 && out.Libraries[0].Name != "" {
			lib = out.Libraries[0].Name
		}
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

	if runsList, rErr := call.Workspace.Resource(agentsRunsGVR).List(ctx, metav1.ListOptions{}); rErr == nil {
		out.RunCount = len(runsList.Items)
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
	if call.Workspace != nil {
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

type publishPostmortemRequest struct {
	Library     string `json:"library,omitempty"`
	Title       string `json:"title,omitempty"`
	RootCause   string `json:"rootCause,omitempty"`
	Mitigation  string `json:"mitigation,omitempty"`
	ActionItems string `json:"actionItems,omitempty"`
}

type publishPostmortemResult struct {
	Available       bool   `json:"available"`
	Reason          string `json:"reason,omitempty"`
	Document        string `json:"document,omitempty"`
	Title           string `json:"title"`
	Library         string `json:"library"`
	PreviewMarkdown string `json:"previewMarkdown,omitempty"`
	Incident        string `json:"incident"`
}

func buildPostmortemMarkdown(inc *statusv1alpha1.StatusIncident, updates []statuspage.IncidentUpdate, in publishPostmortemRequest) string {
	var b strings.Builder
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Postmortem: %s", inc.Spec.Title)
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> **Incident:** `%s` · **Impact:** `%s` · **Status:** `%s`\n",
		inc.Name,
		statuspage.EffectiveIncidentImpact(inc.Spec.Impact),
		statuspage.EffectiveIncidentStatus(inc.Spec.Status),
	)
	started := ""
	if inc.Spec.StartedAt != nil && !inc.Spec.StartedAt.IsZero() {
		started = inc.Spec.StartedAt.UTC().Format(time.RFC3339)
	} else if !inc.CreationTimestamp.IsZero() {
		started = inc.CreationTimestamp.UTC().Format(time.RFC3339)
	}
	resolved := "Ongoing"
	if inc.Spec.ResolvedAt != nil && !inc.Spec.ResolvedAt.IsZero() {
		resolved = inc.Spec.ResolvedAt.UTC().Format(time.RFC3339)
	}
	fmt.Fprintf(&b, "> **Started:** %s · **Resolved:** %s · **Duration:** %d min\n\n", started, resolved, inc.Status.DurationMinutes)
	if len(inc.Spec.AffectedComponents) > 0 {
		fmt.Fprintf(&b, "**Affected Components:** %s\n\n", strings.Join(inc.Spec.AffectedComponents, ", "))
	}

	b.WriteString("## Executive Summary\n\n")
	if strings.TrimSpace(inc.Spec.PostmortemSummary) != "" {
		b.WriteString(strings.TrimSpace(inc.Spec.PostmortemSummary))
		b.WriteString("\n\n")
	} else {
		fmt.Fprintf(&b, "This blameless postmortem documents the customer impact, timeline, root cause, and preventive actions for **%s**.\n\n", inc.Spec.Title)
	}

	b.WriteString("## Root Cause\n\n")
	if strings.TrimSpace(in.RootCause) != "" {
		b.WriteString(strings.TrimSpace(in.RootCause))
		b.WriteString("\n\n")
	} else {
		b.WriteString("_Summarize the triggering condition and contributing factors._\n\n")
	}

	b.WriteString("## Mitigation & Resolution\n\n")
	if strings.TrimSpace(in.Mitigation) != "" {
		b.WriteString(strings.TrimSpace(in.Mitigation))
		b.WriteString("\n\n")
	} else {
		b.WriteString("_Describe how service stability was restored._\n\n")
	}

	b.WriteString("## Chronological Timeline (UTC)\n\n")
	if len(updates) > 0 {
		for _, u := range updates {
			fmt.Fprintf(&b, "- **%s** — `%s` (%s): %s\n",
				u.CreatedAt.UTC().Format(time.RFC3339),
				u.Status,
				u.Author,
				strings.ReplaceAll(strings.TrimSpace(u.Message), "\n", " "),
			)
		}
		b.WriteString("\n")
	} else {
		b.WriteString("- _No timeline entries recorded yet._\n\n")
	}

	b.WriteString("## Preventive Action Items\n\n")
	if strings.TrimSpace(in.ActionItems) != "" {
		for _, line := range strings.Split(strings.TrimSpace(in.ActionItems), "\n") {
			line = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "- [ ]"), "-"))
			if line != "" {
				fmt.Fprintf(&b, "- [ ] %s\n", line)
			}
		}
		b.WriteString("\n")
	} else {
		b.WriteString("- [ ] Add regression test or synthetic canary covering the failure mode\n")
		b.WriteString("- [ ] Update alert thresholds and mitigation runbook\n")
		b.WriteString("- [ ] Promote follow-up remediation as a Draft Factory WorkItem\n\n")
	}

	b.WriteString("---\n_Generated by Railgrid Statuspage (blameless postmortem template)._\n")
	return b.String()
}

func performPublishPostmortem(ctx context.Context, db *database.DB, call addon.Call, incidentName string, in publishPostmortemRequest) (*publishPostmortemResult, error) {
	if strings.TrimSpace(incidentName) == "" {
		return nil, badInputError{"incident name is required"}
	}
	inc, err := getIncident(ctx, call, incidentName)
	if err != nil {
		return nil, err
	}
	var updates []statuspage.IncidentUpdate
	if db != nil {
		if rows, uErr := statuspage.ListUpdates(ctx, db.Workspace(call.Cluster), string(inc.UID), inc.Name); uErr == nil {
			updates = rows
		}
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Postmortem: %s", inc.Spec.Title)
	}
	library := resolveWorksuiteLibrary(ctx, call, in.Library)
	docName := slugifyIntegrationName("pm", inc.Name)
	markdown := buildPostmortemMarkdown(inc, updates, in)

	if call.Config == nil {
		return &publishPostmortemResult{
			Available:       false,
			Reason:          "workspace verbcall client is not configured",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Incident:        inc.Name,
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
			return &publishPostmortemResult{
				Available:       false,
				Reason:          fmt.Sprintf("Worksuite is unavailable in this workspace: %s", unavailableReason(err)),
				Document:        docName,
				Title:           title,
				Library:         library,
				PreviewMarkdown: markdown,
				Incident:        inc.Name,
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

	if inc.Annotations == nil {
		inc.Annotations = map[string]string{}
	}
	inc.Annotations[statuspage.AnnotationPostmortemDoc] = finalName
	inc.Annotations[statuspage.AnnotationPostmortemTitle] = finalTitle
	if strings.TrimSpace(inc.Spec.PostmortemSummary) == "" && strings.TrimSpace(in.RootCause) != "" {
		inc.Spec.PostmortemSummary = strings.TrimSpace(in.RootCause)
	}
	if err := updateObject(ctx, call, statusIncidentsGVR, inc); err != nil {
		return nil, err
	}

	return &publishPostmortemResult{
		Available: true,
		Document:  finalName,
		Title:     finalTitle,
		Library:   library,
		Incident:  inc.Name,
	}, nil
}

type createFollowupWorkItemRequest struct {
	PipelineRef        string   `json:"pipelineRef,omitempty"`
	Title              string   `json:"title,omitempty"`
	Description        string   `json:"description,omitempty"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
	Priority           int      `json:"priority,omitempty"`
}

type createFollowupWorkItemResult struct {
	Available    bool   `json:"available"`
	SchemaLag    bool   `json:"schemaLag,omitempty"`
	Reason       string `json:"reason,omitempty"`
	WorkItem     string `json:"workItem,omitempty"`
	Pipeline     string `json:"pipeline,omitempty"`
	State        string `json:"state"`
	Title        string `json:"title"`
	ManifestYAML string `json:"manifestYAML,omitempty"`
	ManifestJSON string `json:"manifestJSON,omitempty"`
	Incident     string `json:"incident"`
}

func buildDraftWorkItemManifest(wiName, pipelineRef, title, description, incidentName string, criteria []string, priority int) (map[string]any, string, string) {
	spec := map[string]any{
		"pipelineRef": pipelineRef,
		"title":       title,
		"description": description,
		// SAFETY: Always strictly force Draft state — NEVER Active.
		"state":    "Draft",
		"priority": int64(priority),
		"source": map[string]any{
			"kind":     "statuspage",
			"issueKey": incidentName,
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
				"statuspage.samples.railgrid.ai/incident": incidentName,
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
	fmt.Fprintf(&yamlB, "    statuspage.samples.railgrid.ai/incident: %q\n", incidentName)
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
	yamlB.WriteString("    kind: \"statuspage\"\n")
	fmt.Fprintf(&yamlB, "    issueKey: %q\n", incidentName)
	return obj, yamlB.String(), string(jsonBytes)
}

func performCreateFollowupWorkItem(ctx context.Context, db *database.DB, call addon.Call, incidentName string, in createFollowupWorkItemRequest) (*createFollowupWorkItemResult, error) {
	if strings.TrimSpace(incidentName) == "" {
		return nil, badInputError{"incident name is required"}
	}
	inc, err := getIncident(ctx, call, incidentName)
	if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("[Remediation] %s", inc.Spec.Title)
	}
	if len(title) > 200 {
		title = title[:197] + "..."
	}

	var descB strings.Builder
	fmt.Fprintf(&descB, "## Remediation for Statuspage Incident `%s`\n\n", inc.Name)
	fmt.Fprintf(&descB, "- **Impact:** `%s`\n", statuspage.EffectiveIncidentImpact(inc.Spec.Impact))
	fmt.Fprintf(&descB, "- **Status:** `%s`\n", statuspage.EffectiveIncidentStatus(inc.Spec.Status))
	if len(inc.Spec.AffectedComponents) > 0 {
		fmt.Fprintf(&descB, "- **Affected Components:** %s\n", strings.Join(inc.Spec.AffectedComponents, ", "))
	}
	if strings.TrimSpace(in.Description) != "" {
		descB.WriteString("\n### Scope\n\n")
		descB.WriteString(strings.TrimSpace(in.Description))
		descB.WriteString("\n")
	} else if strings.TrimSpace(inc.Spec.PostmortemSummary) != "" {
		descB.WriteString("\n### Postmortem Context\n\n")
		descB.WriteString(strings.TrimSpace(inc.Spec.PostmortemSummary))
		descB.WriteString("\n")
	}
	if db != nil {
		if updates, uErr := statuspage.ListUpdates(ctx, db.Workspace(call.Cluster), string(inc.UID), inc.Name); uErr == nil && len(updates) > 0 {
			descB.WriteString("\n### Recent Timeline\n\n")
			start := 0
			if len(updates) > 6 {
				start = len(updates) - 6
			}
			for _, u := range updates[start:] {
				fmt.Fprintf(&descB, "- **%s** (`%s`): %s\n", u.CreatedAt.UTC().Format(time.RFC3339), u.Status, strings.ReplaceAll(strings.TrimSpace(u.Message), "\n", " "))
			}
		}
	}

	pipelineRef := strings.TrimSpace(in.PipelineRef)
	if pipelineRef == "" && call.Workspace != nil {
		pipes, listErr := call.Workspace.Resource(factoryPipelinesGVR).List(ctx, metav1.ListOptions{})
		if listErr != nil {
			if isPlatformUnavailable(listErr) {
				wiName := slugifyIntegrationName("sp-wi", inc.Name)
				_, yamlStr, jsonStr := buildDraftWorkItemManifest(wiName, "default-pipeline", title, descB.String(), inc.Name, in.AcceptanceCriteria, in.Priority)
				return &createFollowupWorkItemResult{
					Available:    false,
					Reason:       fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(listErr)),
					Pipeline:     "default-pipeline",
					State:        "Draft",
					Title:        title,
					ManifestYAML: yamlStr,
					ManifestJSON: jsonStr,
					Incident:     inc.Name,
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
		wiName := slugifyIntegrationName("sp-wi", inc.Name)
		_, yamlStr, jsonStr := buildDraftWorkItemManifest(wiName, "default-pipeline", title, descB.String(), inc.Name, in.AcceptanceCriteria, in.Priority)
		return &createFollowupWorkItemResult{
			Available:    false,
			Reason:       "no Factory Pipeline exists in this workspace",
			State:        "Draft",
			Title:        title,
			ManifestYAML: yamlStr,
			ManifestJSON: jsonStr,
			Incident:     inc.Name,
		}, nil
	}

	wiName := slugifyIntegrationName("sp-wi", inc.Name)
	obj, yamlStr, jsonStr := buildDraftWorkItemManifest(wiName, pipelineRef, title, descB.String(), inc.Name, in.AcceptanceCriteria, in.Priority)

	if call.Workspace == nil {
		return &createFollowupWorkItemResult{
			Available:    false,
			Reason:       "workspace client unavailable",
			Pipeline:     pipelineRef,
			State:        "Draft",
			Title:        title,
			ManifestYAML: yamlStr,
			ManifestJSON: jsonStr,
			Incident:     inc.Name,
		}, nil
	}

	created, err := call.Workspace.Resource(factoryWorkItemsGVR).Create(ctx, &unstructured.Unstructured{Object: obj}, metav1.CreateOptions{})
	if err != nil {
		if isPlatformUnavailable(err) {
			return &createFollowupWorkItemResult{
				Available:    false,
				Reason:       fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(err)),
				Pipeline:     pipelineRef,
				State:        "Draft",
				Title:        title,
				ManifestYAML: yamlStr,
				ManifestJSON: jsonStr,
				Incident:     inc.Name,
			}, nil
		}
		lower := strings.ToLower(err.Error())
		if (apierrors.IsInvalid(err) || apierrors.IsBadRequest(err)) &&
			(strings.Contains(lower, "draft") || strings.Contains(lower, "spec.state") || strings.Contains(lower, "supported values")) {
			return &createFollowupWorkItemResult{
				Available:    false,
				SchemaLag:    true,
				Reason:       fmt.Sprintf("Factory WorkItem CRD rejected state \"Draft\" (statuspage never auto-creates Active WorkItems): %v", err),
				Pipeline:     pipelineRef,
				State:        "Draft",
				Title:        title,
				ManifestYAML: yamlStr,
				ManifestJSON: jsonStr,
				Incident:     inc.Name,
			}, nil
		}
		return nil, err
	}

	if inc.Annotations == nil {
		inc.Annotations = map[string]string{}
	}
	inc.Annotations[statuspage.AnnotationFactoryWorkItem] = created.GetName()
	inc.Annotations[statuspage.AnnotationFactoryPipeline] = pipelineRef
	if err := updateObject(ctx, call, statusIncidentsGVR, inc); err != nil {
		return nil, err
	}

	return &createFollowupWorkItemResult{
		Available: true,
		WorkItem:  created.GetName(),
		Pipeline:  pipelineRef,
		State:     "Draft",
		Title:     title,
		Incident:  inc.Name,
	}, nil
}
