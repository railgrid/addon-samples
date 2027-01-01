/*
Copyright 2026 The Railgrid Contributors.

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
	"regexp"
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
	"k8s.io/client-go/rest"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/contracts/contracts"
)

const (
	maxIntegrationItems     = 50
	defaultWorksuiteLibrary = "default"

	annotationRedlineDoc        = "contracts.samples.railgrid.ai/redline-doc"
	annotationRedlineDocTitle   = "contracts.samples.railgrid.ai/redline-doc-title"
	annotationRedlineDocLibrary = "contracts.samples.railgrid.ai/redline-doc-library"
)

var (
	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}

	codeRepositoriesGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePullRequestsGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}

	agentsAgentsGVR = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentsRunsGVR   = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}

	nonDNSChars = regexp.MustCompile(`[^a-z0-9]+`)
)

// verbCaller allows unit tests to stub cross-addon verbcall transports without
// requiring a live kcp virtual workspace.
type verbCaller func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error

var callVerb verbCaller = verbcall.Call

// externalAuthorizer delegates to call.Allowed in production and allows unit
// tests to assert exact Resource + Subresource SAR attributes.
var externalAuthorizer = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func callerCanAccessExternal(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, subresource, name, verb string) bool {
	allowed, err := externalAuthorizer(ctx, call, authorizationv1.ResourceAttributes{
		Group:       gvr.Group,
		Version:     gvr.Version,
		Resource:    gvr.Resource,
		Subresource: subresource,
		Name:        name,
		Verb:        verb,
	})
	return err == nil && allowed
}

type httpActionError struct {
	Status  int
	Code    string
	Message string
}

func (e *httpActionError) Error() string { return e.Message }

// isPlatformUnavailable reports whether an error indicates an optional platform
// add-on API is unbound, absent, or not permitted in the workspace.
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
	case apierrors.IsNotFound(err) || apierrors.IsMethodNotSupported(err):
		return "not bound or resource unavailable in this workspace"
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

func sanitizeDNSName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonDNSChars.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 63 {
		s = strings.TrimRight(s[:63], "-")
	}
	return s
}

func shortRandHex() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func suffixedDNSName(prefix, raw string) string {
	base := sanitizeDNSName(prefix + "-" + raw)
	if len(base) > 54 {
		base = strings.TrimRight(base[:54], "-")
	}
	if base == "" {
		base = "redline"
	}
	return base + "-" + shortRandHex()
}

// --- GET /integrations response shapes ---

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
	Worksuite worksuiteIntegrationStatus `json:"worksuite"`
	Code      codeIntegrationStatus      `json:"code"`
	Agents    agentsIntegrationStatus    `json:"agents"`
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
	canDocs := callerCanAccessExternal(ctx, call, worksuiteDocumentsGVR, "", "", "list")
	canLibs := callerCanAccessExternal(ctx, call, worksuiteLibrariesGVR, "", "", "list")
	if !canDocs && !canLibs {
		out.Reason = "permission not granted in this workspace"
		return out
	}

	var (
		docs    *unstructured.UnstructuredList
		docsErr error
		libs    *unstructured.UnstructuredList
		libsErr error
	)
	if canDocs {
		docs, docsErr = call.Workspace.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{})
	} else {
		docsErr = apierrors.NewForbidden(worksuiteDocumentsGVR.GroupResource(), "", nil)
	}
	if canLibs {
		libs, libsErr = call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{})
	} else {
		libsErr = apierrors.NewForbidden(worksuiteLibrariesGVR.GroupResource(), "", nil)
	}
	if docsErr != nil && libsErr != nil {
		out.Reason = unavailableReason(docsErr)
		return out
	}
	out.Available = true
	if libsErr == nil && libs != nil {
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
	if docsErr == nil && docs != nil {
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
	// Never pre-GET documentlibraries/default; invoke list-documents directly only if caller is allowed.
	if out.DocumentCount == 0 && call.Config != nil {
		lib := defaultWorksuiteLibrary
		if len(out.Libraries) > 0 && out.Libraries[0].Name != "" {
			lib = out.Libraries[0].Name
		}
		if callerCanAccessExternal(ctx, call, worksuiteLibrariesGVR, "list-documents", lib, "create") {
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
	canRepos := callerCanAccessExternal(ctx, call, codeRepositoriesGVR, "", "", "list")
	canPRs := callerCanAccessExternal(ctx, call, codePullRequestsGVR, "", "", "list")
	if !canRepos && !canPRs {
		out.Reason = "permission not granted in this workspace"
		return out
	}
	var (
		repos    *unstructured.UnstructuredList
		reposErr error
		prs      *unstructured.UnstructuredList
		prsErr   error
	)
	if canRepos {
		repos, reposErr = call.Workspace.Resource(codeRepositoriesGVR).List(ctx, metav1.ListOptions{})
	} else {
		reposErr = apierrors.NewForbidden(codeRepositoriesGVR.GroupResource(), "", nil)
	}
	if canPRs {
		prs, prsErr = call.Workspace.Resource(codePullRequestsGVR).List(ctx, metav1.ListOptions{})
	} else {
		prsErr = apierrors.NewForbidden(codePullRequestsGVR.GroupResource(), "", nil)
	}
	if reposErr != nil && prsErr != nil {
		out.Reason = unavailableReason(reposErr)
		return out
	}
	out.Available = true
	if reposErr == nil && repos != nil {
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
	if prsErr == nil && prs != nil {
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
	if !callerCanAccessExternal(ctx, call, agentsAgentsGVR, "", "", "list") {
		out.Reason = "permission not granted in this workspace"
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

	if callerCanAccessExternal(ctx, call, agentsRunsGVR, "", "", "list") {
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
	wg.Add(3)
	go func() { defer wg.Done(); resp.Worksuite = probeWorksuite(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Code = probeCode(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Agents = probeAgents(probeCtx, call) }()
	wg.Wait()
	return resp
}

func handleIntegrations() func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, "", "list"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		addon.Result(w, gatherIntegrations(r.Context(), call))
	}
}

func resolveWorksuiteLibrary(ctx context.Context, call addon.Call, requested string) string {
	if trimmed := strings.TrimSpace(requested); trimmed != "" {
		return trimmed
	}
	if call.Workspace != nil && callerCanAccessExternal(ctx, call, worksuiteLibrariesGVR, "", "", "list") {
		if list, err := call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{}); err == nil && len(list.Items) > 0 {
			sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].GetName() < list.Items[j].GetName() })
			return list.Items[0].GetName()
		}
	}
	// Never pre-GET documentlibraries/default; Worksuite serves it virtually.
	return defaultWorksuiteLibrary
}

// --- Verb: POST agreements/{name}/publish-redline-doc ---

type publishRedlineDocInput struct {
	Library        string `json:"library,omitempty"`
	Title          string `json:"title,omitempty"`
	RedlineSummary string `json:"redlineSummary,omitempty"`
	RiskNotes      string `json:"riskNotes,omitempty"`
	CommercialNote string `json:"commercialNote,omitempty"`
	IncludeBody    bool   `json:"includeBody,omitempty"`
}

type publishRedlineDocResult struct {
	Available       bool                         `json:"available"`
	Reason          string                       `json:"reason,omitempty"`
	Document        string                       `json:"document,omitempty"`
	Title           string                       `json:"title"`
	Library         string                       `json:"library"`
	PreviewMarkdown string                       `json:"previewMarkdown"`
	Agreement       *contractsv1alpha1.Agreement `json:"agreement,omitempty"`
}

func mdEscapeCell(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	if s == "" {
		return "—"
	}
	return s
}

func buildRedlineDocMarkdown(
	ag *contractsv1alpha1.Agreement,
	sigs []contracts.Signature,
	events []contracts.Event,
	chain contracts.ChainVerificationResult,
	in publishRedlineDocInput,
	now time.Time,
) string {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Redline & Contract Summary: %s", ag.Spec.Title)
	}
	state := contracts.EffectiveState(ag.Spec.State)
	risk, days, hasExpiry := contracts.RenewalRisk(state, ag.Spec.ExpiresAt, now)
	cur := ag.Spec.Currency
	if cur == "" {
		cur = "USD"
	}
	cat := ag.Spec.Category
	if cat == "" {
		cat = "MSA"
	}
	chainLabel := "Verified"
	if !chain.Valid {
		chainLabel = fmt.Sprintf("INTEGRITY FAILED (index %d)", chain.BrokenAtIndex)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> **Agreement:** `%s` · **Counterparty:** %s · **Category:** `%s` · **State:** `%s`\n\n",
		ag.Name,
		ag.Spec.Counterparty,
		cat,
		strings.ToUpper(state),
	)

	b.WriteString("## Commercial & Renewal Summary\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Title | %s |\n", mdEscapeCell(ag.Spec.Title))
	fmt.Fprintf(&b, "| Counterparty | %s |\n", mdEscapeCell(ag.Spec.Counterparty))
	if ag.Spec.CounterpartyEmail != "" {
		fmt.Fprintf(&b, "| Counterparty Contact | %s |\n", mdEscapeCell(ag.Spec.CounterpartyEmail))
	}
	if ag.Spec.Owner != "" {
		fmt.Fprintf(&b, "| Internal Owner | %s |\n", mdEscapeCell(ag.Spec.Owner))
	}
	fmt.Fprintf(&b, "| Contract Value (ACV) | %s (%s) |\n", contracts.FormatCents(ag.Spec.ValueCents, cur), cur)
	if ag.Spec.TemplateRef != "" {
		fmt.Fprintf(&b, "| Template | `%s` |\n", mdEscapeCell(ag.Spec.TemplateRef))
	}
	fmt.Fprintf(&b, "| Effective Date | %s |\n", mdEscapeCell(ag.Spec.EffectiveDate))
	expiryVal := mdEscapeCell(ag.Spec.ExpiresAt)
	if hasExpiry {
		expiryVal = fmt.Sprintf("%s (%dd, risk: `%s`)", expiryVal, days, risk)
	}
	fmt.Fprintf(&b, "| Expiration & Renewal Risk | %s |\n", expiryVal)
	autoRenewStr := "No (Manual renewal)"
	if ag.Spec.AutoRenew {
		autoRenewStr = fmt.Sprintf("Yes (%d-day opt-out notice window)", ag.Spec.RenewalNoticeDays)
	}
	fmt.Fprintf(&b, "| Auto-Renew Policy | %s |\n", autoRenewStr)
	fmt.Fprintf(&b, "| Signatures Executed | %d / %d |\n", len(sigs), len(ag.Spec.Signers))
	fmt.Fprintf(&b, "| Document SHA-256 | `%s` |\n", mdEscapeCell(ag.Spec.DocumentSHA256))
	fmt.Fprintf(&b, "| Signature Chain Integrity | **%s** (head: `%s`) |\n\n", chainLabel, mdEscapeCell(chain.HeadHash))

	if strings.TrimSpace(in.CommercialNote) != "" {
		b.WriteString("## CRM & Billing Correlation\n\n")
		b.WriteString(strings.TrimSpace(in.CommercialNote))
		b.WriteString("\n\n")
	}

	b.WriteString("## Redline & Clause Review Summary\n\n")
	if strings.TrimSpace(in.RedlineSummary) != "" {
		b.WriteString(strings.TrimSpace(in.RedlineSummary))
		b.WriteString("\n\n")
	} else {
		b.WriteString("_Summarize key clause modifications, commercial fallbacks, liability cap adjustments, and counterparty redline positions._\n\n")
	}

	b.WriteString("## Legal & Deal-Desk Risk Notes\n\n")
	if strings.TrimSpace(in.RiskNotes) != "" {
		b.WriteString(strings.TrimSpace(in.RiskNotes))
		b.WriteString("\n\n")
	} else {
		b.WriteString("- [ ] Confirm limitation of liability and indemnification carve-outs meet playbook thresholds\n")
		b.WriteString("- [ ] Verify auto-renewal notice window and price-cap terms before execution\n")
		b.WriteString("- [ ] Confirm DPA / security addendum alignment with counterparty data residency\n\n")
	}

	b.WriteString("## Signatory Roster & SHA-256 Chain\n\n")
	if len(ag.Spec.Signers) == 0 && len(sigs) == 0 {
		b.WriteString("_No signatories configured yet._\n\n")
	} else {
		sigByEmail := make(map[string]contracts.Signature, len(sigs))
		for _, s := range sigs {
			sigByEmail[contracts.NormalizeEmail(s.SignerEmail)] = s
		}
		b.WriteString("| Signer | Role | Email | Status | Signed At | Entry Hash |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
		for _, sp := range ag.Spec.Signers {
			if rec, ok := sigByEmail[contracts.NormalizeEmail(sp.Email)]; ok {
				fmt.Fprintf(&b, "| %s | %s | %s | `signed` | %s | `%s` |\n",
					mdEscapeCell(rec.SignerName),
					mdEscapeCell(rec.SignerRole),
					mdEscapeCell(rec.SignerEmail),
					rec.SignedAt.UTC().Format(time.RFC3339),
					shortSHA(rec.EntryHash),
				)
			} else {
				fmt.Fprintf(&b, "| %s | %s | %s | `pending` | — | — |\n",
					mdEscapeCell(sp.Name),
					mdEscapeCell(sp.Role),
					mdEscapeCell(sp.Email),
				)
			}
		}
		b.WriteString("\n")
	}

	if in.IncludeBody && strings.TrimSpace(ag.Spec.BodyMarkdown) != "" {
		b.WriteString("## Contract Clauses Snapshot\n\n")
		b.WriteString(strings.TrimSpace(ag.Spec.BodyMarkdown))
		b.WriteString("\n\n")
	}

	if len(events) > 0 {
		b.WriteString("## Recent Immutable Audit Events\n\n")
		b.WriteString("| Timestamp (UTC) | Event | Actor | Detail |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		limit := len(events)
		if limit > 15 {
			limit = 15
		}
		for _, ev := range events[:limit] {
			fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n",
				ev.CreatedAt.UTC().Format(time.RFC3339),
				mdEscapeCell(ev.EventType),
				mdEscapeCell(ev.Actor),
				mdEscapeCell(ev.Detail),
			)
		}
		b.WriteString("\n")
	}

	return b.String()
}

func publishRedlineDocAction(ctx context.Context, db *database.DB, call addon.Call, name string, in publishRedlineDocInput) (*publishRedlineDocResult, error) {
	if strings.TrimSpace(name) == "" {
		return nil, &httpActionError{Status: http.StatusBadRequest, Code: "BadInput", Message: "agreement name is required"}
	}
	ag, err := loadAgreement(ctx, call, name)
	if err != nil {
		return nil, err
	}

	var sigs []contracts.Signature
	var events []contracts.Event
	if db != nil {
		ws := db.Workspace(call.Cluster)
		sigs, err = contracts.ListSignatures(ctx, ws, string(ag.UID))
		if err != nil {
			return nil, &dbError{err: err}
		}
		events, err = contracts.ListEvents(ctx, ws, string(ag.UID), 25)
		if err != nil {
			return nil, &dbError{err: err}
		}
	}

	chain := contracts.VerifySignatureChain(sigs)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Redline & Contract Summary: %s", ag.Spec.Title)
	}
	library := resolveWorksuiteLibrary(ctx, call, in.Library)
	docName := suffixedDNSName("redline", ag.Name)
	markdown := buildRedlineDocMarkdown(ag, sigs, events, chain, in, time.Now().UTC())

	if !callerCanAccessExternal(ctx, call, worksuiteLibrariesGVR, "create-document", library, "create") ||
		!callerCanAccessExternal(ctx, call, worksuiteDocumentsGVR, "", "", "create") {
		return &publishRedlineDocResult{
			Available:       false,
			Reason:          "Worksuite document creation permission not granted for caller in this workspace",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Agreement:       ag,
		}, nil
	}

	if call.Config == nil {
		return &publishRedlineDocResult{
			Available:       false,
			Reason:          "workspace verbcall client is not configured",
			Document:        docName,
			Title:           title,
			Library:         library,
			PreviewMarkdown: markdown,
			Agreement:       ag,
		}, nil
	}

	var out struct {
		Document struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"document"`
	}
	// Call virtual documentlibraries/<library>/create-document directly (never pre-GET documentlibraries/default).
	err = callVerb(ctx, call.Config, worksuiteLibrariesGVR, library, "create-document", map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}, &out)
	if err != nil {
		if isPlatformUnavailable(err) {
			return &publishRedlineDocResult{
				Available:       false,
				Reason:          fmt.Sprintf("Worksuite is unavailable via add-on service account: %s", unavailableReason(err)),
				Document:        docName,
				Title:           title,
				Library:         library,
				PreviewMarkdown: markdown,
				Agreement:       ag,
			}, nil
		}
		var ve *verbcall.Error
		if errors.As(err, &ve) {
			if ve.Status >= 400 && ve.Status < 500 {
				return nil, &httpActionError{
					Status:  ve.Status,
					Code:    "WorksuitePublishFailed",
					Message: ve.Error(),
				}
			}
			return nil, &httpActionError{
				Status:  http.StatusBadGateway,
				Code:    "WorksuitePublishFailed",
				Message: ve.Error(),
			}
		}
		return nil, &httpActionError{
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

	agCopy := ag.DeepCopy()
	if agCopy.Annotations == nil {
		agCopy.Annotations = map[string]string{}
	}
	agCopy.Annotations[annotationRedlineDoc] = finalName
	agCopy.Annotations[annotationRedlineDocTitle] = finalTitle
	agCopy.Annotations[annotationRedlineDocLibrary] = library
	if updated, uErr := saveAgreement(ctx, call, agCopy); uErr == nil {
		agCopy = updated
	}

	if db != nil {
		_, _ = contracts.AppendEvent(ctx, db.Workspace(call.Cluster), contracts.AppendEventInput{
			AgreementUID:  string(agCopy.UID),
			AgreementName: agCopy.Name,
			Actor:         callerName(call),
			EventType:     "redline_published",
			Detail:        fmt.Sprintf("Published Worksuite redline/summary doc %q in library %q.", finalName, library),
		})
	}

	return &publishRedlineDocResult{
		Available:       true,
		Document:        finalName,
		Title:           finalTitle,
		Library:         library,
		PreviewMarkdown: markdown,
		Agreement:       agCopy,
	}, nil
}

func handlePublishRedlineDoc(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, call.Name, "update"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in publishRedlineDocInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, err := publishRedlineDocAction(r.Context(), db, call, call.Name, in)
		if err != nil {
			writeActionError(w, r, err)
			return
		}
		addon.Result(w, res)
	}
}
