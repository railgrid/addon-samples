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
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/expenses/expenses"
)

const (
	worksuiteGroup       = "worksuite.railgrid.ai"
	worksuiteVersion     = "v1alpha1"
	defaultDocLibrary    = "default"
	agentsGroup          = "agents.ai.railgrid.ai"
	agentsVersion        = "v1alpha1"
	auditPacketMaxTitle  = 160
	auditPacketMaxDocLen = 63
)

var (
	worksuiteDocumentsGVR = schema.GroupVersionResource{
		Group:    worksuiteGroup,
		Version:  worksuiteVersion,
		Resource: "documents",
	}
	worksuiteLibrariesGVR = schema.GroupVersionResource{
		Group:    worksuiteGroup,
		Version:  worksuiteVersion,
		Resource: "documentlibraries",
	}
	agentsGVR = schema.GroupVersionResource{
		Group:    agentsGroup,
		Version:  agentsVersion,
		Resource: "agents",
	}
	nonDNSLabelChars = regexp.MustCompile(`[^a-z0-9-]+`)
)

// IntegrationStatus describes the availability of one optional platform add-on.
type IntegrationStatus struct {
	Available bool     `json:"available"`
	Count     int      `json:"count"`
	Reason    string   `json:"reason,omitempty"`
	Items     []string `json:"items,omitempty"`
}

// IntegrationsResponse is returned by GET /integrations and get_integrations.
type IntegrationsResponse struct {
	Worksuite IntegrationStatus `json:"worksuite"`
	Agents    IntegrationStatus `json:"agents"`
}

// AuditPacketInput specifies optional overrides when publishing an audit packet to Worksuite.
type AuditPacketInput struct {
	Title        string `json:"title,omitempty"`
	DocumentName string `json:"documentName,omitempty"`
	ParentName   string `json:"parentName,omitempty"`
}

// AuditPacketResult is always returned with HTTP 200 (except auth/input/not-found failures).
// When Worksuite is unavailable, Available is false and PreviewMarkdown carries the full packet
// so the UI can offer "Publish with your session", Copy Markdown, and Download .md.
type AuditPacketResult struct {
	Available       bool           `json:"available"`
	Reason          string         `json:"reason,omitempty"`
	Title           string         `json:"title"`
	DocumentName    string         `json:"documentName"`
	Document        map[string]any `json:"document,omitempty"`
	PreviewMarkdown string         `json:"previewMarkdown"`
}

