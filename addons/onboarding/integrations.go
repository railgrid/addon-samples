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
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

// Platform integration GVRs declared as optional Uses in main.go.
var (
	infraTemplatesGVR = schema.GroupVersionResource{Group: "infrastructure.railgrid.ai", Version: "v1alpha1", Resource: "templates"}
	infraInstancesGVR = schema.GroupVersionResource{Group: "infrastructure.railgrid.ai", Version: "v1alpha1", Resource: "instances"}

	codeRepositoriesGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePullRequestsGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}

	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}

	plannerBoardsGVR = schema.GroupVersionResource{Group: "planner.providers.railgrid.ai", Version: "v1alpha1", Resource: "boards"}
	plannerIssuesGVR = schema.GroupVersionResource{Group: "planner.providers.railgrid.ai", Version: "v1alpha1", Resource: "issues"}

	agentsAgentsGVR = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentsRunsGVR   = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}
)

const maxIntegrationItems = 50

// isIntegrationUnavailable returns true when an optional platform API is absent,
// unbound, forbidden, or unsupported so handlers degrade cleanly with
// available: false instead of HTTP 500.
func isIntegrationUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsMethodNotSupported(err) ||
		apierrors.IsUnauthorized(err) ||
		meta.IsNoMatchError(err) {
		return true
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		if ve.Status == http.StatusNotFound ||
			ve.Status == http.StatusForbidden ||
			ve.Status == http.StatusMethodNotAllowed ||
			ve.Status == http.StatusUnauthorized ||
			ve.Code == "NotFound" ||
			ve.Code == "Forbidden" {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "the server could not find the requested resource") ||
		strings.Contains(msg, "no matches for kind") ||
		strings.Contains(msg, "forbidden") ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "http 403")
}

func nestedString(obj map[string]any, fields ...string) string {
	val, found, err := unstructured.NestedString(obj, fields...)
	if err != nil || !found {
		return ""
	}
	return val
}

func nestedStringSlice(obj map[string]any, fields ...string) []string {
	val, found, err := unstructured.NestedStringSlice(obj, fields...)
	if err != nil || !found {
		return nil
	}
	return val
}

func summarizeConditionReady(obj map[string]any) string {
	conds, found, err := unstructured.NestedSlice(obj, "status", "conditions")
	if err != nil || !found {
		return ""
	}
	for _, raw := range conds {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := m["type"].(string); t == "Ready" {
			s, _ := m["status"].(string)
			r, _ := m["reason"].(string)
			if s == "True" {
				return "Ready"
			}
			if r != "" {
				return r
			}
			return s
		}
	}
	return ""
}

