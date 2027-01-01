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
	"strconv"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	sigsyaml "sigs.k8s.io/yaml"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/feedback-board/feedback"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const (
	defaultWorksuiteLibrary = "default"
	integrationProbeTimeout = 5 * time.Second
)

// Optional platform add-on GVRs. Every call against these MUST degrade
// gracefully via isOptionalAPIUnavailable when unbound or forbidden.
var (
	factoryPipesGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "pipelines"}
	factoryItemsGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "workitems"}
	plannerBoardsGV = schema.GroupVersionResource{Group: "planner.providers.railgrid.ai", Version: "v1alpha1", Resource: "boards"}
	plannerIssuesGV = schema.GroupVersionResource{Group: "planner.providers.railgrid.ai", Version: "v1alpha1", Resource: "issues"}
	worksuiteDocsGV = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibsGV = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}
	codeReposGVR    = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePRsGVR      = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}
	agentsGVR       = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentRunsGVR    = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}
)

// verbCaller allows unit tests to stub Worksuite verbcall transport cleanly.
type verbCaller func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error

var callVerb verbCaller = verbcall.Call

// IntegrationResource is a compact summary of a resource from an optional platform add-on.
type IntegrationResource struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName,omitempty"`
	Kind        string            `json:"kind,omitempty"`
	Subtitle    string            `json:"subtitle,omitempty"`
	Status      string            `json:"status,omitempty"`
	URL         string            `json:"url,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// IntegrationStatus describes live availability of one optional platform add-on.
type IntegrationStatus struct {
	Addon          string                `json:"addon"`
	Group          string                `json:"group"`
	Available      bool                  `json:"available"`
	Count          int                   `json:"count"`
	SecondaryCount int                   `json:"secondaryCount,omitempty"`
	Reason         string                `json:"reason,omitempty"`
	Items          []IntegrationResource `json:"items"`
	Secondary      []IntegrationResource `json:"secondary,omitempty"`
}

// IntegrationsResponse is returned by GET /integrations and get_integrations.
type IntegrationsResponse struct {
	Order        []string                     `json:"order"`
	Integrations map[string]IntegrationStatus `json:"integrations"`
}

// CreatePRDDocInput configures publishing a FeatureRequest PRD to Worksuite.
type CreatePRDDocInput struct {
	Title       string `json:"title,omitempty"`
	LibraryName string `json:"libraryName,omitempty"`
	Notes       string `json:"notes,omitempty"`
}

// CreatedDocRef identifies a created Worksuite Document.
type CreatedDocRef struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	UID   string `json:"uid,omitempty"`
}

// WorksuitePRDResult is returned by POST featurerequests/{name}/create-prd-doc.
type WorksuitePRDResult struct {
	Available       bool           `json:"available"`
	Created         bool           `json:"created"`
	Library         string         `json:"library"`
	Title           string         `json:"title"`
	Document        *CreatedDocRef `json:"document,omitempty"`
	PreviewMarkdown string         `json:"previewMarkdown"`
	Reason          string         `json:"reason,omitempty"`
	Message         string         `json:"message"`
}

// PromoteFactoryInput configures promoting a FeatureRequest to a Draft Factory WorkItem.
type PromoteFactoryInput struct {
	PipelineRef        string   `json:"pipelineRef,omitempty"`
	Title              string   `json:"title,omitempty"`
	Notes              string   `json:"notes,omitempty"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
}