func isIntegrationUnavailable(err error) bool {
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
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) {
		switch vcErr.Status {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed:
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"no client config",
		"no matches for kind",
		"http 401",
		"http 403",
		"http 404",
		"http 405",
		"could not find the requested resource",
		"is not registered",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

type allowFunc func(context.Context, authorizationv1.ResourceAttributes) (bool, error)

func probeIntegrations(ctx context.Context, call addon.Call) IntegrationsResponse {
	return probeIntegrationsWith(ctx, call, call.Allowed)
}

func probeIntegrationsWith(ctx context.Context, call addon.Call, allow allowFunc) IntegrationsResponse {
	return IntegrationsResponse{
		Worksuite: probeWorksuiteWith(ctx, call, allow),
		Agents:    probeAgentsWith(ctx, call, allow),
	}
}

func probeWorksuiteWith(ctx context.Context, call addon.Call, allow allowFunc) IntegrationStatus {
	allowedList, err := allow(ctx, authorizationv1.ResourceAttributes{
		Group:    worksuiteGroup,
		Version:  worksuiteVersion,
		Resource: "documents",
		Verb:     "list",
	})
	if err != nil {
		return IntegrationStatus{Available: false, Reason: "worksuite authorization check failed"}
	}
	if !allowedList {
		return IntegrationStatus{Available: false, Reason: "caller lacks permission to list worksuite documents"}
	}

	if call.Config != nil {
		allowedVerb, err := allow(ctx, authorizationv1.ResourceAttributes{
			Group:       worksuiteGroup,
			Version:     worksuiteVersion,
			Resource:    "documentlibraries",
			Subresource: "list-documents",
			Name:        defaultDocLibrary,
			Verb:        "create",
		})
		if err == nil && allowedVerb {
			var listResp struct {
				Items []struct {
					Name  string `json:"name"`
					Title string `json:"title"`
				} `json:"items"`
			}
			callErr := verbcall.Call(ctx, call.Config, worksuiteLibrariesGVR, defaultDocLibrary, "list-documents", map[string]any{"limit": 100}, &listResp)
			if callErr == nil {
				names := make([]string, 0, min(len(listResp.Items), 10))
				for _, item := range listResp.Items {
					if len(names) >= 10 {
						break
					}
					if item.Title != "" {
						names = append(names, item.Title)
					} else if item.Name != "" {
						names = append(names, item.Name)
					}
				}
				return IntegrationStatus{
					Available: true,
					Count:     len(listResp.Items),
					Items:     names,
				}
			}
			if !isIntegrationUnavailable(callErr) {
				return IntegrationStatus{Available: false, Reason: callErr.Error()}
			}
		}
	}

	if call.Workspace == nil {
		return IntegrationStatus{Available: false, Reason: "worksuite client unavailable"}
	}
	list, err := call.Workspace.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		if isIntegrationUnavailable(err) {
			return IntegrationStatus{Available: false, Reason: "worksuite is not bound or accessible in this workspace"}
		}
		return IntegrationStatus{Available: false, Reason: err.Error()}
	}
	names := make([]string, 0, min(len(list.Items), 10))
	for _, item := range list.Items {
		if len(names) >= 10 {
			break
		}
		names = append(names, item.GetName())
	}
	return IntegrationStatus{
		Available: true,
		Count:     len(list.Items),
		Items:     names,
	}
}

func probeAgentsWith(ctx context.Context, call addon.Call, allow allowFunc) IntegrationStatus {
	allowed, err := allow(ctx, authorizationv1.ResourceAttributes{
		Group:    agentsGroup,
		Version:  agentsVersion,
		Resource: "agents",
		Verb:     "list",
	})
	if err != nil {
		return IntegrationStatus{Available: false, Reason: "agents authorization check failed"}
	}
	if !allowed {
		return IntegrationStatus{Available: false, Reason: "caller lacks permission to list agents"}
	}
	if call.Workspace == nil {
		return IntegrationStatus{Available: false, Reason: "agents client unavailable"}
	}
	list, err := call.Workspace.Resource(agentsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		if isIntegrationUnavailable(err) {
			return IntegrationStatus{Available: false, Reason: "agents add-on is not bound or accessible in this workspace"}
		}
		return IntegrationStatus{Available: false, Reason: err.Error()}
	}
	names := make([]string, 0, min(len(list.Items), 10))
	for _, item := range list.Items {
		if len(names) >= 10 {
			break
		}
		names = append(names, item.GetName())
	}
	return IntegrationStatus{
		Available: true,
		Count:     len(list.Items),
		Items:     names,
	}
}

func sanitizeDocName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonDNSLabelChars.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > auditPacketMaxDocLen {
		s = strings.TrimRight(s[:auditPacketMaxDocLen], "-")
	}
	if s == "" {
		return "expense-audit-packet"
	}
	return s
}

