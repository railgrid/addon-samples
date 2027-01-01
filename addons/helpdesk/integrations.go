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

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"

	"github.com/railgrid/addon-samples/addons/helpdesk/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/helpdesk/helpdesk"
)

const maxIntegrationItems = 50

var (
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
	plannerBoardsGVR = schema.GroupVersionResource{
		Group:    "planner.providers.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "boards",
	}
	plannerIssuesGVR = schema.GroupVersionResource{
		Group:    "planner.providers.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "issues",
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
	codeRepositoriesGVR = schema.GroupVersionResource{
		Group:    "code.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "repositories",
	}
	codePullRequestsGVR = schema.GroupVersionResource{
		Group:    "code.railgrid.ai",
		Version:  "v1alpha1",
		Resource: "pullrequests",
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
		msg := err.Error()
		if len(msg) > 180 {
			msg = msg[:180] + "…"
		}
		return msg
	}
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

type plannerBoardSummary struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Ready       bool   `json:"ready"`
}

type plannerIssueSummary struct {
	Name           string `json:"name"`
	Board          string `json:"board,omitempty"`
	Key            string `json:"key,omitempty"`
	Title          string `json:"title,omitempty"`
	StatusCategory string `json:"statusCategory,omitempty"`
	URL            string `json:"url,omitempty"`
}

type plannerIntegrationStatus struct {
	Available  bool                  `json:"available"`
	Reason     string                `json:"reason,omitempty"`
	BoardCount int                   `json:"boardCount"`
	IssueCount int                   `json:"issueCount"`
	Boards     []plannerBoardSummary `json:"boards"`
	Issues     []plannerIssueSummary `json:"issues"`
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
	Factory   factoryIntegrationStatus   `json:"factory"`
	Planner   plannerIntegrationStatus   `json:"planner"`
	Worksuite worksuiteIntegrationStatus `json:"worksuite"`
	Code      codeIntegrationStatus      `json:"code"`
	Agents    agentsIntegrationStatus    `json:"agents"`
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

func probePlanner(ctx context.Context, call addon.Call) plannerIntegrationStatus {
	out := plannerIntegrationStatus{
		Boards: []plannerBoardSummary{},
		Issues: []plannerIssueSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	boards, boardsErr := call.Workspace.Resource(plannerBoardsGVR).List(ctx, metav1.ListOptions{})
	issues, issuesErr := call.Workspace.Resource(plannerIssuesGVR).List(ctx, metav1.ListOptions{})
	if boardsErr != nil && issuesErr != nil {
		out.Reason = unavailableReason(boardsErr)
		return out
	}
	out.Available = true
	if boardsErr == nil {
		out.BoardCount = len(boards.Items)
		for i := range boards.Items {
			if len(out.Boards) >= maxIntegrationItems {
				break
			}
			b := &boards.Items[i]
			display := nestedString(b, "spec", "displayName")
			if display == "" {
				display = nestedString(b, "spec", "projectKey")
			}
			out.Boards = append(out.Boards, plannerBoardSummary{
				Name:        b.GetName(),
				DisplayName: display,
				Ready:       nestedBool(b, "status", "ready"),
			})
		}
		sort.Slice(out.Boards, func(i, j int) bool { return out.Boards[i].Name < out.Boards[j].Name })
	}
	if issuesErr == nil {
		out.IssueCount = len(issues.Items)
		for i := range issues.Items {
			if len(out.Issues) >= maxIntegrationItems {
				break
			}
			iss := &issues.Items[i]
			out.Issues = append(out.Issues, plannerIssueSummary{
				Name:           iss.GetName(),
				Board:          nestedString(iss, "spec", "board"),
				Key:            nestedString(iss, "spec", "source", "key"),
				Title:          nestedString(iss, "spec", "title"),
				StatusCategory: nestedString(iss, "spec", "statusCategory"),
				URL:            nestedString(iss, "spec", "source", "url"),
			})
		}
		sort.Slice(out.Issues, func(i, j int) bool { return out.Issues[i].Name < out.Issues[j].Name })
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
	wg.Add(5)
	go func() { defer wg.Done(); resp.Factory = probeFactory(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Planner = probePlanner(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Worksuite = probeWorksuite(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Code = probeCode(probeCtx, call) }()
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

func slugifyResourceName(prefix, raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonAlnumDash.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 32 {
		s = strings.TrimRight(s[:32], "-")
	}
	if s == "" {
		s = "item"
	}
	if prefix != "" {
		return fmt.Sprintf("%s-%s-%s", prefix, s, randomHex(3))
	}
	return fmt.Sprintf("%s-%s", s, randomHex(3))
}

func recordInternalAuditNote(ctx context.Context, db *database.DB, call addon.Call, ticket *v1alpha1.Ticket, body string) {
	if db == nil || ticket == nil || strings.TrimSpace(body) == "" {
		return
	}
	msgID, err := helpdesk.NewMessageID()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	ws := db.Workspace(call.Cluster)
	if err := helpdesk.InsertMessage(ctx, ws, helpdesk.Message{
		Workspace:  call.Cluster,
		TicketUID:  string(ticket.UID),
		TicketName: ticket.Name,
		ID:         msgID,
		Author:     callerName(call),
		Visibility: helpdesk.VisibilityInternal,
		Body:       body,
		CreatedAt:  now,
	}); err != nil {
		return
	}
	_, _ = updateTicketStatus(ctx, call, ticket.Name, func(t *v1alpha1.Ticket) bool {
		t.Status.MessageCount++
		ts := metav1.NewTime(now)
		t.Status.LastMessageAt = &ts
		return true
	})
}

type escalateFactoryRequest struct {
	PipelineRef        string   `json:"pipelineRef"`
	Title              string   `json:"title,omitempty"`
	ReproductionSteps  string   `json:"reproductionSteps,omitempty"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
	Priority           int      `json:"priority,omitempty"`
}

type escalateFactoryResult struct {
	WorkItem string             `json:"workItem"`
	Pipeline string             `json:"pipeline"`
	State    string             `json:"state"`
	Title    string             `json:"title"`
	Ticket   helpdesk.InboxItem `json:"ticket"`
}

func buildFactoryWorkItemDescription(ticket *v1alpha1.Ticket, msgs []helpdesk.Message, repro string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Escalated from Helpdesk Ticket `%s`\n\n", ticket.Name)
	fmt.Fprintf(&b, "- **Requester:** %s", ticket.Spec.RequesterEmail)
	if ticket.Spec.RequesterName != "" {
		fmt.Fprintf(&b, " (%s)", ticket.Spec.RequesterName)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "- **Queue:** `%s`\n", ticket.Spec.QueueRef)
	fmt.Fprintf(&b, "- **Priority:** `%s`\n", helpdesk.NormalizedPriority(ticket.Spec.Priority))
	fmt.Fprintf(&b, "- **Status:** `%s`\n", helpdesk.NormalizedStatus(ticket.Spec.Status))
	if len(ticket.Spec.Tags) > 0 {
		fmt.Fprintf(&b, "- **Tags:** %s\n", strings.Join(ticket.Spec.Tags, ", "))
	}
	if ticket.Spec.Description != "" {
		b.WriteString("\n### Customer Description\n\n")
		b.WriteString(ticket.Spec.Description)
		b.WriteString("\n")
	}
	if strings.TrimSpace(repro) != "" {
		b.WriteString("\n### Reproduction Steps\n\n")
		b.WriteString(strings.TrimSpace(repro))
		b.WriteString("\n")
	}
	if len(msgs) > 0 {
		b.WriteString("\n### Thread Context\n\n")
		limit := len(msgs)
		if limit > 8 {
			msgs = msgs[len(msgs)-8:]
		}
		for _, m := range msgs {
			label := "Public"
			if m.Visibility == helpdesk.VisibilityInternal {
				label = "Internal"
			}
			fmt.Fprintf(&b, "- **[%s · %s]** %s\n", label, m.Author, strings.ReplaceAll(strings.TrimSpace(m.Body), "\n", " "))
		}
	}
	return b.String()
}

func performEscalateFactory(ctx context.Context, db *database.DB, call addon.Call, ticketName string, in escalateFactoryRequest) (*escalateFactoryResult, error) {
	if ticketName == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingTicketName", Message: "ticket name is required"}
	}
	ticket, err := getTypedTicket(ctx, call, ticketName)
	if err != nil {
		return nil, err
	}

	pipelineRef := strings.TrimSpace(in.PipelineRef)
	if pipelineRef == "" {
		pipes, listErr := call.Workspace.Resource(factoryPipelinesGVR).List(ctx, metav1.ListOptions{})
		if listErr != nil {
			if isPlatformUnavailable(listErr) {
				return nil, &callError{
					Status:  http.StatusServiceUnavailable,
					Code:    "FactoryUnavailable",
					Message: fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(listErr)),
				}
			}
			return nil, listErr
		}
		if len(pipes.Items) == 0 {
			return nil, &callError{
				Status:  http.StatusUnprocessableEntity,
				Code:    "NoPipelineAvailable",
				Message: "no Factory Pipeline exists in this workspace",
			}
		}
		sort.Slice(pipes.Items, func(i, j int) bool { return pipes.Items[i].GetName() < pipes.Items[j].GetName() })
		pipelineRef = pipes.Items[0].GetName()
	}

	var msgs []helpdesk.Message
	if db != nil {
		if m, mErr := helpdesk.ListMessages(ctx, db.Workspace(call.Cluster), string(ticket.UID), ticket.Name); mErr == nil {
			msgs = m
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("[%s] %s", ticket.Name, ticket.Spec.Subject)
	}
	if len(title) > 200 {
		title = title[:197] + "..."
	}

	wiName := slugifyResourceName("hd-wi", ticket.Name)
	spec := map[string]any{
		"pipelineRef": pipelineRef,
		"title":       title,
		"description": buildFactoryWorkItemDescription(ticket, msgs, in.ReproductionSteps),
		// SAFETY: Always create escalated WorkItems in Draft state — NEVER Active.
		"state":    "Draft",
		"priority": int64(in.Priority),
		"source": map[string]any{
			"kind":     "helpdesk",
			"issueKey": ticket.Name,
		},
	}
	if len(in.AcceptanceCriteria) > 0 {
		criteria := make([]any, 0, len(in.AcceptanceCriteria))
		for _, c := range in.AcceptanceCriteria {
			if c = strings.TrimSpace(c); c != "" {
				criteria = append(criteria, c)
			}
		}
		if len(criteria) > 0 {
			spec["acceptanceCriteria"] = criteria
		}
	}

	wi := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "factory.providers.railgrid.ai/v1alpha1",
			"kind":       "WorkItem",
			"metadata": map[string]any{
				"name": wiName,
				"annotations": map[string]any{
					"helpdesk.samples.railgrid.ai/ticket": ticket.Name,
				},
			},
			"spec": spec,
		},
	}

	created, err := call.Workspace.Resource(factoryWorkItemsGVR).Create(ctx, wi, metav1.CreateOptions{})
	if err != nil {
		if isPlatformUnavailable(err) {
			return nil, &callError{
				Status:  http.StatusServiceUnavailable,
				Code:    "FactoryUnavailable",
				Message: fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(err)),
			}
		}
		lower := strings.ToLower(err.Error())
		if (apierrors.IsInvalid(err) || apierrors.IsBadRequest(err)) &&
			(strings.Contains(lower, "draft") || strings.Contains(lower, "spec.state") || strings.Contains(lower, "supported values")) {
			return nil, &callError{
				Status: http.StatusBadRequest,
				Code:   "FactoryDraftSchemaUnsupported",
				Message: fmt.Sprintf(
					"Factory WorkItem CRD in this workspace rejected state \"Draft\" (upgrade the Factory CRD to accept Draft; helpdesk never auto-creates Active WorkItems): %v",
					err,
				),
			}
		}
		return nil, err
	}

	updated, err := updateTicketSpec(ctx, call, ticketName, func(t *v1alpha1.Ticket) error {
		if t.Annotations == nil {
			t.Annotations = map[string]string{}
		}
		t.Annotations[helpdesk.AnnotationFactoryWorkItem] = created.GetName()
		t.Annotations[helpdesk.AnnotationFactoryPipeline] = pipelineRef
		t.Spec.Tags = helpdesk.MergeTags(t.Spec.Tags, []string{"escalated", "factory-draft"})
		return nil
	})
	if err != nil {
		return nil, err
	}

	recordInternalAuditNote(ctx, db, call, updated, fmt.Sprintf(
		"Escalated to Factory WorkItem `%s` on pipeline `%s` (state: Draft).",
		created.GetName(),
		pipelineRef,
	))

	// Refresh ticket status view after optional audit note.
	if fresh, fErr := getTypedTicket(ctx, call, ticketName); fErr == nil {
		updated = fresh
	}

	return &escalateFactoryResult{
		WorkItem: created.GetName(),
		Pipeline: pipelineRef,
		State:    "Draft",
		Title:    title,
		Ticket:   helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
	}, nil
}

type publishKBDocRequest struct {
	Library              string `json:"library,omitempty"`
	Title                string `json:"title,omitempty"`
	RootCause            string `json:"rootCause,omitempty"`
	Resolution           string `json:"resolution,omitempty"`
	IncludeInternalNotes bool   `json:"includeInternalNotes,omitempty"`
}

type publishKBDocResult struct {
	Available       bool               `json:"available"`
	Reason          string             `json:"reason,omitempty"`
	Document        string             `json:"document,omitempty"`
	Title           string             `json:"title"`
	Library         string             `json:"library"`
	PreviewMarkdown string             `json:"previewMarkdown,omitempty"`
	Ticket          helpdesk.InboxItem `json:"ticket"`
}

func buildKBMarkdown(ticket *v1alpha1.Ticket, msgs []helpdesk.Message, in publishKBDocRequest) string {
	var b strings.Builder
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("KB: %s", ticket.Spec.Subject)
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> Source ticket: `%s` · Queue: `%s` · Priority: `%s`\n\n",
		ticket.Name,
		ticket.Spec.QueueRef,
		helpdesk.NormalizedPriority(ticket.Spec.Priority),
	)
	if len(ticket.Spec.Tags) > 0 {
		fmt.Fprintf(&b, "**Tags:** %s\n\n", strings.Join(ticket.Spec.Tags, ", "))
	}

	b.WriteString("## Problem Summary\n\n")
	if strings.TrimSpace(ticket.Spec.Description) != "" {
		b.WriteString(strings.TrimSpace(ticket.Spec.Description))
		b.WriteString("\n\n")
	} else {
		fmt.Fprintf(&b, "%s\n\n", ticket.Spec.Subject)
	}

	b.WriteString("## Root Cause\n\n")
	if strings.TrimSpace(in.RootCause) != "" {
		b.WriteString(strings.TrimSpace(in.RootCause))
		b.WriteString("\n\n")
	} else {
		b.WriteString("_Document the underlying root cause identified during triage._\n\n")
	}

	b.WriteString("## Troubleshooting & Resolution\n\n")
	if strings.TrimSpace(in.Resolution) != "" {
		b.WriteString(strings.TrimSpace(in.Resolution))
		b.WriteString("\n\n")
	}

	var relevant []helpdesk.Message
	for _, m := range msgs {
		if m.Visibility == helpdesk.VisibilityPublic || in.IncludeInternalNotes {
			relevant = append(relevant, m)
		}
	}
	if len(relevant) > 0 {
		b.WriteString("### Reference Timeline\n\n")
		for _, m := range relevant {
			scope := "Public Reply"
			if m.Visibility == helpdesk.VisibilityInternal {
				scope = "Internal Note"
			}
			fmt.Fprintf(&b, "- **%s** (%s): %s\n", m.Author, scope, strings.ReplaceAll(strings.TrimSpace(m.Body), "\n", " "))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Verification Checklist\n\n")
	b.WriteString("- [ ] Customer confirmed issue is resolved\n")
	b.WriteString("- [ ] Related runbooks or monitoring alerts updated\n")
	b.WriteString("- [ ] Linked Factory WorkItem or Planner issue closed\n")
	return b.String()
}

func performPublishKBDoc(ctx context.Context, db *database.DB, call addon.Call, ticketName string, in publishKBDocRequest) (*publishKBDocResult, error) {
	if ticketName == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingTicketName", Message: "ticket name is required"}
	}

	ticket, err := getTypedTicket(ctx, call, ticketName)
	if err != nil {
		return nil, err
	}

	var msgs []helpdesk.Message
	if db != nil {
		if m, mErr := helpdesk.ListMessages(ctx, db.Workspace(call.Cluster), string(ticket.UID), ticket.Name); mErr == nil {
			msgs = m
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("KB: %s", ticket.Spec.Subject)
	}
	library := resolveWorksuiteLibrary(ctx, call, in.Library)
	docName := slugifyResourceName("kb", ticket.Name)
	markdown := buildKBMarkdown(ticket, msgs, in)
	now := time.Now().UTC()

	if call.Config == nil {
		return &publishKBDocResult{
			Available:       false,
			Reason:          "workspace verbcall client is not configured",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Ticket:          helpdesk.TicketToInboxItem(*ticket, now),
		}, nil
	}

	var out struct {
		Document struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"document"`
	}
	err = verbcall.Call(ctx, call.Config, worksuiteLibrariesGVR, library, "create-document", map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}, &out)
	if err != nil {
		if isPlatformUnavailable(err) {
			return &publishKBDocResult{
				Available:       false,
				Reason:          fmt.Sprintf("Worksuite is unavailable in this workspace: %s", unavailableReason(err)),
				Document:        docName,
				Title:           title,
				Library:         library,
				PreviewMarkdown: markdown,
				Ticket:          helpdesk.TicketToInboxItem(*ticket, now),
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

	updated, err := updateTicketSpec(ctx, call, ticketName, func(t *v1alpha1.Ticket) error {
		if t.Annotations == nil {
			t.Annotations = map[string]string{}
		}
		t.Annotations[helpdesk.AnnotationWorksuiteDoc] = finalName
		t.Annotations[helpdesk.AnnotationWorksuiteDocName] = finalTitle
		t.Spec.Tags = helpdesk.MergeTags(t.Spec.Tags, []string{"kb-published"})
		return nil
	})
	if err != nil {
		return nil, err
	}

	recordInternalAuditNote(ctx, db, call, updated, fmt.Sprintf(
		"Published KB article `%s` (\"%s\") to Worksuite library `%s`.",
		finalName,
		finalTitle,
		library,
	))

	if fresh, fErr := getTypedTicket(ctx, call, ticketName); fErr == nil {
		updated = fresh
	}

	return &publishKBDocResult{
		Available: true,
		Document:  finalName,
		Title:     finalTitle,
		Library:   library,
		Ticket:    helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
	}, nil
}

type linkPlannerRequest struct {
	Issue      string `json:"issue"`
	Board      string `json:"board,omitempty"`
	Comment    string `json:"comment,omitempty"`
	AddComment bool   `json:"addComment,omitempty"`
}

type linkPlannerResult struct {
	Issue         string             `json:"issue"`
	IssueKey      string             `json:"issueKey,omitempty"`
	Board         string             `json:"board,omitempty"`
	URL           string             `json:"url,omitempty"`
	CommentPosted bool               `json:"commentPosted"`
	CommentNote   string             `json:"commentNote,omitempty"`
	Ticket        helpdesk.InboxItem `json:"ticket"`
}

func performLinkPlanner(ctx context.Context, db *database.DB, call addon.Call, ticketName string, in linkPlannerRequest) (*linkPlannerResult, error) {
	if ticketName == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingTicketName", Message: "ticket name is required"}
	}
	issueRef := strings.TrimSpace(in.Issue)
	if issueRef == "" {
		return nil, &callError{Status: http.StatusBadRequest, Code: "MissingIssue", Message: "issue name or key is required"}
	}

	ticket, err := getTypedTicket(ctx, call, ticketName)
	if err != nil {
		return nil, err
	}

	boardRef := strings.TrimSpace(in.Board)
	issueKey := issueRef
	issueID := issueRef
	issueURL := ""

	if call.Workspace != nil {
		if iss, gErr := call.Workspace.Resource(plannerIssuesGVR).Get(ctx, issueRef, metav1.GetOptions{}); gErr == nil {
			if k := nestedString(iss, "spec", "source", "key"); k != "" {
				issueKey = k
			}
			if id := nestedString(iss, "spec", "source", "id"); id != "" {
				issueID = id
			}
			if u := nestedString(iss, "spec", "source", "url"); u != "" {
				issueURL = u
			}
			if boardRef == "" {
				boardRef = nestedString(iss, "spec", "board")
			}
		} else if !isPlatformUnavailable(gErr) {
			return nil, gErr
		}
	}

	commentPosted := false
	commentNote := ""
	shouldComment := in.AddComment || strings.TrimSpace(in.Comment) != ""
	if shouldComment {
		if boardRef == "" {
			commentNote = "no Planner Board configured; link saved without posting upstream comment"
		} else if call.Config == nil {
			commentNote = "verbcall client unavailable; link saved without posting upstream comment"
		} else {
			commentBody := strings.TrimSpace(in.Comment)
			if commentBody == "" {
				commentBody = fmt.Sprintf("Linked from Helpdesk ticket `%s`: %s (requester: %s, priority: %s)",
					ticket.Name,
					ticket.Spec.Subject,
					ticket.Spec.RequesterEmail,
					helpdesk.NormalizedPriority(ticket.Spec.Priority),
				)
			}
			reqID := fmt.Sprintf("%s.hd-%s", time.Now().UTC().Format("20060102T150405Z"), randomHex(4))
			callErr := verbcall.Call(ctx, call.Config, plannerBoardsGVR, boardRef, "add-comment", map[string]any{
				"requestId": reqID,
				"issueID":   issueID,
				"body":      commentBody,
			}, nil)
			if callErr != nil {
				if isPlatformUnavailable(callErr) {
					commentNote = fmt.Sprintf("Planner board %q unavailable; link saved locally", boardRef)
				} else {
					commentNote = fmt.Sprintf("link saved, upstream comment failed: %s", callErr.Error())
				}
			} else {
				commentPosted = true
			}
		}
	}

	updated, err := updateTicketSpec(ctx, call, ticketName, func(t *v1alpha1.Ticket) error {
		if t.Annotations == nil {
			t.Annotations = map[string]string{}
		}
		t.Annotations[helpdesk.AnnotationPlannerIssue] = issueKey
		if boardRef != "" {
			t.Annotations[helpdesk.AnnotationPlannerBoard] = boardRef
		}
		if issueURL != "" {
			t.Annotations[helpdesk.AnnotationPlannerIssueURL] = issueURL
		}
		t.Spec.Tags = helpdesk.MergeTags(t.Spec.Tags, []string{"planner-linked"})
		return nil
	})
	if err != nil {
		return nil, err
	}

	note := fmt.Sprintf("Linked Planner issue `%s`", issueKey)
	if boardRef != "" {
		note += fmt.Sprintf(" on board `%s`", boardRef)
	}
	if commentPosted {
		note += " and posted triage comment."
	} else if commentNote != "" {
		note += fmt.Sprintf(" (%s).", commentNote)
	} else {
		note += "."
	}
	recordInternalAuditNote(ctx, db, call, updated, note)

	if fresh, fErr := getTypedTicket(ctx, call, ticketName); fErr == nil {
		updated = fresh
	}

	return &linkPlannerResult{
		Issue:         issueRef,
		IssueKey:      issueKey,
		Board:         boardRef,
		URL:           issueURL,
		CommentPosted: commentPosted,
		CommentNote:   commentNote,
		Ticket:        helpdesk.TicketToInboxItem(*updated, time.Now().UTC()),
	}, nil
}