// PromoteFactoryResult is returned by POST featurerequests/{name}/promote-to-factory.
type PromoteFactoryResult struct {
	Available          bool     `json:"available"`
	Created            bool     `json:"created"`
	SchemaLag          bool     `json:"schemaLag,omitempty"`
	WorkItemRef        string   `json:"workItemRef,omitempty"`
	PipelineRef        string   `json:"pipelineRef,omitempty"`
	State              string   `json:"state"` // ALWAYS "Draft"
	Title              string   `json:"title"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
	ManifestYAML       string   `json:"manifestYAML,omitempty"`
	ManifestJSON       string   `json:"manifestJSON,omitempty"`
	Remediation        string   `json:"remediation,omitempty"`
	Reason             string   `json:"reason,omitempty"`
	Message            string   `json:"message"`
}

// isOptionalAPIUnavailable treats absent CRDs, unbound APIs, and missing RBAC
// grants on optional platform add-ons as cleanly unavailable rather than HTTP 500.
func isOptionalAPIUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsUnauthorized(err) ||
		apierrors.IsMethodNotSupported(err) ||
		meta.IsNoMatchError(err) ||
		discovery.IsGroupDiscoveryFailedError(err) {
		return true
	}
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		if vcErr.Status == http.StatusNotFound ||
			vcErr.Status == http.StatusForbidden ||
			vcErr.Status == http.StatusUnauthorized ||
			vcErr.Status == http.StatusMethodNotAllowed {
			return true
		}
		code := strings.ToLower(vcErr.Code)
		if strings.Contains(code, "not_found") ||
			strings.Contains(code, "notfound") ||
			strings.Contains(code, "forbidden") ||
			strings.Contains(code, "unauthorized") ||
			strings.Contains(code, "denied") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"could not find the requested resource",
		"the server could not find the requested resource",
		"no matches for kind",
		"is forbidden",
		"http 401",
		"http 403",
		"http 404",
		"http 405",
		"not found",
		"no client config",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func unavailableReason(err error) string {
	if err == nil {
		return "not bound in this workspace"
	}
	if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
		return "permission denied in this workspace"
	}
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		if vcErr.Status == http.StatusForbidden || vcErr.Status == http.StatusUnauthorized {
			return "permission denied in this workspace"
		}
		if strings.TrimSpace(vcErr.Message) != "" {
			return vcErr.Message
		}
	}
	return "not bound or unavailable in this workspace"
}

func listOptional(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource) (*unstructured.UnstructuredList, bool, error) {
	if call.Workspace == nil {
		return nil, false, errors.New("workspace client unavailable")
	}
	ul, err := call.Workspace.Resource(gvr).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		return nil, false, err
	}
	return ul, true, nil
}

func probeIntegrations(ctx context.Context, call addon.Call) IntegrationsResponse {
	order := []string{"worksuite", "factory", "planner", "code", "agents"}
	results := make(map[string]IntegrationStatus, len(order))
	var mu sync.Mutex
	var wg sync.WaitGroup

	run := func(key string, fn func(context.Context) IntegrationStatus) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, integrationProbeTimeout)
			defer cancel()
			st := fn(pCtx)
			mu.Lock()
			results[key] = st
			mu.Unlock()
		}()
	}

	run("worksuite", func(pCtx context.Context) IntegrationStatus { return probeWorksuite(pCtx, call) })
	run("factory", func(pCtx context.Context) IntegrationStatus { return probeFactory(pCtx, call) })
	run("planner", func(pCtx context.Context) IntegrationStatus { return probePlanner(pCtx, call) })
	run("code", func(pCtx context.Context) IntegrationStatus { return probeCode(pCtx, call) })
	run("agents", func(pCtx context.Context) IntegrationStatus { return probeAgents(pCtx, call) })

	wg.Wait()
	return IntegrationsResponse{Order: order, Integrations: results}
}

func probeWorksuite(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "worksuite", Group: worksuiteDocsGV.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	docs, ok, err := listOptional(ctx, call, worksuiteDocsGV)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(docs.Items)
	for _, item := range docs.Items {
		title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
		if title == "" {
			title = item.GetName()
		}
		if len(st.Items) < 12 {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: title,
				Kind:        "Document",
			})
		}
	}
	if libs, libOK, _ := listOptional(ctx, call, worksuiteLibsGV); libOK {
		st.SecondaryCount = len(libs.Items)
		for _, item := range libs.Items {
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: item.GetName(),
				Kind:        "DocumentLibrary",
			})
		}
	}
	return st
}

func probeFactory(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "factory", Group: factoryPipesGVR.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	pipes, ok, err := listOptional(ctx, call, factoryPipesGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(pipes.Items)
	for _, item := range pipes.Items {
		dn, _, _ := unstructured.NestedString(item.Object, "spec", "displayName")
		if dn == "" {
			dn = item.GetName()
		}
		repoRef, _, _ := unstructured.NestedString(item.Object, "spec", "repositoryRef")
		ready, _, _ := unstructured.NestedBool(item.Object, "status", "ready")
		status := "NotReady"
		if ready {
			status = "Ready"
		}
		if len(st.Items) < 12 {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: dn,
				Kind:        "Pipeline",
				Subtitle:    repoRef,
				Status:      status,
				Meta:        map[string]string{"repositoryRef": repoRef},
			})
		}
	}
	sort.Slice(st.Items, func(i, j int) bool { return st.Items[i].Name < st.Items[j].Name })

	if items, itemOK, _ := listOptional(ctx, call, factoryItemsGVR); itemOK {
		st.SecondaryCount = len(items.Items)
		for _, item := range items.Items {
			title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
			pipeRef, _, _ := unstructured.NestedString(item.Object, "spec", "pipelineRef")
			state, _, _ := unstructured.NestedString(item.Object, "spec", "state")
			phase, _, _ := unstructured.NestedString(item.Object, "status", "phase")
			if phase == "" {
				phase = state
			}
			prURL, _, _ := unstructured.NestedString(item.Object, "status", "pullRequest", "url")
			if len(st.Secondary) < 20 {
				st.Secondary = append(st.Secondary, IntegrationResource{
					Name:        item.GetName(),
					DisplayName: title,
					Kind:        "WorkItem",
					Subtitle:    pipeRef,
					Status:      phase,
					URL:         prURL,
					Meta: map[string]string{
						"pipelineRef": pipeRef,
						"state":       state,
					},
				})
			}
		}
	}
	return st
}

func probePlanner(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "planner", Group: plannerBoardsGV.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	boards, ok, err := listOptional(ctx, call, plannerBoardsGV)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(boards.Items)
	for _, item := range boards.Items {
		name, _, _ := unstructured.NestedString(item.Object, "status", "name")
		if name == "" {
			name = item.GetName()
		}
		key, _, _ := unstructured.NestedString(item.Object, "status", "key")
		ready, _, _ := unstructured.NestedBool(item.Object, "status", "ready")
		status := "Syncing"
		if ready {
			status = "Ready"
		}
		if len(st.Items) < 12 {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: name,
				Kind:        "Board",
				Subtitle:    key,
				Status:      status,
			})
		}
	}
	if issues, issOK, _ := listOptional(ctx, call, plannerIssuesGV); issOK {
		st.SecondaryCount = len(issues.Items)
		for _, item := range issues.Items {
			title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
			key, _, _ := unstructured.NestedString(item.Object, "spec", "source", "key")
			board, _, _ := unstructured.NestedString(item.Object, "spec", "board")
			statusCat, _, _ := unstructured.NestedString(item.Object, "spec", "statusCategory")
			url, _, _ := unstructured.NestedString(item.Object, "spec", "source", "url")
			labels, _, _ := unstructured.NestedStringSlice(item.Object, "spec", "labels")
			if len(st.Secondary) < 30 {
				st.Secondary = append(st.Secondary, IntegrationResource{
					Name:        item.GetName(),
					DisplayName: title,
					Kind:        "Issue",
					Subtitle:    key,
					Status:      statusCat,
					URL:         url,
					Meta: map[string]string{
						"key":    key,
						"board":  board,
						"labels": strings.Join(labels, ","),
					},
				})
			}
		}
	}
	return st
}

func probeCode(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "code", Group: codeReposGVR.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	repos, ok, err := listOptional(ctx, call, codeReposGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(repos.Items)
	for _, item := range repos.Items {
		repoName, _, _ := unstructured.NestedString(item.Object, "spec", "name")
		owner, _, _ := unstructured.NestedString(item.Object, "spec", "owner")
		branch, _, _ := unstructured.NestedString(item.Object, "spec", "defaultBranch")
		desc, _, _ := unstructured.NestedString(item.Object, "spec", "description")
		if branch == "" {
			branch = "main"
		}
		display := item.GetName()
		if owner != "" && repoName != "" {
			display = owner + "/" + repoName
		} else if repoName != "" {
			display = repoName
		}
		if len(st.Items) < 12 {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: display,
				Kind:        "Repository",
				Subtitle:    desc,
				Meta: map[string]string{
					"defaultBranch": branch,
					"repoName":      repoName,
					"owner":         owner,
				},
			})
		}
	}
	sort.Slice(st.Items, func(i, j int) bool { return st.Items[i].Name < st.Items[j].Name })

	if prs, prOK, _ := listOptional(ctx, call, codePRsGVR); prOK {
		st.SecondaryCount = len(prs.Items)
		for _, item := range prs.Items {
			title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
			repoRef, _, _ := unstructured.NestedString(item.Object, "spec", "repositoryRef")
			branch, _, _ := unstructured.NestedString(item.Object, "spec", "branch")
			prState, _, _ := unstructured.NestedString(item.Object, "status", "phase")
			if prState == "" {
				prState, _, _ = unstructured.NestedString(item.Object, "status", "state")
			}
			if prState == "" {
				prState = "open"
			}
			prURL, _, _ := unstructured.NestedString(item.Object, "status", "htmlURL")
			if prURL == "" {
				prURL, _, _ = unstructured.NestedString(item.Object, "status", "url")
			}
			num, _, _ := unstructured.NestedInt64(item.Object, "status", "number")
			if num == 0 {
				num, _, _ = unstructured.NestedInt64(item.Object, "spec", "number")
			}
			if len(st.Secondary) < 30 {
				st.Secondary = append(st.Secondary, IntegrationResource{
					Name:        item.GetName(),
					DisplayName: title,
					Kind:        "PullRequest",
					Subtitle:    branch,
					Status:      prState,
					URL:         prURL,
					Meta: map[string]string{
						"repositoryRef": repoRef,
						"branch":        branch,
						"number":        strconv.FormatInt(num, 10),
					},
				})
			}
		}
	}
	return st
}

func probeAgents(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "agents", Group: agentsGVR.Group, Items: []IntegrationResource{}}
	ags, ok, err := listOptional(ctx, call, agentsGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(ags.Items)
	for _, item := range ags.Items {
		dn, _, _ := unstructured.NestedString(item.Object, "spec", "displayName")
		if dn == "" {
			dn = item.GetName()
		}
		desc, _, _ := unstructured.NestedString(item.Object, "spec", "description")
		rt, _, _ := unstructured.NestedString(item.Object, "spec", "runtime", "type")
		if len(st.Items) < 12 {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: dn,
				Kind:        "Agent",
				Subtitle:    desc,
				Status:      rt,
			})
		}
	}
	if runs, rOK, _ := listOptional(ctx, call, agentRunsGVR); rOK {
		st.SecondaryCount = len(runs.Items)
	}
	return st
}

func buildPRDMarkdown(fr *feedbackv1alpha1.FeatureRequest, st feedback.RequestStats, votes []feedback.Vote, comments []feedback.Comment, notes string) string {
	var b strings.Builder
	title := strings.TrimSpace(fr.Spec.Title)
	if title == "" {
		title = fr.Name
	}
	score := feedback.FormatPriorityScore(st.VoteCount, st.ImpactARRCents)
	arrDollars := float64(st.ImpactARRCents) / 100.0
	status := feedback.NormalizeStatus(fr.Spec.Status)

	fmt.Fprintf(&b, "# PRD: %s\n\n", title)
	fmt.Fprintf(&b, "> **Priority Score:** `%s` &middot; **Unique Votes:** `%d` &middot; **ARR Impact:** `$%.0f` &middot; **Stage:** `%s`\n\n", score, st.VoteCount, arrDollars, status)

	b.WriteString("## Overview\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Feature Request | `%s` |\n", fr.Name)
	fmt.Fprintf(&b, "| Board | `%s` |\n", fr.Spec.BoardRef)
	fmt.Fprintf(&b, "| Lifecycle Status | %s |\n", status)
	if fr.Spec.Category != "" {
		fmt.Fprintf(&b, "| Category | %s |\n", fr.Spec.Category)
	}
	if fr.Spec.TargetQuarter != "" {
		fmt.Fprintf(&b, "| Target Quarter | %s |\n", fr.Spec.TargetQuarter)
	}
	if len(fr.Spec.Tags) > 0 {
		fmt.Fprintf(&b, "| Tags | %s |\n", strings.Join(fr.Spec.Tags, ", "))
	}
	if fr.Spec.AuthorName != "" {
		fmt.Fprintf(&b, "| Requester | %s |\n", fr.Spec.AuthorName)
	}
	fmt.Fprintf(&b, "| Generated At | %s |\n\n", time.Now().UTC().Format(time.RFC3339))

	b.WriteString("## Problem Statement & Context\n\n")
	if desc := strings.TrimSpace(fr.Spec.Description); desc != "" {
		b.WriteString(desc + "\n\n")
	} else {
		b.WriteString("_No description provided on the source FeatureRequest._\n\n")
	}

	b.WriteString("## Customer Demand & ARR Impact\n\n")
	fmt.Fprintf(&b, "- **Priority formula:** `votes * 10 + sqrt(impactARRCents / 100000) * 5` = **%s**\n", score)
	fmt.Fprintf(&b, "- **Total deduplicated votes:** %d\n", st.VoteCount)
	fmt.Fprintf(&b, "- **Total represented ARR:** $%.0f\n\n", arrDollars)

	if len(votes) > 0 {
		b.WriteString("| Account / Voter | Email | ARR (USD) |\n| --- | --- | ---: |\n")
		limit := min(len(votes), 25)
		for _, v := range votes[:limit] {
			acct := strings.TrimSpace(v.AccountName)
			if acct == "" {
				acct = v.VoterID
			}
			email := strings.TrimSpace(v.VoterEmail)
			if email == "" {
				email = "-"
			}
			fmt.Fprintf(&b, "| %s | %s | $%.0f |\n", acct, email, float64(v.ARRCents)/100.0)
		}
		b.WriteString("\n")
	}

	if len(comments) > 0 {
		b.WriteString("## Customer & Team Discussion Highlights\n\n")
		limit := min(len(comments), 20)
		for _, c := range comments[:limit] {
			badge := ""
			if c.IsOfficial {
				badge = " _(Official Team)_"
			}
			fmt.Fprintf(&b, "- **%s%s:** %s\n", c.Author, badge, strings.ReplaceAll(strings.TrimSpace(c.Body), "\n", " "))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Proposed Scope & Acceptance Criteria\n\n")
	b.WriteString("- [ ] Core capability satisfies the primary customer workflow described above\n")
	b.WriteString("- [ ] Workspace RBAC and row-level isolation verified for all read/write paths\n")
	b.WriteString("- [ ] Observability, audit events, and graceful error handling included\n")
	b.WriteString("- [ ] Documentation and changelog announcement prepared prior to launch\n")

	if extra := strings.TrimSpace(notes); extra != "" {
		fmt.Fprintf(&b, "\n## Product Notes\n\n%s\n", extra)
	}
	return b.String()
}

// createWorksuitePRD publishes a PRD Markdown Document to Worksuite using the
// virtual `documentlibraries/default/create-document` verb directly (never
// pre-GETting `documentlibraries/default`).
func createWorksuitePRD(ctx context.Context, db *database.DB, call addon.Call, fr *feedbackv1alpha1.FeatureRequest, in CreatePRDDocInput) (WorksuitePRDResult, error) {
	var votes []feedback.Vote
	var comments []feedback.Comment
	st := feedback.RequestStats{
		VoteCount:      fr.Status.VoteCount,
		CommentCount:   fr.Status.CommentCount,
		ImpactARRCents: fr.Status.ImpactARRCents,
	}
	if db != nil {
		ws := db.Workspace(call.Cluster)
		votes, _ = feedback.ListVotes(ctx, ws, string(fr.UID), "")
		comments, _ = feedback.ListComments(ctx, ws, string(fr.UID), "")
		if live, err := feedback.StatsForRequest(ctx, ws, string(fr.UID)); err == nil {
			st = live
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("PRD: %s", fr.Spec.Title)
	}
	markdown := buildPRDMarkdown(fr, st, votes, comments, in.Notes)

	lib := strings.TrimSpace(in.LibraryName)
	if lib == "" {
		// Worksuite serves documentlibraries/default virtually when 0 CRs exist.
		// Never pre-GET documentlibraries/default.
		lib = defaultWorksuiteLibrary
	}

	res := WorksuitePRDResult{
		Library:         lib,
		Title:           title,
		PreviewMarkdown: markdown,
	}

	if call.Config == nil {
		res.Reason = "workspace verb client is not configured"
		res.Message = "Worksuite is not reachable from the add-on backend. Publish with your session, copy Markdown, or download .md below."
		return res, nil
	}

	docSlug := suffixedDNSName("prd-", fr.Name)
	payload := map[string]any{
		"name":     docSlug,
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
	if err := callVerb(ctx, call.Config, worksuiteLibsGV, lib, "create-document", payload, &out); err != nil {
		if isOptionalAPIUnavailable(err) {
			res.Reason = unavailableReason(err)
			res.Message = "Worksuite document creation is unavailable for the add-on identity. Try publishing with your session, copying Markdown, or downloading .md."
			return res, nil
		}
		return res, fmt.Errorf("worksuite create-document: %w", err)
	}

	res.Available = true
	res.Created = true
	if out.Document != nil {
		docName := out.Document.Name
		if docName == "" {
			docName = docSlug
		}
		docTitle := out.Document.Title
		if docTitle == "" {
			docTitle = title
		}
		res.Document = &CreatedDocRef{Name: docName, Title: docTitle, UID: out.Document.UID}
	} else {
		res.Document = &CreatedDocRef{Name: docSlug, Title: title}
	}
	res.Message = fmt.Sprintf("Published PRD to Worksuite document %s in library %s.", res.Document.Name, lib)
	return res, nil
}

func isFactoryDraftEnumRejection(err error) bool {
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

func formatManifests(obj map[string]any) (yamlText, jsonText string) {
	if rawJSON, err := json.MarshalIndent(obj, "", "  "); err == nil {
		jsonText = string(rawJSON)
	}
	if rawYAML, err := sigsyaml.Marshal(obj); err == nil {
		yamlText = string(rawYAML)
	}
	return yamlText, jsonText
}

// promoteRequestToFactory creates a STRICTLY Draft Factory WorkItem for a FeatureRequest.
// It NEVER submits spec.state: "Active".
func promoteRequestToFactory(ctx context.Context, db *database.DB, call addon.Call, fr *feedbackv1alpha1.FeatureRequest, in PromoteFactoryInput) (PromoteFactoryResult, error) {
	const forcedDraftState = "Draft"

	st := feedback.RequestStats{
		VoteCount:      fr.Status.VoteCount,
		CommentCount:   fr.Status.CommentCount,
		ImpactARRCents: fr.Status.ImpactARRCents,
	}
	if db != nil {
		ws := db.Workspace(call.Cluster)
		if live, err := feedback.StatsForRequest(ctx, ws, string(fr.UID)); err == nil {
			st = live
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = strings.TrimSpace(fr.Spec.Title)
	}
	if title == "" {
		title = fr.Name
	}
	if len(title) > 200 {
		title = title[:197] + "..."
	}

	criteria := make([]string, 0, 4)
	for _, c := range in.AcceptanceCriteria {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			criteria = append(criteria, trimmed)
		}
	}
	if len(criteria) == 0 {
		criteria = []string{
			fmt.Sprintf("Implements customer requirements captured in FeatureRequest `%s`", fr.Name),
			"Enforces workspace RBAC and tenant isolation on new endpoints and data",
			"Includes unit tests, type checks, and updated documentation",
		}
	}
	criteriaAny := make([]any, len(criteria))
	for i, c := range criteria {
		criteriaAny[i] = c
	}

	var desc strings.Builder
	fmt.Fprintf(&desc, "## Feature Request: %s\n\n", fr.Spec.Title)
	fmt.Fprintf(&desc, "- **Source:** `feedback.samples.railgrid.ai/FeatureRequest/%s`\n", fr.Name)
	fmt.Fprintf(&desc, "- **Board:** `%s`\n", fr.Spec.BoardRef)
	fmt.Fprintf(&desc, "- **Priority Score:** `%s` (%d votes, $%.0f ARR)\n", feedback.FormatPriorityScore(st.VoteCount, st.ImpactARRCents), st.VoteCount, float64(st.ImpactARRCents)/100.0)
	if fr.Spec.TargetQuarter != "" {
		fmt.Fprintf(&desc, "- **Target Quarter:** `%s`\n", fr.Spec.TargetQuarter)
	}
	if body := strings.TrimSpace(fr.Spec.Description); body != "" {
		fmt.Fprintf(&desc, "\n### Problem & Context\n%s\n", body)
	}
	if notes := strings.TrimSpace(in.Notes); notes != "" {
		fmt.Fprintf(&desc, "\n### Engineering Notes\n%s\n", notes)
	}

	pipelineRef := strings.TrimSpace(in.PipelineRef)
	pipes, pipesOK, pipesErr := listOptional(ctx, call, factoryPipesGVR)
	if pipesOK && pipelineRef == "" && len(pipes.Items) > 0 {
		names := make([]string, 0, len(pipes.Items))
		for _, p := range pipes.Items {
			names = append(names, p.GetName())
		}
		sort.Strings(names)
		pipelineRef = names[0]
	}

	placeholderPipeline := pipelineRef
	if placeholderPipeline == "" {
		placeholderPipeline = "<factory-pipeline-name>"
	}

	workItemName := suffixedDNSName("fb-", fr.Name)
	wi := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": factoryItemsGVR.Group + "/" + factoryItemsGVR.Version,
			"kind":       "WorkItem",
			"metadata": map[string]any{
				"name": workItemName,
			},
			"spec": map[string]any{
				"pipelineRef":        placeholderPipeline,
				"title":              title,
				"description":        desc.String(),
				"acceptanceCriteria": criteriaAny,
				"state":              forcedDraftState,
			},
		},
	}
	manifestYAML, manifestJSON := formatManifests(wi.Object)

	res := PromoteFactoryResult{
		PipelineRef:        pipelineRef,
		State:              forcedDraftState,
		Title:              title,
		AcceptanceCriteria: criteria,
		ManifestYAML:       manifestYAML,
		ManifestJSON:       manifestJSON,
	}

	if !pipesOK {
		if isOptionalAPIUnavailable(pipesErr) || call.Workspace == nil {
			res.Available = false
			res.Reason = unavailableReason(pipesErr)
			res.Message = "Factory is not bound or accessible in this workspace. Copy the Draft WorkItem manifest below to apply later."
			return res, nil
		}
		return res, fmt.Errorf("listing factory pipelines: %w", pipesErr)
	}

	if pipelineRef == "" {
		res.Available = true
		res.Reason = "no Factory Pipeline exists in this workspace"
		res.Message = "Factory is connected, but no Pipelines exist yet. Create a Pipeline or copy the Draft manifest below."
		return res, nil
	}

	created, err := call.Workspace.Resource(factoryItemsGVR).Create(ctx, wi, metav1.CreateOptions{})
	if err != nil {
		if isOptionalAPIUnavailable(err) {
			res.Available = false
			res.Reason = unavailableReason(err)
			res.Message = "Factory WorkItem creation is unavailable in this workspace. Copy the Draft manifest below."
			return res, nil
		}
		if isFactoryDraftEnumRejection(err) {
			res.Available = false
			res.SchemaLag = true
			res.Reason = "cluster Factory WorkItem CRD rejected state: \"Draft\""
			res.Remediation = "This cluster's Factory WorkItem CRD does not yet allow state: \"Draft\". To prevent unintended autonomous PR execution, feedback-board never submits state: \"Active\". Upgrade Factory or apply the Draft manifest below once updated."
			res.Message = "Factory CRD rejected state: \"Draft\" (schema lag). Ready-to-copy Draft YAML/JSON manifest is available below."
			return res, nil
		}
		return res, fmt.Errorf("creating Draft Factory WorkItem: %w", err)
	}

	createdName := created.GetName()
	if createdName == "" {
		createdName = workItemName
	}
	res.Available = true
	res.Created = true
	res.WorkItemRef = createdName
	res.Message = fmt.Sprintf("Created Draft Factory WorkItem %s on pipeline %s.", createdName, pipelineRef)
	return res, nil
}

func suffixedDNSName(prefix, name string) string {
	base := sanitizeDNSName(prefix+name, 54)
	return base + "-" + shortRandHex(4)
}

func sanitizeDNSName(raw string, maxLen int) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(raw) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= maxLen {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "item-" + shortRandHex(4)
	}
	return s
}

func shortRandHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