func handlePublishAuditPacket(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := allowVerb(r.Context(), call, call.Name, "publish-audit-packet"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		if err := mayReadReports(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in AuditPacketInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, err := publishAuditPacket(r.Context(), db, call, call.Name, callerName(call), in)
		if err != nil {
			respondDomainError(w, r, err)
			return
		}
		addon.Result(w, res)
	}
}

func publishAuditPacket(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor string,
	in AuditPacketInput,
) (AuditPacketResult, error) {
	return publishAuditPacketWith(ctx, db, call, reportName, actor, in, call.Allowed)
}

func publishAuditPacketWith(
	ctx context.Context,
	db *database.DB,
	call addon.Call,
	reportName, actor string,
	in AuditPacketInput,
	allow allowFunc,
) (AuditPacketResult, error) {
	report, err := getReportDyn(ctx, call, reportName)
	if err != nil {
		return AuditPacketResult{}, err
	}
	var policy *expensesv1alpha1.ExpensePolicy
	if report.Spec.PolicyRef != "" {
		if ok, pErr := allow(ctx, authorizationv1.ResourceAttributes{
			Group:    expensePolicies.Group,
			Version:  expensePolicies.Version,
			Resource: expensePolicies.Resource,
			Name:     report.Spec.PolicyRef,
			Verb:     "get",
		}); pErr == nil && ok {
			policy, _ = getPolicyDyn(ctx, call, report.Spec.PolicyRef)
		}
	}
	ws := db.Workspace(call.Cluster)
	items, err := expenses.ListReportItems(ctx, ws, string(report.UID))
	if err != nil {
		return AuditPacketResult{}, err
	}
	audit, err := expenses.ListAudit(ctx, ws, string(report.UID), 100)
	if err != nil {
		return AuditPacketResult{}, err
	}

	preview := expenses.BuildAuditPacketMarkdown(report, policy, items, audit)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		base := strings.TrimSpace(report.Spec.Title)
		if base == "" {
			base = report.Name
		}
		title = "Audit Packet — " + base
	}
	if len(title) > auditPacketMaxTitle {
		title = strings.TrimSpace(title[:auditPacketMaxTitle])
	}
	docName := strings.TrimSpace(in.DocumentName)
	if docName == "" {
		docName = "expense-audit-" + report.Name
	}
	docName = sanitizeDocName(docName)

	fallback := func(reason string) AuditPacketResult {
		return AuditPacketResult{
			Available:       false,
			Reason:          reason,
			Title:           title,
			DocumentName:    docName,
			PreviewMarkdown: preview,
		}
	}

	if call.Config == nil {
		return fallback("Worksuite verb client is not configured in this runtime."), nil
	}

	allowedVerb, err := allow(ctx, authorizationv1.ResourceAttributes{
		Group:       worksuiteGroup,
		Version:     worksuiteVersion,
		Resource:    "documentlibraries",
		Subresource: "create-document",
		Name:        defaultDocLibrary,
		Verb:        "create",
	})
	if err != nil || !allowedVerb {
		return fallback("Your session does not have permission to call Worksuite create-document; use \"Publish with your session\" or download the Markdown packet."), nil
	}

	allowedDocCreate, err := allow(ctx, authorizationv1.ResourceAttributes{
		Group:    worksuiteGroup,
		Version:  worksuiteVersion,
		Resource: "documents",
		Verb:     "create",
	})
	if err != nil || !allowedDocCreate {
		return fallback("Your session does not have permission to create Worksuite documents; use \"Publish with your session\" or download the Markdown packet."), nil
	}

	payload := map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": preview,
	}
	if parent := strings.TrimSpace(in.ParentName); parent != "" {
		payload["parentName"] = parent
	}

	var createResp struct {
		Document map[string]any `json:"document"`
	}
	// Call the virtual documentlibraries/default/create-document verb directly (never pre-GET documentlibraries/default).
	if err := verbcall.Call(ctx, call.Config, worksuiteLibrariesGVR, defaultDocLibrary, "create-document", payload, &createResp); err != nil {
		if isIntegrationUnavailable(err) {
			return fallback(fmt.Sprintf("Worksuite is unavailable (%s). You can publish with your session, copy Markdown, or download .md.", err.Error())), nil
		}
		return AuditPacketResult{}, err
	}

	var totalCents int64
	for _, it := range items {
		totalCents += it.AmountCents
	}
	createdName := docName
	if n, ok := createResp.Document["name"].(string); ok && strings.TrimSpace(n) != "" {
		createdName = strings.TrimSpace(n)
	}
	_, _ = expenses.AppendAudit(
		ctx, ws, string(report.UID), report.Name, actor,
		"audit_packet_published",
		fmt.Sprintf("Published Worksuite audit packet %q (%s)", title, createdName),
		totalCents,
	)

	return AuditPacketResult{
		Available:       true,
		Title:           title,
		DocumentName:    createdName,
		Document:        createResp.Document,
		PreviewMarkdown: preview,
	}, nil
}
