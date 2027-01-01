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
	"strconv"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"

	changelogv1alpha1 "github.com/railgrid/addon-samples/addons/changelog/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/changelog/changelog"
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
	codeReposGVR    = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePRsGVR      = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}
	factoryPipesGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "pipelines"}
	factoryItemsGVR = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "workitems"}
	worksuiteDocsGV = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibsGV = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}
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

// AnnouncementDocInput configures publishing a Launch Announcement Document to Worksuite.
type AnnouncementDocInput struct {
	Title       string   `json:"title,omitempty"`
	LibraryName string   `json:"libraryName,omitempty"`
	Notes       string   `json:"notes,omitempty"`
	LinkedPRs   []string `json:"linkedPRs,omitempty"`
}

// CreatedDocRef identifies a created Worksuite Document.
type CreatedDocRef struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	UID   string `json:"uid,omitempty"`
}

// AnnouncementDocResult is returned by POST releasenotes/{name}/publish-announcement-doc.
type AnnouncementDocResult struct {
	Available       bool           `json:"available"`
	Created         bool           `json:"created"`
	Library         string         `json:"library"`
	Title           string         `json:"title"`
	Document        *CreatedDocRef `json:"document,omitempty"`
	PreviewMarkdown string         `json:"previewMarkdown"`
	Reason          string         `json:"reason,omitempty"`
	Message         string         `json:"message"`
}

