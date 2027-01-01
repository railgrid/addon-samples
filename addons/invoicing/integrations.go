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

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const (
	maxIntegrationItems     = 50
	defaultWorksuiteLibrary = "default"

	annotationStatementDoc        = "invoicing.samples.railgrid.ai/statement-doc"
	annotationStatementDocTitle   = "invoicing.samples.railgrid.ai/statement-doc-title"
	annotationStatementDocLibrary = "invoicing.samples.railgrid.ai/statement-doc-library"
)

var (
	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}

	agentsAgentsGVR = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentsRunsGVR   = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}
)

type verbCaller func(ctx context.Context, config *rest.Config, gvr schema.GroupVersionResource, name, verb string, input, out any) error

// callVerb is swappable in tests so Worksuite virtual-library behavior can be verified without kcp.
var callVerb verbCaller = verbcall.Call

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

func nestedString(u *unstructured.Unstructured, fields ...string) string {
	v, ok, _ := unstructured.NestedString(u.Object, fields...)
	if !ok {
		return ""
	}
	return v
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
	Agents    agentsIntegrationStatus    `json:"agents"`
}

func mayAccessExternal(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, subresource, name, verb string) bool {
	allowed, err := allowAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:       gvr.Group,
		Version:     gvr.Version,
		Resource:    gvr.Resource,
		Subresource: subresource,
		Name:        name,
		Verb:        verb,
	})
	return err == nil && allowed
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
	canListDocs := mayAccessExternal(ctx, call, worksuiteDocumentsGVR, "", "", "list")
	canListLibs := mayAccessExternal(ctx, call, worksuiteLibrariesGVR, "", "", "list")
	if !canListDocs && !canListLibs {
		out.Reason = "permission not granted in this workspace"
		return out
	}
	var docsErr, libsErr error
	var docs, libs *unstructured.UnstructuredList
	if canListDocs {
		docs, docsErr = call.Workspace.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{})
	} else {
		docsErr = apierrors.NewForbidden(worksuiteDocumentsGVR.GroupResource(), "", errors.New("forbidden"))
	}
	if canListLibs {
		libs, libsErr = call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{})
	} else {
		libsErr = apierrors.NewForbidden(worksuiteLibrariesGVR.GroupResource(), "", errors.New("forbidden"))
	}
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
		lib := defaultWorksuiteLibrary
		if len(out.Libraries) > 0 && out.Libraries[0].Name != "" {
			lib = out.Libraries[0].Name
		}
		if mayAccessExternal(ctx, call, worksuiteLibrariesGVR, "list-documents", lib, "create") {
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

func probeAgents(ctx context.Context, call addon.Call) agentsIntegrationStatus {
	out := agentsIntegrationStatus{
		Agents: []agentSummary{},
	}
	if call.Workspace == nil {
		out.Reason = "workspace client unavailable"
		return out
	}
	if !mayAccessExternal(ctx, call, agentsAgentsGVR, "", "", "list") {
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

	if mayAccessExternal(ctx, call, agentsRunsGVR, "", "", "list") {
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
	wg.Add(2)
	go func() { defer wg.Done(); resp.Worksuite = probeWorksuite(probeCtx, call) }()
	go func() { defer wg.Done(); resp.Agents = probeAgents(probeCtx, call) }()
	wg.Wait()
	return resp
}

func resolveWorksuiteLibrary(ctx context.Context, call addon.Call, requested string) string {
	if trimmed := strings.TrimSpace(requested); trimmed != "" {
		return trimmed
	}
	if call.Workspace != nil && mayAccessExternal(ctx, call, worksuiteLibrariesGVR, "", "", "list") {
		if list, err := call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{}); err == nil && len(list.Items) > 0 {
			sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].GetName() < list.Items[j].GetName() })
			return list.Items[0].GetName()
		}
	}
	// Never pre-GET documentlibraries/default; Worksuite serves it virtually.
	return defaultWorksuiteLibrary
}