func listOptional(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource) (*unstructured.UnstructuredList, bool, error) {
	if call.Workspace == nil {
		return nil, false, nil
	}
	list, err := call.Workspace.Resource(gvr).List(ctx, metav1.ListOptions{})
	if err != nil {
		if isIntegrationUnavailable(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return list, true, nil
}

func buildIntegrations(ctx context.Context, call addon.Call) map[string]any {
	return map[string]any{
		"infrastructure": probeInfrastructure(ctx, call),
		"code":           probeCode(ctx, call),
		"worksuite":      probeWorksuite(ctx, call),
		"planner":        probePlanner(ctx, call),
		"agents":         probeAgents(ctx, call),
	}
}

func probeInfrastructure(ctx context.Context, call addon.Call) map[string]any {
	tplList, tplOK, tplErr := listOptional(ctx, call, infraTemplatesGVR)
	instList, instOK, instErr := listOptional(ctx, call, infraInstancesGVR)
	if !tplOK && !instOK {
		reason := "Infrastructure add-on is not bound in this workspace."
		if tplErr != nil {
			reason = tplErr.Error()
		} else if instErr != nil {
			reason = instErr.Error()
		}
		return map[string]any{
			"available":     false,
			"reason":        reason,
			"templateCount": 0,
			"instanceCount": 0,
			"templates":     []map[string]any{},
			"instances":     []map[string]any{},
		}
	}
	templates := make([]map[string]any, 0)
	tplCount := 0
	if tplList != nil {
		tplCount = len(tplList.Items)
		for i, item := range tplList.Items {
			if i >= maxIntegrationItems {
				break
			}
			display := nestedString(item.Object, "spec", "displayName")
			if display == "" {
				display = item.GetName()
			}
			templates = append(templates, map[string]any{
				"name":        item.GetName(),
				"displayName": display,
				"description": nestedString(item.Object, "spec", "description"),
				"category":    nestedString(item.Object, "spec", "category"),
			})
		}
	}
	instances := make([]map[string]any, 0)
	instCount := 0
	if instList != nil {
		instCount = len(instList.Items)
		for i, item := range instList.Items {
			if i >= maxIntegrationItems {
				break
			}
			status := summarizeConditionReady(item.Object)
			if status == "" {
				status = nestedString(item.Object, "status", "phase")
			}
			instances = append(instances, map[string]any{
				"name":     item.GetName(),
				"template": nestedString(item.Object, "spec", "template"),
				"status":   status,
				"url":      nestedString(item.Object, "status", "url"),
			})
		}
	}
	return map[string]any{
		"available":     true,
		"templateCount": tplCount,
		"instanceCount": instCount,
		"templates":     templates,
		"instances":     instances,
	}
}

func probeCode(ctx context.Context, call addon.Call) map[string]any {
	repoList, repoOK, repoErr := listOptional(ctx, call, codeRepositoriesGVR)
	prList, prOK, prErr := listOptional(ctx, call, codePullRequestsGVR)
	if !repoOK && !prOK {
		reason := "Code add-on is not bound in this workspace."
		if repoErr != nil {
			reason = repoErr.Error()
		} else if prErr != nil {
			reason = prErr.Error()
		}
		return map[string]any{
			"available":        false,
			"reason":           reason,
			"repositoryCount":  0,
			"pullRequestCount": 0,
			"repositories":     []map[string]any{},
			"pullRequests":     []map[string]any{},
		}
	}
	repos := make([]map[string]any, 0)
	repoCount := 0
	if repoList != nil {
		repoCount = len(repoList.Items)
		for i, item := range repoList.Items {
			if i >= maxIntegrationItems {
				break
			}
			repos = append(repos, map[string]any{
				"name":          item.GetName(),
				"displayName":   firstNonEmpty(nestedString(item.Object, "spec", "displayName"), nestedString(item.Object, "spec", "repo"), item.GetName()),
				"defaultBranch": firstNonEmpty(nestedString(item.Object, "spec", "defaultBranch"), nestedString(item.Object, "status", "defaultBranch"), "main"),
				"url":           firstNonEmpty(nestedString(item.Object, "spec", "url"), nestedString(item.Object, "status", "webURL")),
				"status":        summarizeConditionReady(item.Object),
			})
		}
	}
	prs := make([]map[string]any, 0)
	prCount := 0
	if prList != nil {
		prCount = len(prList.Items)
		for i, item := range prList.Items {
			if i >= maxIntegrationItems {
				break
			}
			prs = append(prs, map[string]any{
				"name":       item.GetName(),
				"title":      firstNonEmpty(nestedString(item.Object, "spec", "title"), item.GetName()),
				"repository": firstNonEmpty(nestedString(item.Object, "spec", "repositoryRef"), nestedString(item.Object, "spec", "repository")),
				"state":      firstNonEmpty(nestedString(item.Object, "spec", "state"), nestedString(item.Object, "status", "phase"), nestedString(item.Object, "status", "state"), "open"),
				"author":     firstNonEmpty(nestedString(item.Object, "spec", "author"), nestedString(item.Object, "status", "author")),
				"url":        firstNonEmpty(nestedString(item.Object, "spec", "url"), nestedString(item.Object, "status", "htmlURL"), nestedString(item.Object, "status", "url")),
			})
		}
	}
	return map[string]any{
		"available":        true,
		"repositoryCount":  repoCount,
		"pullRequestCount": prCount,
		"repositories":     repos,
		"pullRequests":     prs,
	}
}

func probeWorksuite(ctx context.Context, call addon.Call) map[string]any {
	docList, docOK, docErr := listOptional(ctx, call, worksuiteDocumentsGVR)
	libList, libOK, _ := listOptional(ctx, call, worksuiteLibrariesGVR)
	if !docOK && !libOK {
		reason := "Worksuite add-on is not bound in this workspace."
		if docErr != nil {
			reason = docErr.Error()
		}
		return map[string]any{
			"available":     false,
			"reason":        reason,
			"documentCount": 0,
			"libraryCount":  0,
			"libraries":     []map[string]any{},
			"documents":     []map[string]any{},
		}
	}
	libraries := make([]map[string]any, 0)
	libCount := 0
	if libList != nil {
		libCount = len(libList.Items)
		for i, item := range libList.Items {
			if i >= maxIntegrationItems {
				break
			}
			libraries = append(libraries, map[string]any{
				"name":        item.GetName(),
				"displayName": firstNonEmpty(nestedString(item.Object, "spec", "displayName"), item.GetName()),
			})
		}
	}
	// Note: Worksuite serves documentlibraries/default virtually when 0 DocumentLibrary CRs exist.
	if len(libraries) == 0 {
		libraries = append(libraries, map[string]any{
			"name":        "default",
			"displayName": "Default Library",
		})
	}
	docs := make([]map[string]any, 0)
	docCount := 0
	if docList != nil {
		docCount = len(docList.Items)
		for i, item := range docList.Items {
			if i >= maxIntegrationItems {
				break
			}
			docs = append(docs, map[string]any{
				"name":  item.GetName(),
				"title": firstNonEmpty(nestedString(item.Object, "spec", "title"), item.GetName()),
			})
		}
	}
	return map[string]any{
		"available":     true,
		"documentCount": docCount,
		"libraryCount":  libCount,
		"libraries":     libraries,
		"documents":     docs,
	}
}

func probePlanner(ctx context.Context, call addon.Call) map[string]any {
	boardList, boardOK, boardErr := listOptional(ctx, call, plannerBoardsGVR)
	issueList, issueOK, issueErr := listOptional(ctx, call, plannerIssuesGVR)
	if !boardOK && !issueOK {
		reason := "Planner add-on is not bound in this workspace."
		if boardErr != nil {
			reason = boardErr.Error()
		} else if issueErr != nil {
			reason = issueErr.Error()
		}
		return map[string]any{
			"available":  false,
			"reason":     reason,
			"boardCount": 0,
			"issueCount": 0,
			"boards":     []map[string]any{},
			"issues":     []map[string]any{},
		}
	}
	boards := make([]map[string]any, 0)
	boardCount := 0
	if boardList != nil {
		boardCount = len(boardList.Items)
		for i, item := range boardList.Items {
			if i >= maxIntegrationItems {
				break
			}
			boards = append(boards, map[string]any{
				"name":        item.GetName(),
				"displayName": firstNonEmpty(nestedString(item.Object, "spec", "displayName"), nestedString(item.Object, "spec", "title"), item.GetName()),
			})
		}
	}
	issues := make([]map[string]any, 0)
	issueCount := 0
	if issueList != nil {
		issueCount = len(issueList.Items)
		for i, item := range issueList.Items {
			if i >= maxIntegrationItems {
				break
			}
			issues = append(issues, map[string]any{
				"name":   item.GetName(),
				"title":  firstNonEmpty(nestedString(item.Object, "spec", "title"), item.GetName()),
				"status": firstNonEmpty(nestedString(item.Object, "spec", "status"), nestedString(item.Object, "status", "phase")),
				"board":  nestedString(item.Object, "spec", "boardRef"),
			})
		}
	}
	return map[string]any{
		"available":  true,
		"boardCount": boardCount,
		"issueCount": issueCount,
		"boards":     boards,
		"issues":     issues,
	}
}

func probeAgents(ctx context.Context, call addon.Call) map[string]any {
	agentList, ok, err := listOptional(ctx, call, agentsAgentsGVR)
	if !ok {
		reason := "Agents add-on is not bound in this workspace."
		if err != nil {
			reason = err.Error()
		}
		return map[string]any{
			"available":  false,
			"reason":     reason,
			"agentCount": 0,
			"agents":     []map[string]any{},
		}
	}
	items := make([]map[string]any, 0)
	count := 0
	if agentList != nil {
		count = len(agentList.Items)
		for i, item := range agentList.Items {
			if i >= maxIntegrationItems {
				break
			}
			items = append(items, map[string]any{
				"name":        item.GetName(),
				"displayName": firstNonEmpty(nestedString(item.Object, "spec", "displayName"), item.GetName()),
				"description": nestedString(item.Object, "spec", "description"),
				"tags":        nestedStringSlice(item.Object, "spec", "skillTags"),
			})
		}
	}
	return map[string]any{
		"available":  true,
		"agentCount": count,
		"agents":     items,
	}
}

// discoverWorksuiteLibrary returns the requested library name, or discovers the
// first existing DocumentLibrary CR, or falls back to Worksuite's virtual
// "default" library without pre-checking GET documentlibraries/default.
func discoverWorksuiteLibrary(ctx context.Context, call addon.Call, requested string) string {
	if lib := strings.TrimSpace(requested); lib != "" {
		return lib
	}
	if libList, ok, _ := listOptional(ctx, call, worksuiteLibrariesGVR); ok && libList != nil && len(libList.Items) > 0 {
		return libList.Items[0].GetName()
	}
	return "default"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func buildWelcomeMarkdown(journeyName, subjectName, kind, department, planName, startDate, targetDate, managerEmail, buddyEmail, health string, metricsProgressBps int64, phases []phaseGroup, customNotes string) string {
	var b strings.Builder
	pct := fmt.Sprintf("%.1f%%", float64(metricsProgressBps)/100.0)
	if metricsProgressBps%100 == 0 {
		pct = fmt.Sprintf("%d%%", metricsProgressBps/100)
	}
	fmt.Fprintf(&b, "# Welcome Packet & 30-60-90 Day Plan: %s\n\n", subjectName)
	fmt.Fprintf(&b, "> **Journey:** `%s` · **Track:** %s · **Playbook:** `%s`\n\n", journeyName, kind, planName)
	b.WriteString("## Overview\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Subject | %s |\n", subjectName)
	if department != "" {
		fmt.Fprintf(&b, "| Department / Segment | %s |\n", department)
	}
	fmt.Fprintf(&b, "| Start Date | %s |\n", startDate)
	if targetDate != "" {
		fmt.Fprintf(&b, "| Target Date | %s |\n", targetDate)
	}
	if managerEmail != "" {
		fmt.Fprintf(&b, "| Manager / Owner | %s |\n", managerEmail)
	}
	if buddyEmail != "" {
		fmt.Fprintf(&b, "| Buddy / Implementation Lead | %s |\n", buddyEmail)
	}
	fmt.Fprintf(&b, "| Health Status | %s |\n", strings.ReplaceAll(health, "_", " "))
	fmt.Fprintf(&b, "| Overall Progress | %s |\n\n", pct)

	if strings.TrimSpace(customNotes) != "" {
		b.WriteString("## Welcome Note\n\n")
		b.WriteString(strings.TrimSpace(customNotes))
		b.WriteString("\n\n")
	}

	b.WriteString("## Phased Onboarding Checklist\n\n")
	for _, p := range phases {
		if len(p.Tasks) == 0 {
			continue
		}
		fmt.Fprintf(&b, "### %s (%d/%d done)\n\n", p.Label, p.CompletedTasks+p.SkippedTasks, p.TotalTasks)
		b.WriteString("| Status | Task | Owner | Due | Required |\n| --- | --- | --- | --- | --- |\n")
		for _, t := range p.Tasks {
			marker := "[ ]"
			switch t.Status {
			case "completed":
				marker = "[x]"
			case "skipped":
				marker = "[-]"
			case "in_progress":
				marker = "[~]"
			}
			req := "Optional"
			if t.Required {
				req = "Required"
			}
			owner := t.OwnerRole
			if t.AssigneeEmail != "" {
				owner = fmt.Sprintf("%s (%s)", t.OwnerRole, t.AssigneeEmail)
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s |\n", marker, t.Title, owner, t.DueDate, req)
		}
		b.WriteString("\n")
	}
	b.WriteString("---\n_Generated by Railgrid Onboarding._\n")
	return b.String()
}
