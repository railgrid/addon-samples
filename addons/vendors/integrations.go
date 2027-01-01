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
	"strconv"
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

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const (
	defaultWorksuiteLibrary = "default"
	integrationProbeTimeout = 5 * time.Second
)

// Optional platform add-on GVRs. Every call degrades cleanly via
// isOptionalAPIUnavailable when unbound, missing RBAC, or unreachable.
var (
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

// PublishRiskMemoInput configures publishing a SecurityReview Risk Memo to Worksuite.
type PublishRiskMemoInput struct {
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

// WorksuiteRiskMemoResult is returned by POST securityreviews/{name}/publish-risk-memo.
type WorksuiteRiskMemoResult struct {
	Available       bool           `json:"available"`
	Created         bool           `json:"created"`
	Library         string         `json:"library"`
	Title           string         `json:"title"`
	DocName         string         `json:"docName"`
	Document        *CreatedDocRef `json:"document,omitempty"`
	PreviewMarkdown string         `json:"previewMarkdown"`
	Reason          string         `json:"reason,omitempty"`
	Message         string         `json:"message"`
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

func allowExternal(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) error {
	allowed, err := checkResourceAccess(ctx, call, attrs)
	if err != nil {
		return err
	}
	if !allowed {
		return apierrors.NewForbidden(schema.GroupResource{Group: attrs.Group, Resource: attrs.Resource}, attrs.Name, nil)
	}
	return nil
}

func listOptional(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource) (*unstructured.UnstructuredList, bool, error) {
	if err := allowExternal(ctx, call, authorizationv1.ResourceAttributes{
		Group:    gvr.Group,
		Version:  gvr.Version,
		Resource: gvr.Resource,
		Verb:     "list",
	}); err != nil {
		return nil, false, err
	}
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
	order := []string{"worksuite", "code", "agents"}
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
			if len(st.Secondary) < 25 {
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

func suffixedDNSName(prefix, base string) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	slug := nonDNSChars.ReplaceAllString(strings.ToLower(prefix+base), "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > 54 {
		slug = strings.Trim(slug[:54], "-")
	}
	if slug == "" {
		slug = "risk-memo"
	}
	return slug + "-" + hex.EncodeToString(b)
}

func formatUSDExact(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	dollars := cents / 100
	rem := cents % 100
	if neg {
		return fmt.Sprintf("-$%d.%02d", dollars, rem)
	}
	return fmt.Sprintf("$%d.%02d", dollars, rem)
}

func formatBps(bps int64) string {
	whole := bps / 100
	frac := bps % 100
	if frac < 0 {
		frac = -frac
	}
	if frac == 0 {
		return fmt.Sprintf("%d%%", whole)
	}
	return fmt.Sprintf("%d.%02d%%", whole, frac)
}

func buildRiskMemoMarkdown(
	rev *vendorsv1alpha1.SecurityReview,
	vendor *vendorsv1alpha1.Vendor,
	rows []assessments.Assessment,
	summary assessments.ReviewSummary,
	rb *assessments.RiskBreakdown,
	notes string,
	now time.Time,
) string {
	var b strings.Builder
	title := strings.TrimSpace(rev.Spec.Title)
	if title == "" {
		title = rev.Name
	}
	vendorLabel := rev.Spec.VendorRef
	if vendor != nil && strings.TrimSpace(vendor.Spec.DisplayName) != "" {
		vendorLabel = vendor.Spec.DisplayName
	}
	status := rev.Spec.Status
	if status == "" {
		status = "in_progress"
	}

	fmt.Fprintf(&b, "# Vendor Risk Memo: %s\n\n", title)
	fmt.Fprintf(&b, "> **Vendor:** `%s` &middot; **Decision:** `%s` &middot; **Compliance:** `%s` &middot; **Open Findings:** `%d` (%d critical)\n\n",
		vendorLabel, status, formatBps(summary.ComplianceBps), summary.OpenFindingsCount, summary.OpenCriticalFailedCount)

	b.WriteString("## Executive Summary\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Security Review | `%s` |\n", rev.Name)
	fmt.Fprintf(&b, "| Review Type | %s |\n", rev.Spec.ReviewType)
	if rev.Spec.ReviewerEmail != "" {
		fmt.Fprintf(&b, "| Reviewer | %s |\n", rev.Spec.ReviewerEmail)
	}
	if rev.Spec.TargetDate != "" {
		fmt.Fprintf(&b, "| Target Date | %s |\n", rev.Spec.TargetDate)
	}
	if rev.Spec.CompletedAt != "" {
		fmt.Fprintf(&b, "| Completed At | %s |\n", rev.Spec.CompletedAt)
	}
	if vendor != nil {
		fmt.Fprintf(&b, "| Annual Spend | %s |\n", formatUSDExact(vendor.Spec.AnnualSpendCents))
		fmt.Fprintf(&b, "| Data Classification | %s |\n", vendor.Spec.DataClassification)
		fmt.Fprintf(&b, "| Renewal Date | %s (auto-renew: %t) |\n", vendor.Spec.RenewalDate, vendor.Spec.AutoRenew)
		fmt.Fprintf(&b, "| SOC 2 Expires | %s |\n", vendor.Spec.SOC2ExpiresAt)
		fmt.Fprintf(&b, "| DPA Signed | %t (expires: %s) |\n", vendor.Spec.DPASigned, vendor.Spec.DPAExpiresAt)
		fmt.Fprintf(&b, "| SSO Enforced | %t |\n", vendor.Spec.SSOEnabled)
		fmt.Fprintf(&b, "| Subprocessor | %t |\n", vendor.Spec.Subprocessor)
	}
	fmt.Fprintf(&b, "| Generated At | %s |\n\n", now.UTC().Format(time.RFC3339))

	if s := strings.TrimSpace(rev.Spec.Summary); s != "" {
		fmt.Fprintf(&b, "**Review Conclusion:** %s\n\n", s)
	}
	if c := strings.TrimSpace(rev.Spec.ConditionsNote); c != "" {
		fmt.Fprintf(&b, "**Conditions / Risk Acceptance:** %s\n\n", c)
	}

	if rb != nil {
		fmt.Fprintf(&b, "## Deterministic Risk Score: %d / 100 (%s)\n\n", rb.Total, strings.ToUpper(rb.Tier))
		if len(rb.Factors) > 0 {
			b.WriteString("| Factor | Severity | Points | Detail |\n| --- | --- | ---: | --- |\n")
			for _, f := range rb.Factors {
				fmt.Fprintf(&b, "| %s | %s | +%d | %s |\n", f.Label, f.Severity, f.Points, f.Detail)
			}
			b.WriteString("\n")
		} else {
			b.WriteString("No active risk factors detected.\n\n")
		}
	}

	b.WriteString("## Control Assessment Checklist\n\n")
	fmt.Fprintf(&b, "Scored: **%d passed**, **%d failed**, **%d N/A**, **%d pending** (`%s` compliance).\n\n",
		summary.PassedCount, summary.FailedCount, summary.NACount, summary.PendingCount, formatBps(summary.ComplianceBps))

	if len(rows) > 0 {
		b.WriteString("| Code | Domain | Severity | Result | Remediation | Evidence / Finding |\n| --- | --- | --- | --- | --- | --- |\n")
		for _, a := range rows {
			note := strings.ReplaceAll(strings.TrimSpace(a.FindingNote), "\n", " ")
			note = strings.ReplaceAll(note, "|", "/")
			if note == "" {
				note = "-"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | **%s** | %s | %s |\n",
				a.ControlCode, a.Domain, a.Severity, strings.ToUpper(a.Result), a.RemediationStatus, note)
		}
		b.WriteString("\n")
	}

	var openFindings []assessments.Assessment
	for _, a := range rows {
		if a.Result == "fail" && a.RemediationStatus == "open" {
			openFindings = append(openFindings, a)
		}
	}
	if len(openFindings) > 0 {
		b.WriteString("## Open Remediation Actions\n\n")
		for _, f := range openFindings {
			due := f.RemediationDue
			if due == "" {
				due = "TBD"
			}
			note := strings.TrimSpace(f.FindingNote)
			if note == "" {
				note = f.Question
			}
			fmt.Fprintf(&b, "- [ ] **%s** (`%s`, due `%s`): %s\n", f.ControlCode, f.Severity, due, note)
		}
		b.WriteString("\n")
	}

	if extra := strings.TrimSpace(notes); extra != "" {
		fmt.Fprintf(&b, "## Analyst Notes\n\n%s\n", extra)
	}
	return b.String()
}

// publishRiskMemoToWorksuite publishes a SecurityReview Risk Memo directly via
// the virtual `documentlibraries/default/create-document` verb (never
// pre-GETting `documentlibraries/default`).
func publishRiskMemoToWorksuite(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	rev *vendorsv1alpha1.SecurityReview,
	vendor *vendorsv1alpha1.Vendor,
	in PublishRiskMemoInput,
	now time.Time,
) (WorksuiteRiskMemoResult, error) {
	var rows []assessments.Assessment
	if db != nil {
		ws := db.Workspace(call.Cluster)
		if loaded, err := assessments.ListByReview(ctx, ws, string(rev.UID)); err == nil {
			rows = loaded
		}
	}
	summary := assessments.Summarize(rows)
	var rb *assessments.RiskBreakdown
	if vendor != nil {
		var vendorRows []assessments.Assessment
		if db != nil {
			ws := db.Workspace(call.Cluster)
			vendorRows, _ = assessments.ListByVendor(ctx, ws, string(vendor.UID))
		} else {
			vendorRows = rows
		}
		computed := assessments.ComputeRiskScore(vendor, vendorRows, now)
		rb = &computed
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		label := strings.TrimSpace(rev.Spec.Title)
		if label == "" {
			label = rev.Name
		}
		title = fmt.Sprintf("Risk Memo: %s", label)
	}
	markdown := buildRiskMemoMarkdown(rev, vendor, rows, summary, rb, in.Notes, now)

	lib := strings.TrimSpace(in.LibraryName)
	if lib == "" {
		lib = defaultWorksuiteLibrary
	}
	docSlug := suffixedDNSName("risk-memo-", rev.Name)

	res := WorksuiteRiskMemoResult{
		Library:         lib,
		Title:           title,
		DocName:         docSlug,
		PreviewMarkdown: markdown,
	}

	if err := allowExternal(ctx, call, authorizationv1.ResourceAttributes{
		Group:       worksuiteLibsGV.Group,
		Version:     worksuiteLibsGV.Version,
		Resource:    worksuiteLibsGV.Resource,
		Subresource: "create-document",
		Name:        lib,
		Verb:        "create",
	}); err != nil {
		res.Reason = unavailableReason(err)
		res.Message = "Worksuite document creation is not permitted for your account. Copy Markdown or download .md below."
		return res, nil
	}
	if err := allowExternal(ctx, call, authorizationv1.ResourceAttributes{
		Group:    worksuiteDocsGV.Group,
		Version:  worksuiteDocsGV.Version,
		Resource: "documents",
		Verb:     "create",
	}); err != nil {
		res.Reason = unavailableReason(err)
		res.Message = "Worksuite document creation is not permitted for your account. Copy Markdown or download .md below."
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
			res.Message = "Worksuite document creation is unavailable for the add-on identity. Publish with your session, copy Markdown, or download .md below."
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
		res.DocName = docName
		res.Document = &CreatedDocRef{Name: docName, Title: docTitle, UID: out.Document.UID}
	} else {
		res.Document = &CreatedDocRef{Name: docSlug, Title: title}
	}
	res.Message = fmt.Sprintf("Published Risk Memo to Worksuite document %s in library %s.", res.Document.Name, lib)
	return res, nil
}