func shortRand() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func sanitizeDNSName(raw string) string {
	var sb strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
			prevDash = false
		} else if !prevDash && sb.Len() > 0 {
			sb.WriteByte('-')
			prevDash = true
		}
	}
	return strings.TrimRight(sb.String(), "-")
}

func statementDocDNSName(invoiceName string) string {
	base := sanitizeDNSName("statement-" + invoiceName)
	if len(base) > 54 {
		base = strings.TrimRight(base[:54], "-")
	}
	if base == "" {
		base = "statement"
	}
	return base + "-" + shortRand()
}

type publishStatementDocInput struct {
	Library                 string `json:"library,omitempty"`
	Title                   string `json:"title,omitempty"`
	Notes                   string `json:"notes,omitempty"`
	IncludeCustomerInvoices bool   `json:"includeCustomerInvoices,omitempty"`
}

type publishStatementDocResult struct {
	Available       bool                 `json:"available"`
	Reason          string               `json:"reason,omitempty"`
	Document        string               `json:"document,omitempty"`
	Title           string               `json:"title"`
	Library         string               `json:"library"`
	PreviewMarkdown string               `json:"previewMarkdown"`
	Invoice         *invv1alpha1.Invoice `json:"invoice,omitempty"`
}

func mdEscape(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func formatMoneyText(cents int64, currency string) string {
	curr := defaultCurrency(currency)
	switch strings.ToUpper(curr) {
	case "USD":
		return "$" + invoicing.FormatCents(cents)
	case "EUR":
		return "€" + invoicing.FormatCents(cents)
	case "GBP":
		return "£" + invoicing.FormatCents(cents)
	default:
		return invoicing.FormatCents(cents) + " " + curr
	}
}

func buildStatementMarkdown(
	detail *invoiceDetailDTO,
	title string,
	customerInvoices []invv1alpha1.Invoice,
	notes string,
	now time.Time,
) string {
	inv := detail.Invoice
	curr := defaultCurrency(inv.Spec.Currency)
	customerName := inv.Spec.CustomerRef
	if detail.Customer != nil && strings.TrimSpace(detail.Customer.Spec.DisplayName) != "" {
		customerName = detail.Customer.Spec.DisplayName
	}
	state := invoicing.EffectiveState(inv.Spec.State)

	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n", title)
	fmt.Fprintf(&sb, "- **Statement Date:** %s\n", now.UTC().Format("2006-01-02"))
	fmt.Fprintf(&sb, "- **Customer:** %s\n", customerName)
	if detail.Customer != nil {
		if detail.Customer.Spec.BillingEmail != "" {
			fmt.Fprintf(&sb, "- **Billing Email:** %s\n", detail.Customer.Spec.BillingEmail)
		}
		if detail.Customer.Spec.TaxID != "" {
			fmt.Fprintf(&sb, "- **Tax ID:** %s\n", detail.Customer.Spec.TaxID)
		}
		terms := detail.Customer.Spec.PaymentTermsDays
		if terms <= 0 {
			terms = 30
		}
		fmt.Fprintf(&sb, "- **Payment Terms:** Net %d days\n", terms)
	}
	fmt.Fprintf(&sb, "- **Invoice Number:** %s\n", inv.Spec.InvoiceNumber)
	fmt.Fprintf(&sb, "- **Status:** %s", state)
	if detail.Overdue {
		fmt.Fprintf(&sb, " (%d days overdue — %s)", detail.DaysPastDue, bucketLabel(detail.AgingBucket))
	}
	sb.WriteString("\n")
	if inv.Spec.IssuedAt != "" {
		fmt.Fprintf(&sb, "- **Issued:** %s\n", inv.Spec.IssuedAt)
	}
	if inv.Spec.DueAt != "" {
		fmt.Fprintf(&sb, "- **Due:** %s\n", inv.Spec.DueAt)
	}
	fmt.Fprintf(&sb, "- **Currency:** %s\n\n", curr)

	if trimmed := strings.TrimSpace(notes); trimmed != "" {
		sb.WriteString("## Account Note\n\n")
		sb.WriteString(trimmed + "\n\n")
	}

	sb.WriteString("## Line Items\n\n")
	if len(detail.LineItems) == 0 {
		sb.WriteString("_No line items recorded._\n\n")
	} else {
		sb.WriteString("| Description | Qty | Unit Price | Amount |\n")
		sb.WriteString("| --- | ---: | ---: | ---: |\n")
		for _, li := range detail.LineItems {
			fmt.Fprintf(&sb, "| %s | %d | %s | %s |\n",
				mdEscape(li.Description),
				li.Quantity,
				formatMoneyText(li.UnitPriceCents, curr),
				formatMoneyText(li.AmountCents, curr),
			)
		}
		sb.WriteString("\n")
	}

	taxPct := fmt.Sprintf("%d.%02d%%", inv.Spec.TaxRateBps/100, inv.Spec.TaxRateBps%100)
	sb.WriteString("## Summary Totals\n\n")
	sb.WriteString("| Item | Amount |\n")
	sb.WriteString("| --- | ---: |\n")
	fmt.Fprintf(&sb, "| Subtotal | %s |\n", formatMoneyText(detail.Totals.SubtotalCents, curr))
	fmt.Fprintf(&sb, "| Tax (%s) | %s |\n", taxPct, formatMoneyText(detail.Totals.TaxCents, curr))
	fmt.Fprintf(&sb, "| **Total** | **%s** |\n", formatMoneyText(detail.Totals.TotalCents, curr))
	fmt.Fprintf(&sb, "| Paid | %s |\n", formatMoneyText(detail.Totals.PaidCents, curr))
	fmt.Fprintf(&sb, "| **Balance Due** | **%s** |\n\n", formatMoneyText(detail.Totals.BalanceDueCents, curr))

	sb.WriteString("## Payment History\n\n")
	if len(detail.Payments) == 0 {
		sb.WriteString("_No payments recorded against this invoice._\n\n")
	} else {
		sb.WriteString("| Date | Method | Reference | Amount |\n")
		sb.WriteString("| --- | --- | --- | ---: |\n")
		for _, p := range detail.Payments {
			ref := p.Reference
			if ref == "" {
				ref = "—"
			}
			fmt.Fprintf(&sb, "| %s | %s | %s | %s |\n",
				p.PaidAt.UTC().Format("2006-01-02"),
				strings.ToUpper(p.Method),
				mdEscape(ref),
				formatMoneyText(p.AmountCents, curr),
			)
		}
		sb.WriteString("\n")
	}

	if len(customerInvoices) > 0 {
		sb.WriteString("## Customer Open Account Summary\n\n")
		sb.WriteString("| Invoice | State | Due Date | Total | Paid | Balance Due |\n")
		sb.WriteString("| --- | --- | --- | ---: | ---: | ---: |\n")
		var openTotal int64
		for _, ci := range customerInvoices {
			st := invoicing.EffectiveState(ci.Spec.State)
			if st == invv1alpha1.InvoiceStateVoided {
				continue
			}
			if invoicing.IsOpenState(st) {
				openTotal += ci.Status.BalanceDueCents
			}
			due := ci.Spec.DueAt
			if due == "" {
				due = "—"
			}
			cCurr := defaultCurrency(ci.Spec.Currency)
			fmt.Fprintf(&sb, "| %s | %s | %s | %s | %s | %s |\n",
				mdEscape(ci.Spec.InvoiceNumber),
				st,
				due,
				formatMoneyText(ci.Status.TotalCents, cCurr),
				formatMoneyText(ci.Status.PaidCents, cCurr),
				formatMoneyText(ci.Status.BalanceDueCents, cCurr),
			)
		}
		fmt.Fprintf(&sb, "\n**Total Open Customer Balance:** %s\n\n", formatMoneyText(openTotal, curr))
	}

	if strings.TrimSpace(inv.Spec.PaymentInstructions) != "" {
		sb.WriteString("## Remittance Instructions\n\n")
		sb.WriteString(strings.TrimSpace(inv.Spec.PaymentInstructions) + "\n\n")
	}
	if strings.TrimSpace(inv.Spec.Notes) != "" {
		sb.WriteString("## Invoice Notes\n\n")
		sb.WriteString(strings.TrimSpace(inv.Spec.Notes) + "\n")
	}
	return sb.String()
}

func execPublishStatementDoc(ctx context.Context, db *database.DB, call addon.Call, name string, in publishStatementDocInput) (publishStatementDocResult, error) {
	now := time.Now().UTC()
	detail, err := loadInvoiceDetail(ctx, db, call, name, now)
	if err != nil {
		return publishStatementDocResult{}, err
	}

	var customerInvoices []invv1alpha1.Invoice
	if in.IncludeCustomerInvoices && detail.Invoice.Spec.CustomerRef != "" {
		if allowed, aErr := allowAccess(ctx, call, authorizationv1.ResourceAttributes{
			Group:    invv1alpha1.GroupName,
			Version:  invv1alpha1.Version,
			Resource: "invoices",
			Verb:     "list",
		}); aErr == nil && allowed {
			if allInvs, _, _, _, lErr := buildEnrichedInvoices(ctx, db, call, now); lErr == nil {
				for _, ci := range allInvs {
					if ci.Spec.CustomerRef == detail.Invoice.Spec.CustomerRef {
						customerInvoices = append(customerInvoices, ci)
					}
				}
			}
		}
	}

	customerName := detail.Invoice.Spec.CustomerRef
	if detail.Customer != nil && strings.TrimSpace(detail.Customer.Spec.DisplayName) != "" {
		customerName = detail.Customer.Spec.DisplayName
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Account Statement: %s — %s", customerName, detail.Invoice.Spec.InvoiceNumber)
	}
	markdown := buildStatementMarkdown(detail, title, customerInvoices, in.Notes, now)
	lib := resolveWorksuiteLibrary(ctx, call, in.Library)

	if call.Config == nil {
		return publishStatementDocResult{
			Available:       false,
			Reason:          "Worksuite is not connected in this workspace.",
			Title:           title,
			Library:         lib,
			PreviewMarkdown: markdown,
		}, nil
	}
	if !mayAccessExternal(ctx, call, worksuiteLibrariesGVR, "create-document", lib, "create") ||
		!mayAccessExternal(ctx, call, worksuiteDocumentsGVR, "", "", "create") {
		return publishStatementDocResult{
			Available:       false,
			Reason:          "permission not granted to create Worksuite documents in this workspace",
			Title:           title,
			Library:         lib,
			PreviewMarkdown: markdown,
		}, nil
	}

	docName := statementDocDNSName(detail.Invoice.Name)
	payload := map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}
	var result struct {
		Document struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"document"`
	}
	if err := callVerb(ctx, call.Config, worksuiteLibrariesGVR, lib, "create-document", payload, &result); err != nil {
		if isPlatformUnavailable(err) {
			return publishStatementDocResult{
				Available:       false,
				Reason:          unavailableReason(err),
				Title:           title,
				Library:         lib,
				PreviewMarkdown: markdown,
			}, nil
		}
		return publishStatementDocResult{}, err
	}

	createdDoc := strings.TrimSpace(result.Document.Name)
	if createdDoc == "" {
		createdDoc = docName
	}

	inv := detail.Invoice
	if inv.Annotations == nil {
		inv.Annotations = make(map[string]string)
	}
	inv.Annotations[annotationStatementDoc] = createdDoc
	inv.Annotations[annotationStatementDocTitle] = title
	inv.Annotations[annotationStatementDocLibrary] = lib
	if updated, uErr := updateInvoiceSpec(ctx, call, inv); uErr == nil {
		inv = updated
	}

	return publishStatementDocResult{
		Available:       true,
		Document:        createdDoc,
		Title:           title,
		Library:         lib,
		PreviewMarkdown: markdown,
		Invoice:         inv,
	}, nil
}
