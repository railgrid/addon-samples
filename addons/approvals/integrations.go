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
	"k8s.io/client-go/rest"
	sigsyaml "sigs.k8s.io/yaml"

	approvalsv1alpha1 "github.com/railgrid/addon-samples/addons/approvals/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/approvals/approvals"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const (
	maxIntegrationItems     = 50
	defaultWorksuiteLibrary = "default"

	annotationAuditDoc        = "approvals.samples.railgrid.ai/audit-doc"
	annotationAuditDocTitle   = "approvals.samples.railgrid.ai/audit-doc-title"
	annotationAuditDocLibrary = "approvals.samples.railgrid.ai/audit-doc-library"
	annotationFactoryWorkItem = "approvals.samples.railgrid.ai/factory-workitem"
	annotationFactoryPipeline = "approvals.samples.railgrid.ai/factory-pipeline"
)

var (
	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}

	factoryPipelinesGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "pipelines"}
	factoryWorkItemsGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "workitems"}

	codeRepositoriesGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePullRequestsGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}

	agentsAgentsGVR = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentsRunsGVR   = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}

	nonDNSChars = regexp.MustCompile(`[^a-z0-9-]+`)
)

// verbCaller allows unit tests to stub cross-addon verbcall transports without
// standing up a live kcp virtual workspace.
type verbCaller func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error

var callVerb verbCaller = verbcall.Call

func shortRandHex() string {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%06x", time.Now().UnixNano()&0xffffff)
	}
	return hex.EncodeToString(b)
}

func safeDNSName(prefix, raw string) string {
	slug := strings.ToLower(strings.TrimSpace(raw))
	slug = nonDNSChars.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "item"
	}
	pfx := strings.ToLower(strings.Trim(nonDNSChars.ReplaceAllString(prefix, "-"), "-"))
	suffix := "-" + shortRandHex()
	maxSlug := 63 - len(pfx) - 1 - len(suffix)
	if maxSlug < 8 {
		maxSlug = 8
	}
	if len(slug) > maxSlug {
		slug = strings.TrimRight(slug[:maxSlug], "-")
	}
	return pfx + "-" + slug + suffix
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
		if strings.TrimSpace(ve.Message) != "" {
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

// mapUpstreamError converts *verbcall.Error and Kubernetes API errors into
// accurate HTTP status codes (never 503 DatabaseUnavailable for non-DB faults).
func mapUpstreamError(err error) (status int, code, message string) {
	if err == nil {
		return http.StatusOK, "", ""
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		st := ve.Status
		if st < 400 || st > 599 || st >= 500 {
			st = http.StatusBadGateway
		}
		c := strings.TrimSpace(ve.Code)
		if c == "" {
			c = "UpstreamError"
		}
		msg := strings.TrimSpace(ve.Message)
		if msg == "" {
			msg = ve.Error()
		}
		return st, c, msg
	}
	switch {
	case apierrors.IsNotFound(err):
		return http.StatusNotFound, "NotFound", err.Error()
	case apierrors.IsForbidden(err):
		return http.StatusForbidden, "Forbidden", err.Error()
	case apierrors.IsUnauthorized(err):
		return http.StatusUnauthorized, "Unauthorized", err.Error()
	case apierrors.IsInvalid(err):
		return http.StatusUnprocessableEntity, "Invalid", err.Error()
	case apierrors.IsBadRequest(err):
		return http.StatusBadRequest, "BadRequest", err.Error()
	case apierrors.IsConflict(err):
		return http.StatusConflict, "Conflict", err.Error()
	case apierrors.IsAlreadyExists(err):
		return http.StatusConflict, "AlreadyExists", err.Error()
	case apierrors.IsMethodNotSupported(err):
		return http.StatusMethodNotAllowed, "MethodNotAllowed", err.Error()
	case meta.IsNoMatchError(err):
		return http.StatusNotFound, "NotBound", err.Error()
	default:
		return http.StatusBadGateway, "UpstreamError", err.Error()
	}
}

// --- GET /integrations response shapes ---

type worksuiteLibrarySummary struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
}