// PullRequestDraftItem is a normalized PR summary from code.railgrid.ai.
type PullRequestDraftItem struct {
	Name          string `json:"name"`
	Title         string `json:"title"`
	RepositoryRef string `json:"repositoryRef,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Number        string `json:"number,omitempty"`
	Author        string `json:"author,omitempty"`
	Status        string `json:"status,omitempty"`
	URL           string `json:"url,omitempty"`
	Body          string `json:"body,omitempty"`
}

// DraftFromPRsInput configures generating a ReleaseNote draft from workspace PullRequests.
type DraftFromPRsInput struct {
	Name           string   `json:"name,omitempty"`
	Title          string   `json:"title,omitempty"`
	Version        string   `json:"version,omitempty"`
	ProductAreaRef string   `json:"productAreaRef,omitempty"`
	Audience       string   `json:"audience,omitempty"`
	PRNames        []string `json:"prNames,omitempty"`
	DryRun         bool     `json:"dryRun,omitempty"`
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
		"workspace client unavailable",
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
	if strings.Contains(strings.ToLower(err.Error()), "workspace client unavailable") {
		return "workspace client unavailable"
	}
	return "not bound or unavailable in this workspace"
}

func mayAccessSubresource(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, subresource, name, verb string) error {
	allowed, err := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:       gvr.Group,
		Version:     gvr.Version,
		Resource:    gvr.Resource,
		Subresource: subresource,
		Name:        name,
		Verb:        verb,
	})
	if err != nil {
		return fmt.Errorf("asking whether you may %s %s/%s failed: %w", verb, gvr.Resource, subresource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s/%s %q in this workspace", verb, gvr.Resource, subresource, name)
	}
	return nil
}

func listOptional(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource) (*unstructured.UnstructuredList, bool, error) {
	if call.Workspace == nil {
		return nil, false, errors.New("workspace client unavailable")
	}
	if err := mayAccess(ctx, call, gvr, "", "list"); err != nil {
		return nil, false, apierrors.NewForbidden(gvr.GroupResource(), "", err)
	}
	ul, err := call.Workspace.Resource(gvr).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		return nil, false, err
	}
	return ul, true, nil
}

func probeIntegrations(ctx context.Context, call addon.Call) IntegrationsResponse {
	order := []string{"code", "factory", "worksuite", "agents"}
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

	run("code", func(pCtx context.Context) IntegrationStatus { return probeCode(pCtx, call) })
	run("factory", func(pCtx context.Context) IntegrationStatus { return probeFactory(pCtx, call) })
	run("worksuite", func(pCtx context.Context) IntegrationStatus { return probeWorksuite(pCtx, call) })
	run("agents", func(pCtx context.Context) IntegrationStatus { return probeAgents(pCtx, call) })

	wg.Wait()
	return IntegrationsResponse{Order: order, Integrations: results}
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
			if title == "" {
				title = item.GetName()
			}
			repoRef, _, _ := unstructured.NestedString(item.Object, "spec", "repositoryRef")
			branch, _, _ := unstructured.NestedString(item.Object, "spec", "branch")
			author, _, _ := unstructured.NestedString(item.Object, "spec", "author")
			prState, _, _ := unstructured.NestedString(item.Object, "status", "phase")
			if prState == "" {
				prState, _, _ = unstructured.NestedString(item.Object, "status", "state")
			}
			if prState == "" {
				prState, _, _ = unstructured.NestedString(item.Object, "spec", "state")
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
			mergedAt, _, _ := unstructured.NestedString(item.Object, "status", "mergedAt")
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
						"author":        author,
						"number":        strconv.FormatInt(num, 10),
						"mergedAt":      mergedAt,
					},
				})
			}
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
			if title == "" {
				title = item.GetName()
			}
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

func listWorkspacePRs(ctx context.Context, call addon.Call, repoFilter, stateFilter string) (bool, []PullRequestDraftItem, string, error) {
	ul, ok, err := listOptional(ctx, call, codePRsGVR)
	if !ok {
		if isOptionalAPIUnavailable(err) {
			return false, []PullRequestDraftItem{}, unavailableReason(err), nil
		}
		return false, nil, "", err
	}
	repoFilter = strings.ToLower(strings.TrimSpace(repoFilter))
	stateFilter = strings.ToLower(strings.TrimSpace(stateFilter))
	out := make([]PullRequestDraftItem, 0, len(ul.Items))
	for _, item := range ul.Items {
		repoRef, _, _ := unstructured.NestedString(item.Object, "spec", "repositoryRef")
		if repoFilter != "" && !strings.EqualFold(repoRef, repoFilter) {
			continue
		}
		prState, _, _ := unstructured.NestedString(item.Object, "status", "phase")
		if prState == "" {
			prState, _, _ = unstructured.NestedString(item.Object, "status", "state")
		}
		if prState == "" {
			prState, _, _ = unstructured.NestedString(item.Object, "spec", "state")
		}
		if prState == "" {
			prState = "open"
		}
		if stateFilter != "" && stateFilter != "all" && !strings.EqualFold(prState, stateFilter) {
			continue
		}
		title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
		if title == "" {
			title = item.GetName()
		}
		branch, _, _ := unstructured.NestedString(item.Object, "spec", "branch")
		author, _, _ := unstructured.NestedString(item.Object, "spec", "author")
		body, _, _ := unstructured.NestedString(item.Object, "spec", "description")
		if body == "" {
			body, _, _ = unstructured.NestedString(item.Object, "spec", "body")
		}
		prURL, _, _ := unstructured.NestedString(item.Object, "status", "htmlURL")
		if prURL == "" {
			prURL, _, _ = unstructured.NestedString(item.Object, "status", "url")
		}
		num, _, _ := unstructured.NestedInt64(item.Object, "status", "number")
		if num == 0 {
			num, _, _ = unstructured.NestedInt64(item.Object, "spec", "number")
		}
		numStr := ""
		if num > 0 {
			numStr = strconv.FormatInt(num, 10)
		}
		out = append(out, PullRequestDraftItem{
			Name:          item.GetName(),
			Title:         title,
			RepositoryRef: repoRef,
			Branch:        branch,
			Number:        numStr,
			Author:        author,
			Status:        prState,
			URL:           prURL,
			Body:          body,
		})
	}
	return true, out, "", nil
}

func inferCategoryFromPRTitle(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	switch {
	case strings.Contains(lower, "breaking") || strings.HasPrefix(lower, "feat!:") || strings.HasPrefix(lower, "fix!:") || strings.Contains(lower, "deprecat"):
		return "breaking"
	case strings.HasPrefix(lower, "sec") || strings.Contains(lower, "cve") || strings.Contains(lower, "security") || strings.Contains(lower, "rls") || strings.Contains(lower, "auth"):
		return "security"
	case strings.HasPrefix(lower, "fix") || strings.HasPrefix(lower, "bug") || strings.Contains(lower, "hotfix"):
		return "fix"
	case strings.HasPrefix(lower, "feat") || strings.HasPrefix(lower, "add ") || strings.Contains(lower, "launch") || strings.Contains(lower, "new "):
		return "new"
	default:
		return "improvement"
	}
}

func buildReleaseDraftFromPRs(selected []PullRequestDraftItem, in DraftFromPRsInput, author string) (*changelogv1alpha1.ReleaseNote, string, error) {
	if len(selected) == 0 {
		return nil, "", errors.New("at least one pull request is required")
	}
	catRank := map[string]int{"breaking": 5, "security": 4, "new": 3, "fix": 2, "improvement": 1}
	topCat := "improvement"
	buckets := map[string][]PullRequestDraftItem{}
	tagsSet := map[string]bool{"from-prs": true}

	for _, pr := range selected {
		cat := inferCategoryFromPRTitle(pr.Title)
		buckets[cat] = append(buckets[cat], pr)
		if catRank[cat] > catRank[topCat] {
			topCat = cat
		}
		if pr.RepositoryRef != "" {
			tagsSet[strings.ToLower(sanitizeDNSName(pr.RepositoryRef, 24))] = true
		}
	}

	version := strings.TrimSpace(in.Version)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		if len(selected) == 1 {
			title = selected[0].Title
		} else if version != "" {
			title = fmt.Sprintf("%s Release Highlights (%d PRs)", version, len(selected))
		} else {
			title = fmt.Sprintf("Release Highlights (%d PRs)", len(selected))
		}
	}

	summary := fmt.Sprintf("Drafted from %d workspace pull request%s.", len(selected), map[bool]string{true: "", false: "s"}[len(selected) == 1])
	var b strings.Builder
	b.WriteString("### Highlights\n\n")
	sectionOrder := []struct {
		key   string
		label string
	}{
		{"new", "New Features"},
		{"improvement", "Improvements"},
		{"fix", "Fixes"},
		{"security", "Security"},
		{"breaking", "Breaking Changes"},
	}
	for _, sec := range sectionOrder {
		prs := buckets[sec.key]
		if len(prs) == 0 {
			continue
		}
		fmt.Fprintf(&b, "#### %s\n", sec.label)
		for _, pr := range prs {
			ref := ""
			if pr.Number != "" {
				ref = " (#" + pr.Number + ")"
			}
			if pr.RepositoryRef != "" {
				ref += " — `" + pr.RepositoryRef + "`"
			}
			fmt.Fprintf(&b, "- **%s**%s\n", strings.TrimSpace(pr.Title), ref)
		}
		b.WriteString("\n")
	}

	aud, err := changelog.ValidateAudience(in.Audience)
	if err != nil {
		return nil, "", err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		prefix := "rel-"
		if version != "" {
			prefix = version + "-"
		}
		name = suffixedDNSName(prefix, title)
	} else {
		name = sanitizeDNSName(name, 63)
	}

	tags := make([]string, 0, len(tagsSet))
	for t := range tagsSet {
		tags = append(tags, t)
	}
	sort.Strings(tags)

	rn := &changelogv1alpha1.ReleaseNote{
		TypeMeta: metav1.TypeMeta{
			APIVersion: changelogv1alpha1.SchemeGroupVersion.String(),
			Kind:       "ReleaseNote",
		},
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: changelogv1alpha1.ReleaseNoteSpec{
			Title:          title,
			Summary:        summary,
			BodyMarkdown:   strings.TrimSpace(b.String()),
			Category:       changelogv1alpha1.ReleaseCategory(topCat),
			Version:        version,
			ProductAreaRef: strings.TrimSpace(in.ProductAreaRef),
			Author:         author,
			State:          changelogv1alpha1.StateDraft,
			Audience:       changelogv1alpha1.ReleaseAudience(aud),
			Tags:           tags,
		},
	}
	return rn, rn.Spec.BodyMarkdown, nil
}

func buildAnnouncementMarkdown(
	rn *changelogv1alpha1.ReleaseNote,
	areaDisplay string,
	views, reactionCount int64,
	reactions []changelog.ReactionSummary,
	in AnnouncementDocInput,
) string {
	var b strings.Builder
	title := strings.TrimSpace(rn.Spec.Title)
	if title == "" {
		title = rn.Name
	}
	version := strings.TrimSpace(rn.Spec.Version)
	heading := title
	if version != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(version)) {
		heading = fmt.Sprintf("%s — %s", version, title)
	}
	cat := string(rn.Spec.Category)
	if cat == "" {
		cat = "new"
	}
	aud := string(rn.Spec.Audience)
	if aud == "" {
		aud = "public"
	}
	state := string(rn.Spec.State)
	if state == "" {
		state = "draft"
	}
	rate := changelog.EngagementRate(views, reactionCount)

	fmt.Fprintf(&b, "# Launch Announcement: %s\n\n", heading)
	fmt.Fprintf(&b, "> **Category:** `%s` &middot; **State:** `%s` &middot; **Audience:** `%s` &middot; **Area:** `%s`\n\n", cat, state, aud, areaDisplay)

	b.WriteString("## Executive Summary\n\n")
	if sum := strings.TrimSpace(rn.Spec.Summary); sum != "" {
		b.WriteString(sum + "\n\n")
	} else {
		b.WriteString("_No one-line summary provided on the source ReleaseNote._\n\n")
	}

	b.WriteString("## Release Details\n\n")
	if body := strings.TrimSpace(rn.Spec.BodyMarkdown); body != "" {
		b.WriteString(body + "\n\n")
	} else {
		b.WriteString("_Draft release details pending._\n\n")
	}

	b.WriteString("## Metadata & Engagement Snapshot\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Resource | `%s` |\n", rn.Name)
	if version != "" {
		fmt.Fprintf(&b, "| Version | `%s` |\n", version)
	}
	fmt.Fprintf(&b, "| Product Area | %s |\n", areaDisplay)
	if rn.Spec.Author != "" {
		fmt.Fprintf(&b, "| Author | %s |\n", rn.Spec.Author)
	}
	if len(rn.Spec.Tags) > 0 {
		fmt.Fprintf(&b, "| Tags | %s |\n", strings.Join(rn.Spec.Tags, ", "))
	}
	fmt.Fprintf(&b, "| Views | %d |\n", views)
	fmt.Fprintf(&b, "| Reactions | %d (%.1f%% engagement) |\n", reactionCount, rate)
	if len(reactions) > 0 {
		var parts []string
		for _, r := range reactions {
			if r.Count > 0 {
				parts = append(parts, fmt.Sprintf("%s: %d", r.Emoji, r.Count))
			}
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "| Breakdown | %s |\n", strings.Join(parts, ", "))
		}
	}
	fmt.Fprintf(&b, "| Generated At | %s |\n\n", time.Now().UTC().Format(time.RFC3339))

	if len(in.LinkedPRs) > 0 {
		b.WriteString("## Linked Pull Requests\n\n")
		for _, pr := range in.LinkedPRs {
			if trimmed := strings.TrimSpace(pr); trimmed != "" {
				fmt.Fprintf(&b, "- `%s`\n", trimmed)
			}
		}
		b.WriteString("\n")
	}

	if notes := strings.TrimSpace(in.Notes); notes != "" {
		fmt.Fprintf(&b, "## GTM & Distribution Notes\n\n%s\n\n", notes)
	}

	b.WriteString("## Launch Checklist\n\n")
	b.WriteString("- [ ] Confirm customer-facing copy, screenshots, and version label\n")
	b.WriteString("- [ ] Notify subscribed product area followers and internal stakeholders\n")
	b.WriteString("- [ ] Link announcement doc in changelog feed and release retrospective\n")
	return b.String()
}

// createAnnouncementDoc publishes a Launch Announcement Document to Worksuite
// using the virtual `documentlibraries/default/create-document` verb directly
// (never pre-GETting `documentlibraries/default`).
func createAnnouncementDoc(ctx context.Context, db *database.DB, call addon.Call, rn *changelogv1alpha1.ReleaseNote, in AnnouncementDocInput) (AnnouncementDocResult, error) {
	var views, reactionCount int64
	var reactions []changelog.ReactionSummary
	if db != nil && string(rn.UID) != "" {
		ws := db.Workspace(call.Cluster)
		views, _ = changelog.CountViewsForRelease(ctx, ws, string(rn.UID))
		reactions, reactionCount, _ = changelog.ListReactionsForRelease(ctx, ws, string(rn.UID), callerIdentity(call))
	} else {
		views = rn.Status.ViewCount
		reactionCount = rn.Status.ReactionCount
	}

	areaDisplay := "General"
	if ref := strings.TrimSpace(rn.Spec.ProductAreaRef); ref != "" {
		areaDisplay = ref
		if call.Workspace != nil && mayAccess(ctx, call, productAreasGVR, ref, "get") == nil {
			if area, err := getProductArea(ctx, call, ref); err == nil && strings.TrimSpace(area.Spec.DisplayName) != "" {
				areaDisplay = area.Spec.DisplayName
			}
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		if rn.Spec.Version != "" {
			title = fmt.Sprintf("Launch Announcement: %s — %s", rn.Spec.Version, rn.Spec.Title)
		} else {
			title = fmt.Sprintf("Launch Announcement: %s", rn.Spec.Title)
		}
	}
	markdown := buildAnnouncementMarkdown(rn, areaDisplay, views, reactionCount, reactions, in)

	lib := strings.TrimSpace(in.LibraryName)
	if lib == "" {
		lib = defaultWorksuiteLibrary
	}

	res := AnnouncementDocResult{
		Library:         lib,
		Title:           title,
		PreviewMarkdown: markdown,
	}

	if call.Config == nil {
		res.Reason = "workspace verb client is not configured"
		res.Message = "Worksuite is not reachable from the add-on backend. Publish with your session, copy Markdown, or download .md below."
		return res, nil
	}

	// Guard against confused-deputy writes: verify the caller may invoke
	// documentlibraries/create-document and create Worksuite Documents.
	if err := mayAccessSubresource(ctx, call, worksuiteLibsGV, "create-document", lib, "create"); err != nil {
		res.Reason = "permission denied in this workspace"
		res.Message = "You do not have permission to create documents in Worksuite via the add-on. Copy Markdown or download .md below."
		return res, nil
	}
	if err := mayAccess(ctx, call, worksuiteDocsGV, "", "create"); err != nil {
		res.Reason = "permission denied in this workspace"
		res.Message = "You do not have permission to create Worksuite documents. Copy Markdown or download .md below."
		return res, nil
	}

	docSlug := suffixedDNSName("launch-", rn.Name)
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
	res.Message = fmt.Sprintf("Published launch announcement to Worksuite document %s in library %s.", res.Document.Name, lib)
	return res, nil
}

func createReleaseNoteObject(ctx context.Context, call addon.Call, rn *changelogv1alpha1.ReleaseNote) (*changelogv1alpha1.ReleaseNote, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(rn)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(changelogv1alpha1.SchemeGroupVersion.WithKind("ReleaseNote"))
	out, err := call.Workspace.Resource(releaseNotesGVR).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var created changelogv1alpha1.ReleaseNote
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(out.Object, &created); err != nil {
		return nil, err
	}
	return &created, nil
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
		return "release-" + shortRandHex(4)
	}
	return s
}

func shortRandHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
