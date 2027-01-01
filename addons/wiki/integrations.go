/*
Copyright 2026 The Railgrid Contrib Authors.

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

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	wikiv1alpha1 "github.com/railgrid/addon-samples/addons/wiki/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/wiki/wiki"
)

const (
	defaultWorksuiteLibrary = "default"
	integrationProbeTimeout = 5 * time.Second
)

// Optional platform add-on GVRs. Every call degrades cleanly via
// isOptionalAPIUnavailable when unbound, forbidden, or missing RBAC.
var (
	worksuiteDocsGV = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibsGV = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}
	codeReposGVR    = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePRsGVR      = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}
	plannerBoardsGV = schema.GroupVersionResource{Group: "planner.providers.railgrid.ai", Version: "v1alpha1", Resource: "boards"}
	plannerIssuesGV = schema.GroupVersionResource{Group: "planner.providers.railgrid.ai", Version: "v1alpha1", Resource: "issues"}
	agentsGVR       = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentRunsGVR    = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}
)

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

// ExportWorksuiteInput configures exporting a DocPage to a Worksuite Document.
type ExportWorksuiteInput struct {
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

// WorksuiteExportResult is returned by POST docpages/{name}/export-to-worksuite.
type WorksuiteExportResult struct {
	Available       bool           `json:"available"`
	Created         bool           `json:"created"`
	Library         string         `json:"library"`
	Slug            string         `json:"slug"`
	Title           string         `json:"title"`
	Document        *CreatedDocRef `json:"document,omitempty"`
	PreviewMarkdown string         `json:"previewMarkdown"`
	Reason          string         `json:"reason,omitempty"`
	Message         string         `json:"message"`
}

// isOptionalAPIUnavailable treats absent CRDs, unbound APIs, nil configs, and
// missing RBAC grants on optional platform add-ons as unavailable rather than 500.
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
	allowed, err := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Verb:     "list",
	})
	if err != nil {
		return nil, false, apierrors.NewForbidden(gvr.GroupResource(), "", err)
	}
	if !allowed {
		return nil, false, apierrors.NewForbidden(gvr.GroupResource(), "", errors.New("permission denied in this workspace"))
	}
	if call.Workspace == nil {
		return nil, false, errors.New("no client config")
	}
	ul, err := call.Workspace.Resource(gvr).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		return nil, false, err
	}
	return ul, true, nil
}

func nestedStr(obj map[string]any, fields ...string) string {
	v, ok, _ := unstructured.NestedString(obj, fields...)
	if !ok {
		return ""
	}
	return strings.TrimSpace(v)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func probeIntegrations(ctx context.Context, call addon.Call) IntegrationsResponse {
	order := []string{"worksuite", "code", "planner", "agents"}
	out := IntegrationsResponse{
		Order:        order,
		Integrations: make(map[string]IntegrationStatus, len(order)),
	}
	probeCtx, cancel := context.WithTimeout(ctx, integrationProbeTimeout)
	defer cancel()

	var mu sync.Mutex
	var wg sync.WaitGroup
	run := func(name string, fn func(context.Context) IntegrationStatus) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := fn(probeCtx)
			mu.Lock()
			out.Integrations[name] = st
			mu.Unlock()
		}()
	}

	run("worksuite", func(pCtx context.Context) IntegrationStatus { return probeWorksuite(pCtx, call) })
	run("code", func(pCtx context.Context) IntegrationStatus { return probeCode(pCtx, call) })
	run("planner", func(pCtx context.Context) IntegrationStatus { return probePlanner(pCtx, call) })
	run("agents", func(pCtx context.Context) IntegrationStatus { return probeAgents(pCtx, call) })
	wg.Wait()
	return out
}

func probeWorksuite(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{
		Addon:     "worksuite",
		Group:     worksuiteDocsGV.Group,
		Items:     []IntegrationResource{},
		Secondary: []IntegrationResource{},
	}
	docs, docsOK, docsErr := listOptional(ctx, call, worksuiteDocsGV)
	libs, libsOK, libsErr := listOptional(ctx, call, worksuiteLibsGV)
	if !docsOK && !libsOK {
		if docsErr != nil && !isOptionalAPIUnavailable(docsErr) {
			st.Reason = docsErr.Error()
		} else if libsErr != nil && !isOptionalAPIUnavailable(libsErr) {
			st.Reason = libsErr.Error()
		} else {
			st.Reason = unavailableReason(firstErr(docsErr, libsErr))
		}
		return st
	}
	st.Available = true
	if docsOK && docs != nil {
		for _, item := range docs.Items {
			title := firstNonEmpty(nestedStr(item.Object, "spec", "title"), nestedStr(item.Object, "spec", "displayName"), item.GetName())
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: title,
				Kind:        "Document",
				Status:      firstNonEmpty(nestedStr(item.Object, "status", "phase"), nestedStr(item.Object, "spec", "state"), "ready"),
			})
		}
	}
	if libsOK && libs != nil {
		for _, item := range libs.Items {
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: firstNonEmpty(nestedStr(item.Object, "spec", "displayName"), item.GetName()),
				Kind:        "DocumentLibrary",
			})
		}
	}
	sortResources(st.Items)
	sortResources(st.Secondary)
	st.Count = len(st.Items)
	st.SecondaryCount = len(st.Secondary)
	return st
}

func probeCode(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{
		Addon:     "code",
		Group:     codeReposGVR.Group,
		Items:     []IntegrationResource{},
		Secondary: []IntegrationResource{},
	}
	repos, ok, err := listOptional(ctx, call, codeReposGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	if repos != nil {
		for _, item := range repos.Items {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: firstNonEmpty(nestedStr(item.Object, "spec", "displayName"), nestedStr(item.Object, "spec", "name"), item.GetName()),
				Kind:        "Repository",
				Subtitle:    nestedStr(item.Object, "spec", "defaultBranch"),
				Status:      firstNonEmpty(nestedStr(item.Object, "status", "phase"), "ready"),
				URL:         nestedStr(item.Object, "status", "cloneURL"),
			})
		}
	}
	if prs, prsOK, _ := listOptional(ctx, call, codePRsGVR); prsOK && prs != nil {
		for _, item := range prs.Items {
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: firstNonEmpty(nestedStr(item.Object, "spec", "title"), item.GetName()),
				Kind:        "PullRequest",
				Status:      firstNonEmpty(nestedStr(item.Object, "status", "state"), nestedStr(item.Object, "spec", "state"), "open"),
			})
		}
	}
	sortResources(st.Items)
	sortResources(st.Secondary)
	st.Count = len(st.Items)
	st.SecondaryCount = len(st.Secondary)
	return st
}

func probePlanner(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{
		Addon:     "planner",
		Group:     plannerBoardsGV.Group,
		Items:     []IntegrationResource{},
		Secondary: []IntegrationResource{},
	}
	boards, ok, err := listOptional(ctx, call, plannerBoardsGV)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	if boards != nil {
		for _, item := range boards.Items {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: firstNonEmpty(nestedStr(item.Object, "spec", "title"), nestedStr(item.Object, "spec", "displayName"), item.GetName()),
				Kind:        "Board",
				Subtitle:    nestedStr(item.Object, "spec", "key"),
			})
		}
	}
	if issues, issOK, _ := listOptional(ctx, call, plannerIssuesGV); issOK && issues != nil {
		for _, item := range issues.Items {
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: firstNonEmpty(nestedStr(item.Object, "spec", "title"), item.GetName()),
				Kind:        "Issue",
				Status:      firstNonEmpty(nestedStr(item.Object, "status", "state"), nestedStr(item.Object, "spec", "state"), "open"),
			})
		}
	}
	sortResources(st.Items)
	sortResources(st.Secondary)
	st.Count = len(st.Items)
	st.SecondaryCount = len(st.Secondary)
	return st
}

func probeAgents(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{
		Addon:     "agents",
		Group:     agentsGVR.Group,
		Items:     []IntegrationResource{},
		Secondary: []IntegrationResource{},
	}
	agentsList, ok, err := listOptional(ctx, call, agentsGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	if agentsList != nil {
		for _, item := range agentsList.Items {
			st.Items = append(st.Items, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: firstNonEmpty(nestedStr(item.Object, "spec", "displayName"), item.GetName()),
				Kind:        "Agent",
				Subtitle:    nestedStr(item.Object, "spec", "description"),
				Status:      firstNonEmpty(nestedStr(item.Object, "status", "phase"), "ready"),
			})
		}
	}
	if runs, runsOK, _ := listOptional(ctx, call, agentRunsGVR); runsOK && runs != nil {
		for _, item := range runs.Items {
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: item.GetName(),
				Kind:        "Run",
				Status:      firstNonEmpty(nestedStr(item.Object, "status", "phase"), "completed"),
			})
		}
	}
	sortResources(st.Items)
	sortResources(st.Secondary)
	st.Count = len(st.Items)
	st.SecondaryCount = len(st.Secondary)
	return st
}

func sortResources(items []IntegrationResource) {
	sort.Slice(items, func(i, j int) bool {
		a := firstNonEmpty(items[i].DisplayName, items[i].Name)
		b := firstNonEmpty(items[j].DisplayName, items[j].Name)
		return strings.ToLower(a) < strings.ToLower(b)
	})
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func suffixedDNSName(prefix, base string) string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	suffix := hex.EncodeToString(b[:])
	cleaned := wiki.Slugify(base)
	if cleaned == "" {
		cleaned = "page"
	}
	maxBase := 63 - len(prefix) - 1 - len(suffix)
	if maxBase < 1 {
		maxBase = 1
	}
	if len(cleaned) > maxBase {
		cleaned = strings.TrimRight(cleaned[:maxBase], "-")
	}
	return prefix + cleaned + "-" + suffix
}

func buildWorksuiteExportMarkdown(page *wikiv1alpha1.DocPage, stats wiki.PageStats, revs []wiki.Revision, notes string) string {
	var b strings.Builder
	title := firstNonEmpty(page.Spec.Title, page.Name)
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- **Wiki Page:** `%s`\n", page.Name)
	fmt.Fprintf(&b, "- **Space:** `%s`\n", firstNonEmpty(page.Spec.SpaceRef, "unassigned"))
	fmt.Fprintf(&b, "- **State:** %s\n", firstNonEmpty(page.Spec.State, wikiv1alpha1.PageStateDraft))
	if stats.CurrentVersion > 0 {
		fmt.Fprintf(&b, "- **Version:** v%d (%d revisions, %d views)\n", stats.CurrentVersion, stats.RevisionCount, stats.ViewCount)
	}
	if author := strings.TrimSpace(page.Spec.Author); author != "" {
		fmt.Fprintf(&b, "- **Author:** %s\n", author)
	}
	if len(page.Spec.Tags) > 0 {
		fmt.Fprintf(&b, "- **Tags:** %s\n", strings.Join(page.Spec.Tags, ", "))
	}
	if summary := strings.TrimSpace(page.Spec.Summary); summary != "" {
		fmt.Fprintf(&b, "\n> %s\n", summary)
	}
	if n := strings.TrimSpace(notes); n != "" {
		fmt.Fprintf(&b, "\n## Export Notes\n\n%s\n", n)
	}
	b.WriteString("\n---\n\n")
	if body := strings.TrimSpace(page.Spec.BodyMarkdown); body != "" {
		b.WriteString(body)
		b.WriteString("\n")
	} else {
		b.WriteString("_No body content recorded._\n")
	}
	if links := wiki.ExtractLinks(page.Spec.BodyMarkdown); len(links) > 0 {
		b.WriteString("\n## Related Wiki Links\n\n")
		for _, target := range links {
			fmt.Fprintf(&b, "- `%s`\n", target)
		}
	}
	if len(revs) > 0 {
		b.WriteString("\n## Recent Revision Log\n\n")
		b.WriteString("| Version | Editor | Change Note | Date |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		limit := len(revs)
		if limit > 5 {
			limit = 5
		}
		for _, rev := range revs[:limit] {
			note := strings.ReplaceAll(strings.TrimSpace(rev.ChangeNote), "|", "\\|")
			if note == "" {
				note = "Updated page"
			}
			editor := strings.ReplaceAll(firstNonEmpty(rev.Editor, "unknown"), "|", "\\|")
			fmt.Fprintf(&b, "| v%d | %s | %s | %s |\n", rev.Version, editor, note, rev.CreatedAt.UTC().Format("2006-01-02"))
		}
	}
	return b.String()
}

// exportDocPageToWorksuite publishes a DocPage directly to Worksuite's virtual
// `documentlibraries/default/create-document` verb (never pre-GETting
// `documentlibraries/default`). When Worksuite is unavailable, it returns
// HTTP-200-ready metadata with previewMarkdown for the browser-session fallback.
func exportDocPageToWorksuite(ctx context.Context, db *database.DB, call addon.Call, page *wikiv1alpha1.DocPage, in ExportWorksuiteInput) (WorksuiteExportResult, error) {
	stats := wiki.PageStats{
		RevisionCount:  page.Status.RevisionCount,
		CurrentVersion: page.Status.CurrentVersion,
		ViewCount:      page.Status.ViewCount,
	}
	var revs []wiki.Revision
	if db != nil && page.UID != "" {
		ws := db.Workspace(call.Cluster)
		if live, err := wiki.GetPageStats(ctx, ws, string(page.UID)); err == nil {
			stats = live
		}
		if r, err := wiki.ListRevisions(ctx, ws, string(page.UID), 5); err == nil {
			revs = r
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = firstNonEmpty(page.Spec.Title, page.Name)
	}
	lib := strings.TrimSpace(in.LibraryName)
	if lib == "" {
		// Worksuite serves documentlibraries/default virtually when 0 CRs exist.
		lib = defaultWorksuiteLibrary
	} else if slugLib := wiki.Slugify(lib); slugLib == "" || slugLib != lib {
		return WorksuiteExportResult{}, &verbcall.Error{
			Verb:    "export-to-worksuite",
			Status:  http.StatusBadRequest,
			Code:    "BadInput",
			Message: "libraryName must be a valid lowercase DNS label",
		}
	}

	docSlug := suffixedDNSName("wiki-", page.Name)
	markdown := buildWorksuiteExportMarkdown(page, stats, revs, in.Notes)
	res := WorksuiteExportResult{
		Library:         lib,
		Slug:            docSlug,
		Title:           title,
		PreviewMarkdown: markdown,
	}

	// Authorize caller against Worksuite directly so the add-on never acts as
	// a confused deputy for read-only wiki callers.
	canCreateViaVerb, verbAuthErr := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:       worksuiteLibsGV.Group,
		Version:     worksuiteLibsGV.Version,
		Resource:    worksuiteLibsGV.Resource,
		Subresource: "create-document",
		Name:        lib,
		Verb:        "create",
	})
	if verbAuthErr != nil || !canCreateViaVerb {
		res.Reason = "permission denied in this workspace"
		res.Message = "You do not have permission to create Worksuite documents in this library. Copy Markdown or download .md below."
		return res, nil
	}
	canCreateDoc, docAuthErr := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    worksuiteDocsGV.Group,
		Version:  worksuiteDocsGV.Version,
		Resource: worksuiteDocsGV.Resource,
		Verb:     "create",
	})
	if docAuthErr != nil || !canCreateDoc {
		res.Reason = "permission denied in this workspace"
		res.Message = "You do not have permission to create Worksuite documents in this workspace. Copy Markdown or download .md below."
		return res, nil
	}

	if call.Config == nil {
		res.Reason = "workspace verb client is not configured"
		res.Message = "Worksuite is not reachable from the add-on backend. Publish with your session, copy Markdown, or download .md below."
		return res, nil
	}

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
		return res, err
	}

	res.Available = true
	res.Created = true
	if out.Document != nil {
		res.Document = &CreatedDocRef{
			Name:  firstNonEmpty(out.Document.Name, docSlug),
			Title: firstNonEmpty(out.Document.Title, title),
			UID:   out.Document.UID,
		}
	} else {
		res.Document = &CreatedDocRef{Name: docSlug, Title: title}
	}
	res.Message = fmt.Sprintf("Exported to Worksuite document %s in library %s.", res.Document.Name, lib)
	return res, nil
}