type worksuiteDocumentSummary struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Library string `json:"library,omitempty"`
}

type worksuiteIntegrationStatus struct {
	Available     bool                       `json:"available"`
	Reason        string                     `json:"reason,omitempty"`
	LibraryCount  int                        `json:"libraryCount"`
	DocumentCount int                        `json:"documentCount"`
	Libraries     []worksuiteLibrarySummary  `json:"libraries"`
	Documents     []worksuiteDocumentSummary `json:"documents"`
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

type codeRepoSummary struct {
	Name          string `json:"name"`
	RepoName      string `json:"repoName,omitempty"`
	Owner         string `json:"owner,omitempty"`
	DefaultBranch string `json:"defaultBranch,omitempty"`
	HTMLURL       string `json:"htmlURL,omitempty"`
}

type codePRSummary struct {
	Name          string `json:"name"`
	Title         string `json:"title,omitempty"`
	State         string `json:"state,omitempty"`
	RepositoryRef string `json:"repositoryRef,omitempty"`
	Author        string `json:"author,omitempty"`
	HTMLURL       string `json:"htmlURL,omitempty"`
}

type codeIntegrationStatus struct {
	Available    bool              `json:"available"`
	Reason       string            `json:"reason,omitempty"`
	RepoCount    int               `json:"repoCount"`
	PRCount      int               `json:"prCount"`
	Repositories []codeRepoSummary `json:"repositories"`
	PullRequests []codePRSummary   `json:"pullRequests"`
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
	Worksuite worksuiteIntegrationStatus `json:"worksuite"`
	Factory   factoryIntegrationStatus   `json:"factory"`
	Code      codeIntegrationStatus      `json:"code"`
	Agents    agentsIntegrationStatus    `json:"agents"`
}

func canCallerUse(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	return checkPermission(ctx, call, gvr.Group, gvr.Version, gvr.Resource, name, verb)
}

func probeWorksuite(ctx context.Context, call addon.Call) worksuiteIntegrationStatus {
	out := worksuiteIntegrationStatus{
		Libraries: []worksuiteLibrarySummary{},
		Documents: []worksuiteDocumentSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	var (
		libs   *unstructured.UnstructuredList
		docs   *unstructured.UnstructuredList
		libErr error
		docErr error
	)
	if err := canCallerUse(ctx, call, worksuiteLibrariesGVR, "", "list"); err != nil {
		libErr = apierrors.NewForbidden(worksuiteLibrariesGVR.GroupResource(), "", err)
	} else {
		libs, libErr = call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{})
	}
	if err := canCallerUse(ctx, call, worksuiteDocumentsGVR, "", "list"); err != nil {
		docErr = apierrors.NewForbidden(worksuiteDocumentsGVR.GroupResource(), "", err)
	} else {
		docs, docErr = call.Workspace.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{})
	}
	if libErr != nil && docErr != nil {
		out.Reason = unavailableReason(libErr)
		return out
	}
	out.Available = true
	if libErr == nil && libs != nil {
		out.LibraryCount = len(libs.Items)
		for i := range libs.Items {
			if len(out.Libraries) >= maxIntegrationItems {
				break
			}
			l := &libs.Items[i]
			out.Libraries = append(out.Libraries, worksuiteLibrarySummary{
				Name:        l.GetName(),
				DisplayName: nestedString(l, "spec", "displayName"),
			})
		}
		sort.Slice(out.Libraries, func(i, j int) bool { return out.Libraries[i].Name < out.Libraries[j].Name })
	}
	if docErr == nil && docs != nil {
		out.DocumentCount = len(docs.Items)
		for i := range docs.Items {
			if len(out.Documents) >= maxIntegrationItems {
				break
			}
			d := &docs.Items[i]
			out.Documents = append(out.Documents, worksuiteDocumentSummary{
				Name:    d.GetName(),
				Title:   nestedString(d, "spec", "title"),
				Library: nestedString(d, "spec", "libraryRef"),
			})
		}
		sort.Slice(out.Documents, func(i, j int) bool { return out.Documents[i].Name < out.Documents[j].Name })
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
	if err := canCallerUse(ctx, call, factoryPipelinesGVR, "", "list"); err != nil {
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

	if canCallerUse(ctx, call, factoryWorkItemsGVR, "", "list") == nil {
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
	if err := canCallerUse(ctx, call, codeRepositoriesGVR, "", "list"); err != nil {
		out.Reason = "permission not granted in this workspace"
		return out
	}
	repos, err := call.Workspace.Resource(codeRepositoriesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		out.Reason = unavailableReason(err)
		return out
	}
	out.Available = true
	out.RepoCount = len(repos.Items)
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

	if canCallerUse(ctx, call, codePullRequestsGVR, "", "list") == nil {
		if prs, prErr := call.Workspace.Resource(codePullRequestsGVR).List(ctx, metav1.ListOptions{}); prErr == nil {
			out.PRCount = len(prs.Items)
			for i := range prs.Items {
				if len(out.PullRequests) >= maxIntegrationItems {
					break
				}
				pr := &prs.Items[i]
				out.PullRequests = append(out.PullRequests, codePRSummary{
					Name:          pr.GetName(),
					Title:         nestedString(pr, "spec", "title"),
					State:         nestedString(pr, "spec", "state"),
					RepositoryRef: nestedString(pr, "spec", "repositoryRef"),
					Author:        nestedString(pr, "spec", "author"),
					HTMLURL:       nestedString(pr, "status", "htmlURL"),
				})
			}
			sort.Slice(out.PullRequests, func(i, j int) bool { return out.PullRequests[i].Name < out.PullRequests[j].Name })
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
	if err := canCallerUse(ctx, call, agentsAgentsGVR, "", "list"); err != nil {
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

	if canCallerUse(ctx, call, agentsRunsGVR, "", "list") == nil {
		if runsList, runsErr := call.Workspace.Resource(agentsRunsGVR).List(ctx, metav1.ListOptions{}); runsErr == nil {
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
	wg.Add(4)
	go func() { defer wg.Done(); resp.Worksuite = probeWorksuite(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Factory = probeFactory(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Code = probeCode(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Agents = probeAgents(probeCtx, call) }()
	wg.Wait()
	return resp
}

func resolveWorksuiteLibrary(ctx context.Context, call addon.Call, requested string) string {
	if trimmed := strings.TrimSpace(requested); trimmed != "" {
		return trimmed
	}
	if call.Workspace != nil && canCallerUse(ctx, call, worksuiteLibrariesGVR, "", "list") == nil {
		if list, err := call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{}); err == nil && len(list.Items) > 0 {
			sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].GetName() < list.Items[j].GetName() })
			return list.Items[0].GetName()
		}
	}
	// Never pre-GET documentlibraries/default; Worksuite serves it virtually.
	return defaultWorksuiteLibrary
}

// --- Verb: POST approvalrequests/{name}/publish-audit-doc ---

type publishAuditDocInput struct {
	Library          string `json:"library,omitempty"`
	Title            string `json:"title,omitempty"`
	ExecutiveSummary string `json:"executiveSummary,omitempty"`
	FollowUpNotes    string `json:"followUpNotes,omitempty"`
}

type publishAuditDocResult struct {
	Available       bool                              `json:"available"`
	Reason          string                            `json:"reason,omitempty"`
	Document        string                            `json:"document,omitempty"`
	Title           string                            `json:"title"`
	Library         string                            `json:"library"`
	PreviewMarkdown string                            `json:"previewMarkdown"`
	Request         *approvalsv1alpha1.ApprovalRequest `json:"request,omitempty"`
}

func buildApprovalAuditMarkdown(req *approvalsv1alpha1.ApprovalRequest, policy *approvalsv1alpha1.ApprovalPolicy, decisions []approvals.Decision, in publishAuditDocInput) string {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Approval Audit Trail: %s", req.Spec.Title)
	}
	state := req.Spec.State
	if state == "" {
		state = approvalsv1alpha1.StatePending
	}
	currency := req.Spec.Currency
	if currency == "" {
		currency = "USD"
	}
	amountStr := "N/A"
	if req.Spec.AmountCents > 0 {
		amountStr = approvals.FormatCents(req.Spec.AmountCents, currency)
	}
	slaBreached := approvals.IsSLABreached(state, req.Spec.DueAt, time.Now().UTC())
	slaStatus := "On Track"
	if slaBreached {
		slaStatus = "BREACHED"
	} else if state == approvalsv1alpha1.StateApproved {
		slaStatus = "Met"
	} else if state != approvalsv1alpha1.StatePending {
		slaStatus = "Closed"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> **Request:** `%s` · **Category:** `%s` · **State:** `%s` · **SLA:** `%s`\n\n",
		req.Name,
		strings.ToUpper(req.Spec.Category),
		strings.ToUpper(state),
		slaStatus,
	)

	if strings.TrimSpace(in.ExecutiveSummary) != "" {
		b.WriteString("## Executive Summary\n\n")
		b.WriteString(strings.TrimSpace(in.ExecutiveSummary))
		b.WriteString("\n\n")
	}

	b.WriteString("## Request Overview\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Title | %s |\n", strings.ReplaceAll(req.Spec.Title, "|", "\\|"))
	fmt.Fprintf(&b, "| Object Name | `%s` |\n", req.Name)
	fmt.Fprintf(&b, "| Policy | `%s`", req.Spec.PolicyRef)
	if policy != nil && policy.Spec.DisplayName != "" {
		fmt.Fprintf(&b, " (%s)", strings.ReplaceAll(policy.Spec.DisplayName, "|", "\\|"))
	}
	b.WriteString(" |\n")
	fmt.Fprintf(&b, "| Requester | %s |\n", strings.ReplaceAll(req.Spec.Requester, "|", "\\|"))
	if req.Spec.Team != "" {
		fmt.Fprintf(&b, "| Team | %s |\n", strings.ReplaceAll(req.Spec.Team, "|", "\\|"))
	}
	fmt.Fprintf(&b, "| Amount | %s |\n", amountStr)
	fmt.Fprintf(&b, "| Priority | `%s` |\n", strings.ToUpper(req.Spec.Priority))
	if req.Spec.SubmittedAt != "" {
		fmt.Fprintf(&b, "| Submitted At | %s |\n", req.Spec.SubmittedAt)
	}
	if req.Spec.DueAt != "" {
		fmt.Fprintf(&b, "| SLA Due At | %s |\n", req.Spec.DueAt)
	}
	if req.Spec.ResolvedAt != "" {
		fmt.Fprintf(&b, "| Resolved At | %s |\n", req.Spec.ResolvedAt)
	}
	b.WriteString("\n")

	if strings.TrimSpace(req.Spec.Description) != "" {
		b.WriteString("### Scope & Description\n\n")
		b.WriteString(strings.TrimSpace(req.Spec.Description))
		b.WriteString("\n\n")
	}
	if strings.TrimSpace(req.Spec.Justification) != "" {
		b.WriteString("### Business Justification\n\n")
		b.WriteString(strings.TrimSpace(req.Spec.Justification))
		b.WriteString("\n\n")
	}

	if policy != nil && len(policy.Spec.Stages) > 0 {
		b.WriteString("## Approval Chain & Quorum Summary\n\n")
		b.WriteString("| # | Stage | Quorum | Votes | Status | Approvers |\n")
		b.WriteString("| ---: | --- | ---: | ---: | --- | --- |\n")
		for idx, st := range policy.Spec.Stages {
			eval := approvals.EvaluateStage(st, decisions, req.Name)
			stStatus := "Pending"
			switch {
			case eval.Rejected:
				stStatus = "Rejected"
			case state == approvalsv1alpha1.StateApproved || eval.QuorumReached:
				stStatus = "Done"
			case state == approvalsv1alpha1.StatePending && idx == req.Spec.CurrentStageIndex:
				stStatus = "Active"
			}
			fmt.Fprintf(&b, "| %d | %s | %d | %d | `%s` | %s |\n",
				idx+1,
				strings.ReplaceAll(st.Label, "|", "\\|"),
				eval.Required,
				eval.Approvals,
				stStatus,
				strings.Join(st.Approvers, ", "),
			)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Immutable Decision Ledger\n\n")
	if len(decisions) == 0 {
		b.WriteString("_No decisions recorded yet._\n\n")
	} else {
		b.WriteString("| Timestamp (UTC) | Stage | Actor | Decision | Comment |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, d := range decisions {
			comment := strings.ReplaceAll(strings.TrimSpace(d.Comment), "\n", " ")
			comment = strings.ReplaceAll(comment, "|", "\\|")
			if comment == "" {
				comment = "—"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | `%s` | %s |\n",
				d.CreatedAt.UTC().Format(time.RFC3339),
				strings.ReplaceAll(d.StageLabel, "|", "\\|"),
				strings.ReplaceAll(d.Actor, "|", "\\|"),
				strings.ToUpper(d.Decision),
				comment,
			)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Follow-Up & Controls\n\n")
	if strings.TrimSpace(in.FollowUpNotes) != "" {
		b.WriteString(strings.TrimSpace(in.FollowUpNotes))
		b.WriteString("\n")
	} else {
		b.WriteString("- [ ] Archive executed vendor/contract artifacts in Worksuite\n")
		b.WriteString("- [ ] Track provisioning or procurement follow-up in Factory (Draft WorkItem)\n")
		b.WriteString("- [ ] Reconcile spend/invoice records against approved amount\n")
	}
	return b.String()
}

func doPublishAuditDoc(ctx context.Context, db *database.DB, call addon.Call, reqName string, in publishAuditDocInput) (*publishAuditDocResult, int, string, error) {
	reqName = strings.TrimSpace(reqName)
	if reqName == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("request name is required")
	}
	req, err := getRequestObj(ctx, call, reqName)
	if err != nil {
		st, code, msg := mapUpstreamError(err)
		return nil, st, code, errors.New(msg)
	}
	var policy *approvalsv1alpha1.ApprovalPolicy
	if req.Spec.PolicyRef != "" && mayReadPolicies(ctx, call, req.Spec.PolicyRef) == nil {
		if p, pErr := getPolicyObj(ctx, call, req.Spec.PolicyRef); pErr == nil {
			policy = p
		}
	}
	decisions, err := approvals.ListDecisionsForRequest(ctx, db.Workspace(call.Cluster), string(req.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", errors.New("could not read decision history")
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Approval Audit Trail: %s", req.Spec.Title)
	}
	library := resolveWorksuiteLibrary(ctx, call, in.Library)
	docName := safeDNSName("approval-audit", req.Name)
	markdown := buildApprovalAuditMarkdown(req, policy, decisions, in)

	if call.Config == nil {
		return &publishAuditDocResult{
			Available:       false,
			Reason:          "Worksuite verbcall client is not configured in this runtime",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Request:         req,
		}, http.StatusOK, "", nil
	}

	// Prevent confused-deputy writes: verify caller holds Worksuite create permissions
	// before invoking create-document through the add-on's service identity.
	if err := checkPermission(ctx, call, worksuiteLibrariesGVR.Group, worksuiteLibrariesGVR.Version, "documentlibraries/create-document", library, "create"); err != nil {
		return &publishAuditDocResult{
			Available:       false,
			Reason:          "permission not granted to create Worksuite documents in this workspace",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Request:         req,
		}, http.StatusOK, "", nil
	}
	if err := canCallerUse(ctx, call, worksuiteDocumentsGVR, "", "create"); err != nil {
		return &publishAuditDocResult{
			Available:       false,
			Reason:          "permission not granted to create Worksuite documents in this workspace",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Request:         req,
		}, http.StatusOK, "", nil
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
				Request:         req,
			}, http.StatusOK, "", nil
		}
		st, code, msg := mapUpstreamError(err)
		return nil, st, code, errors.New(msg)
	}

	finalName := strings.TrimSpace(out.Document.Name)
	if finalName == "" {
		finalName = docName
	}
	finalTitle := strings.TrimSpace(out.Document.Title)
	if finalTitle == "" {
		finalTitle = title
	}

	reqCopy := req.DeepCopy()
	if reqCopy.Annotations == nil {
		reqCopy.Annotations = map[string]string{}
	}
	reqCopy.Annotations[annotationAuditDoc] = finalName
	reqCopy.Annotations[annotationAuditDocTitle] = finalTitle
	reqCopy.Annotations[annotationAuditDocLibrary] = library
	if updated, uErr := updateRequestObj(ctx, call, reqCopy); uErr == nil {
		reqCopy = updated
	}

	return &publishAuditDocResult{
		Available:       true,
		Document:        finalName,
		Title:           finalTitle,
		Library:         library,
		PreviewMarkdown: markdown,
		Request:         reqCopy,
	}, http.StatusOK, "", nil
}

// --- Verb: POST approvalrequests/{name}/create-followup-workitem ---

type createFollowupWorkItemInput struct {
	PipelineRef        string   `json:"pipelineRef,omitempty"`
	Title              string   `json:"title,omitempty"`
	Notes              string   `json:"notes,omitempty"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
}

type createFollowupWorkItemResult struct {
	Available          bool                               `json:"available"`
	Created            bool                               `json:"created"`
	SchemaLag          bool                               `json:"schemaLag,omitempty"`
	Reason             string                             `json:"reason,omitempty"`
	Remediation        string                             `json:"remediation,omitempty"`
	WorkItem           string                             `json:"workItem,omitempty"`
	PipelineRef        string                             `json:"pipelineRef,omitempty"`
	State              string                             `json:"state"` // ALWAYS "Draft"
	Title              string                             `json:"title"`
	AcceptanceCriteria []string                           `json:"acceptanceCriteria,omitempty"`
	ManifestYAML       string                             `json:"manifestYAML,omitempty"`
	ManifestJSON       string                             `json:"manifestJSON,omitempty"`
	Request            *approvalsv1alpha1.ApprovalRequest `json:"request,omitempty"`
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

// buildDraftFollowupWorkItem constructs a Factory WorkItem strictly pinned to
// spec.state: "Draft" (NEVER "Active").
func buildDraftFollowupWorkItem(name, pipelineRef, title, description string, criteria []string, reqName string) map[string]any {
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
				"approvals.samples.railgrid.ai/request": reqName,
			},
		},
		"spec": map[string]any{
			"pipelineRef":        pipelineRef,
			"title":              title,
			"description":        description,
			"acceptanceCriteria": criteriaAny,
			"state":              forcedDraftState,
			"source": map[string]any{
				"kind":     "approvals",
				"issueKey": reqName,
			},
		},
	}
}

func doCreateFollowupWorkItem(ctx context.Context, call addon.Call, reqName string, in createFollowupWorkItemInput) (*createFollowupWorkItemResult, int, string, error) {
	reqName = strings.TrimSpace(reqName)
	if reqName == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("request name is required")
	}
	req, err := getRequestObj(ctx, call, reqName)
	if err != nil {
		st, code, msg := mapUpstreamError(err)
		return nil, st, code, errors.New(msg)
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Follow-up: %s (%s)", req.Spec.Title, req.Spec.Category)
	}
	if len(title) > 200 {
		title = title[:197] + "..."
	}

	criteria := make([]string, 0, len(in.AcceptanceCriteria)+4)
	for _, c := range in.AcceptanceCriteria {
		if t := strings.TrimSpace(c); t != "" {
			criteria = append(criteria, t)
		}
	}
	if len(criteria) == 0 {
		criteria = []string{
			fmt.Sprintf("Verify approval `%s` (`%s`) requirements are satisfied before implementation", req.Name, req.Spec.PolicyRef),
			"Provision or update affected access/procurement/infrastructure resources with least privilege",
			"Attach verification evidence and close the Worksuite audit trail checklist",
			"Confirm rollback plan and owner handoff are documented",
		}
	}

	var desc strings.Builder
	fmt.Fprintf(&desc, "## Approval Follow-Up WorkItem\n\n")
	fmt.Fprintf(&desc, "- **ApprovalRequest:** `%s` — %s\n", req.Name, req.Spec.Title)
	fmt.Fprintf(&desc, "- **Category:** `%s` · **State:** `%s` · **Priority:** `%s`\n", req.Spec.Category, req.Spec.State, req.Spec.Priority)
	fmt.Fprintf(&desc, "- **Policy:** `%s`\n", req.Spec.PolicyRef)
	fmt.Fprintf(&desc, "- **Requester:** %s", req.Spec.Requester)
	if req.Spec.Team != "" {
		fmt.Fprintf(&desc, " (%s)", req.Spec.Team)
	}
	desc.WriteString("\n")
	if req.Spec.AmountCents > 0 {
		fmt.Fprintf(&desc, "- **Approved Amount:** %s\n", approvals.FormatCents(req.Spec.AmountCents, req.Spec.Currency))
	}
	if strings.TrimSpace(req.Spec.Justification) != "" {
		fmt.Fprintf(&desc, "\n### Business Justification\n\n%s\n", strings.TrimSpace(req.Spec.Justification))
	}
	if strings.TrimSpace(in.Notes) != "" {
		fmt.Fprintf(&desc, "\n### Governance Follow-Up Notes\n\n%s\n", strings.TrimSpace(in.Notes))
	}

	wiName := safeDNSName("ap-followup", req.Name)
	pipelineRef := strings.TrimSpace(in.PipelineRef)
	if pipelineRef == "" {
		if call.Workspace == nil {
			wiObj := buildDraftFollowupWorkItem(wiName, "default", title, desc.String(), criteria, req.Name)
			yamlText, jsonText := formatManifestPayloads(wiObj)
			return &createFollowupWorkItemResult{
				Available:          false,
				Created:            false,
				Reason:             "workspace client unavailable",
				State:              "Draft",
				Title:              title,
				AcceptanceCriteria: criteria,
				ManifestYAML:       yamlText,
				ManifestJSON:       jsonText,
				Request:            req,
			}, http.StatusOK, "", nil
		}
		if err := canCallerUse(ctx, call, factoryPipelinesGVR, "", "list"); err != nil {
			wiObj := buildDraftFollowupWorkItem(wiName, "default", title, desc.String(), criteria, req.Name)
			yamlText, jsonText := formatManifestPayloads(wiObj)
			return &createFollowupWorkItemResult{
				Available:          false,
				Created:            false,
				Reason:             "permission not granted to list Factory pipelines in this workspace",
				State:              "Draft",
				Title:              title,
				AcceptanceCriteria: criteria,
				ManifestYAML:       yamlText,
				ManifestJSON:       jsonText,
				Request:            req,
			}, http.StatusOK, "", nil
		}
		pipes, listErr := call.Workspace.Resource(factoryPipelinesGVR).List(ctx, metav1.ListOptions{})
		if listErr != nil {
			if isPlatformUnavailable(listErr) {
				wiObj := buildDraftFollowupWorkItem(wiName, "default", title, desc.String(), criteria, req.Name)
				yamlText, jsonText := formatManifestPayloads(wiObj)
				return &createFollowupWorkItemResult{
					Available:          false,
					Created:            false,
					Reason:             fmt.Sprintf("Factory is unavailable in this workspace: %s", unavailableReason(listErr)),
					State:              "Draft",
					Title:              title,
					AcceptanceCriteria: criteria,
					ManifestYAML:       yamlText,
					ManifestJSON:       jsonText,
					Request:            req,
				}, http.StatusOK, "", nil
			}
			st, code, msg := mapUpstreamError(listErr)
			return nil, st, code, errors.New(msg)
		}
		if len(pipes.Items) == 0 {
			wiObj := buildDraftFollowupWorkItem(wiName, "default", title, desc.String(), criteria, req.Name)
			yamlText, jsonText := formatManifestPayloads(wiObj)
			return &createFollowupWorkItemResult{
				Available:          false,
				Created:            false,
				Reason:             "no Factory Pipeline exists in this workspace yet",
				State:              "Draft",
				Title:              title,
				AcceptanceCriteria: criteria,
				ManifestYAML:       yamlText,
				ManifestJSON:       jsonText,
				Request:            req,
			}, http.StatusOK, "", nil
		}
		sort.Slice(pipes.Items, func(i, j int) bool { return pipes.Items[i].GetName() < pipes.Items[j].GetName() })
		pipelineRef = pipes.Items[0].GetName()
	}

	wiObj := buildDraftFollowupWorkItem(wiName, pipelineRef, title, desc.String(), criteria, req.Name)
	yamlText, jsonText := formatManifestPayloads(wiObj)

	if call.Workspace == nil {
		return &createFollowupWorkItemResult{
			Available:          false,
			Created:            false,
			Reason:             "workspace client unavailable",
			State:              "Draft",
			PipelineRef:        pipelineRef,
			Title:              title,
			AcceptanceCriteria: criteria,
			ManifestYAML:       yamlText,
			ManifestJSON:       jsonText,
			Request:            req,
		}, http.StatusOK, "", nil
	}

	// Prevent confused-deputy writes: verify caller holds Factory WorkItem create permission.
	if err := canCallerUse(ctx, call, factoryWorkItemsGVR, "", "create"); err != nil {
		return &createFollowupWorkItemResult{
			Available:          false,
			Created:            false,
			Reason:             "permission not granted to create Factory WorkItems in this workspace",
			State:              "Draft",
			PipelineRef:        pipelineRef,
			Title:              title,
			AcceptanceCriteria: criteria,
			ManifestYAML:       yamlText,
			ManifestJSON:       jsonText,
			Request:            req,
		}, http.StatusOK, "", nil
	}

	created, err := call.Workspace.Resource(factoryWorkItemsGVR).Create(ctx, &unstructured.Unstructured{Object: wiObj}, metav1.CreateOptions{})
	if err != nil {
		if isPlatformUnavailable(err) {
			return &createFollowupWorkItemResult{
				Available:          false,
				Created:            false,
				Reason:             fmt.Sprintf("Factory WorkItem creation is unavailable in this workspace: %s", unavailableReason(err)),
				State:              "Draft",
				PipelineRef:        pipelineRef,
				Title:              title,
				AcceptanceCriteria: criteria,
				ManifestYAML:       yamlText,
				ManifestJSON:       jsonText,
				Request:            req,
			}, http.StatusOK, "", nil
		}
		if isFactoryDraftSchemaLag(err) {
			return &createFollowupWorkItemResult{
				Available:          false,
				Created:            false,
				SchemaLag:          true,
				Reason:             fmt.Sprintf("Factory WorkItem CRD rejected state \"Draft\" (schema lag): %v", err),
				Remediation:        "This workspace's Factory WorkItem CRD does not yet permit spec.state: \"Draft\". Approvals never submits \"Active\" WorkItems automatically to avoid unintended autonomous runs. Upgrade Factory or apply this Draft manifest once updated.",
				State:              "Draft",
				PipelineRef:        pipelineRef,
				Title:              title,
				AcceptanceCriteria: criteria,
				ManifestYAML:       yamlText,
				ManifestJSON:       jsonText,
				Request:            req,
			}, http.StatusOK, "", nil
		}
		st, code, msg := mapUpstreamError(err)
		return nil, st, code, errors.New(msg)
	}

	createdName := created.GetName()
	if createdName == "" {
		createdName = wiName
	}

	reqCopy := req.DeepCopy()
	if reqCopy.Annotations == nil {
		reqCopy.Annotations = map[string]string{}
	}
	reqCopy.Annotations[annotationFactoryWorkItem] = createdName
	reqCopy.Annotations[annotationFactoryPipeline] = pipelineRef
	if updated, uErr := updateRequestObj(ctx, call, reqCopy); uErr == nil {
		reqCopy = updated
	}

	return &createFollowupWorkItemResult{
		Available:          true,
		Created:            true,
		WorkItem:           createdName,
		PipelineRef:        pipelineRef,
		State:              "Draft",
		Title:              title,
		AcceptanceCriteria: criteria,
		ManifestYAML:       yamlText,
		ManifestJSON:       jsonText,
		Request:            reqCopy,
	}, http.StatusOK, "", nil
}
