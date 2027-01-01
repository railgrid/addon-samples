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
	"encoding/json"
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_invoices",
			Description: "List invoices in this workspace with exact integer-cents totals, overdue status, and aging bucket. Optionally filter by state, customerRef, or overdueOnly.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":       map[string]any{"type": "string", "enum": []string{"draft", "issued", "partially_paid", "paid", "voided"}, "description": "Filter by invoice state."},
					"customerRef": map[string]any{"type": "string", "description": "Filter by CustomerAccount object name."},
					"overdueOnly": map[string]any{"type": "boolean", "description": "Only return overdue open invoices."},
					"query":       map[string]any{"type": "string", "description": "Case-insensitive keyword matching invoice number, object name, or customer name."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					State       string `json:"state"`
					CustomerRef string `json:"customerRef"`
					OverdueOnly bool   `json:"overdueOnly"`
					Query       string `json:"query"`
				}
				if err := decodeJSON(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, "invoices", "list", ""); err != nil {
					return nil, err
				}
				now := time.Now().UTC()
				invoices, customers, _, _, err := buildEnrichedInvoices(ctx, db, call, now)
				if err != nil {
					return nil, err
				}
				cnames := make(map[string]string, len(customers))
				for _, c := range customers {
					cnames[c.Name] = c.Spec.DisplayName
				}
				q := strings.ToLower(strings.TrimSpace(in.Query))
				items := make([]map[string]any, 0, len(invoices))
				for _, inv := range invoices {
					state := invoicing.EffectiveState(inv.Spec.State)
					if in.State != "" && string(state) != in.State {
						continue
					}
					if in.CustomerRef != "" && inv.Spec.CustomerRef != in.CustomerRef {
						continue
					}
					if in.OverdueOnly && !inv.Status.Overdue {
						continue
					}
					cname := cnames[inv.Spec.CustomerRef]
					if q != "" &&
						!strings.Contains(strings.ToLower(inv.Name), q) &&
						!strings.Contains(strings.ToLower(inv.Spec.InvoiceNumber), q) &&
						!strings.Contains(strings.ToLower(cname), q) &&
						!strings.Contains(strings.ToLower(inv.Spec.CustomerRef), q) {
						continue
					}
					items = append(items, map[string]any{
						"name":            inv.Name,
						"invoiceNumber":   inv.Spec.InvoiceNumber,
						"customerRef":     inv.Spec.CustomerRef,
						"customerName":    cnames[inv.Spec.CustomerRef],
						"currency":        defaultCurrency(inv.Spec.Currency),
						"state":           state,
						"issuedAt":        inv.Spec.IssuedAt,
						"dueAt":           inv.Spec.DueAt,
						"lineItemCount":   inv.Status.LineItemCount,
						"subtotalCents":   inv.Status.SubtotalCents,
						"taxCents":        inv.Status.TaxCents,
						"totalCents":      inv.Status.TotalCents,
						"paidCents":       inv.Status.PaidCents,
						"balanceDueCents": inv.Status.BalanceDueCents,
						"overdue":         inv.Status.Overdue,
						"daysPastDue":     inv.Status.DaysPastDue,
						"agingBucket":     invoicing.ClassifyAging(inv.Spec.DueAt, inv.Status.BalanceDueCents, state, now),
					})
				}
				return map[string]any{"asOf": now.Format("2006-01-02"), "invoices": items}, nil
			},
		},
		{
			Name:        "get_invoice",
			Description: "Get one invoice with its customer account, line items, payment ledger, exact integer-cents totals, and aging status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Invoice object name."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decodeJSON(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Name) == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := checkAllowed(ctx, call, "invoices", "get", in.Name); err != nil {
					return nil, err
				}
				return loadInvoiceDetail(ctx, db, call, in.Name, time.Now().UTC())
			},
		},
		{
			Name:        "create_invoice",
			Description: "Create a new draft invoice referencing a CustomerAccount.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":                map[string]any{"type": "string", "description": "DNS-safe object name for the invoice (e.g. inv-2026-0042)."},
					"invoiceNumber":       map[string]any{"type": "string", "description": "Human-readable invoice number (e.g. INV-2026-0042)."},
					"customerRef":         map[string]any{"type": "string", "description": "CustomerAccount object name."},
					"currency":            map[string]any{"type": "string", "description": "ISO 4217 currency code (default USD)."},
					"taxRateBps":          map[string]any{"type": "integer", "minimum": 0, "maximum": 10000, "description": "Tax rate in basis points (e.g. 825 for 8.25%)."},
					"dueAt":               map[string]any{"type": "string", "description": "Optional due date in YYYY-MM-DD format."},
					"notes":               map[string]any{"type": "string", "description": "Optional invoice notes."},
					"paymentInstructions": map[string]any{"type": "string", "description": "Optional wire/ACH remittance instructions."},
				},
				"required":             []string{"name", "invoiceNumber", "customerRef"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name                string `json:"name"`
					InvoiceNumber       string `json:"invoiceNumber"`
					CustomerRef         string `json:"customerRef"`
					Currency            string `json:"currency"`
					TaxRateBps          int    `json:"taxRateBps"`
					DueAt               string `json:"dueAt"`
					Notes               string `json:"notes"`
					PaymentInstructions string `json:"paymentInstructions"`
				}
				if err := decodeJSON(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, "invoices", "create", ""); err != nil {
					return nil, err
				}
				if err := invoicing.ValidateTaxRateBps(in.TaxRateBps); err != nil {
					return nil, err
				}
				if err := invoicing.ValidateDate(in.DueAt); err != nil {
					return nil, err
				}
				currency := strings.ToUpper(strings.TrimSpace(in.Currency))
				if currency == "" {
					currency = "USD"
				}
				inv := &invv1alpha1.Invoice{
					TypeMeta: metav1.TypeMeta{
						APIVersion: invv1alpha1.GroupName + "/" + invv1alpha1.Version,
						Kind:       "Invoice",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name: strings.TrimSpace(in.Name),
					},
					Spec: invv1alpha1.InvoiceSpec{
						InvoiceNumber:       strings.TrimSpace(in.InvoiceNumber),
						CustomerRef:         strings.TrimSpace(in.CustomerRef),
						Currency:            currency,
						State:               invv1alpha1.InvoiceStateDraft,
						TaxRateBps:          in.TaxRateBps,
						DueAt:               strings.TrimSpace(in.DueAt),
						Notes:               in.Notes,
						PaymentInstructions: in.PaymentInstructions,
					},
				}
				u, err := toUnstructured(inv)
				if err != nil {
					return nil, err
				}
				created, err := call.Workspace.Resource(invoicesGVR).Create(ctx, u, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				var out invv1alpha1.Invoice
				if err := fromUnstructured(created, &out); err != nil {
					return nil, err
				}
				return out, nil
			},
		},
		{
			Name:        "add_invoice_line",
			Description: "Add a line item to a draft invoice using exact integer-cents unit price.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":           map[string]any{"type": "string", "description": "Invoice object name."},
					"description":    map[string]any{"type": "string", "description": "Line item description."},
					"quantity":       map[string]any{"type": "integer", "minimum": 1, "description": "Positive integer quantity."},
					"unitPriceCents": map[string]any{"type": "integer", "minimum": 0, "description": "Unit price in integer cents (e.g. 12500 = $125.00)."},
				},
				"required":             []string{"name", "description", "quantity", "unitPriceCents"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name           string `json:"name"`
					Description    string `json:"description"`
					Quantity       int    `json:"quantity"`
					UnitPriceCents int64  `json:"unitPriceCents"`
				}
				if err := decodeJSON(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, "invoices", "update", in.Name); err != nil {
					return nil, err
				}
				return execAddLine(ctx, db, call, in.Name, addLineInput{
					Description:    in.Description,
					Quantity:       in.Quantity,
					UnitPriceCents: in.UnitPriceCents,
				})
			},
		},
		{
			Name:        "issue_invoice",
			Description: "Freeze a draft invoice's line items and transition it to issued. Stamps issuedAt and defaults dueAt from customer payment terms.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "description": "Invoice object name."},
					"issuedAt": map[string]any{"type": "string", "description": "Optional issue date YYYY-MM-DD (defaults to today UTC)."},
					"dueAt":    map[string]any{"type": "string", "description": "Optional due date YYYY-MM-DD (defaults to issuedAt + customer paymentTermsDays)."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name     string `json:"name"`
					IssuedAt string `json:"issuedAt"`
					DueAt    string `json:"dueAt"`
				}
				if err := decodeJSON(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, "invoices", "update", in.Name); err != nil {
					return nil, err
				}
				return execIssue(ctx, db, call, in.Name, issueInput{IssuedAt: in.IssuedAt, DueAt: in.DueAt})
			},
		},
		{
			Name:        "record_invoice_payment",
			Description: "Record a payment against an issued or partially_paid invoice. Rejects overpayments beyond balanceDueCents.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":        map[string]any{"type": "string", "description": "Invoice object name."},
					"amountCents": map[string]any{"type": "integer", "minimum": 1, "description": "Payment amount in integer cents."},
					"method":      map[string]any{"type": "string", "enum": invoicing.ValidPaymentMethods, "description": "Payment method."},
					"reference":   map[string]any{"type": "string", "description": "Optional bank/ACH/check reference."},
					"note":        map[string]any{"type": "string", "description": "Optional payment note."},
					"paidAt":      map[string]any{"type": "string", "description": "Optional payment date (YYYY-MM-DD or RFC 3339)."},
				},
				"required":             []string{"name", "amountCents", "method"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name        string `json:"name"`
					AmountCents int64  `json:"amountCents"`
					Method      string `json:"method"`
					Reference   string `json:"reference"`
					Note        string `json:"note"`
					PaidAt      string `json:"paidAt"`
				}
				if err := decodeJSON(arguments, &in); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, "invoices", "update", in.Name); err != nil {
					return nil, err
				}
				return execRecordPayment(ctx, db, call, in.Name, recordPaymentInput{
					AmountCents: in.AmountCents,
					Method:      in.Method,
					Reference:   in.Reference,
					Note:        in.Note,
					PaidAt:      in.PaidAt,
				})
			},
		},
		{
			Name:        "get_ar_aging",
			Description: "Get the workspace Accounts Receivable aging report across Current, 1-30d, 31-60d, 61-90d, and 90d+ buckets with per-customer breakdowns.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := checkAllowed(ctx, call, "invoices", "list", ""); err != nil {
					return nil, err
				}
				if err := checkAllowed(ctx, call, "customeraccounts", "list", ""); err != nil {
					return nil, err
				}
				return buildAgingReport(ctx, db, call, time.Now().UTC())
			},
		},
		{
			Name:        "get_integrations",
			Description: "Inspect which optional platform add-ons (Worksuite, Agents) are bound and accessible in this workspace.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := checkAllowed(ctx, call, "invoices", "list", ""); err != nil {
					return nil, err
				}
				return gatherIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_statement_doc",
			Description: "Publish an Account Statement Markdown document for an invoice into Worksuite. When Worksuite is unavailable, returns available=false with previewMarkdown.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":                    map[string]any{"type": "string", "description": "Invoice object name."},
					"library":                 map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (defaults to default)."},
					"title":                   map[string]any{"type": "string", "description": "Optional statement document title."},
					"notes":                   map[string]any{"type": "string", "description": "Optional account note included at the top of the statement."},
					"includeCustomerInvoices": map[string]any{"type": "boolean", "description": "Include all non-voided invoices for the same customer account."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name                    string `json:"name"`
					Library                 string `json:"library"`
					Title                   string `json:"title"`
					Notes                   string `json:"notes"`
					IncludeCustomerInvoices bool   `json:"includeCustomerInvoices"`
				}
				if err := decodeJSON(arguments, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Name) == "" {
					return nil, fmt.Errorf("name is required")
				}
				if err := checkAllowed(ctx, call, "invoices", "update", in.Name); err != nil {
					return nil, err
				}
				return execPublishStatementDoc(ctx, db, call, in.Name, publishStatementDocInput{
					Library:                 in.Library,
					Title:                   in.Title,
					Notes:                   in.Notes,
					IncludeCustomerInvoices: in.IncludeCustomerInvoices,
				})
			},
		},
	}
}
