---
name: billing-ar-ops
description: Manage wholesale invoicing, exact integer-cents line items, payment reconciliation, A/R aging buckets, and Worksuite account statements.
tags: [invoicing, billing, ar, finance]
---

# Billing & Accounts Receivable Operations

Use this skill when helping Finance, Operations, or Account Managers draft invoices, track collections, reconcile payments, analyze A/R aging, or publish account statements in Railgrid.

## Available Tools

1. **Inspect Receivables & Aging:**
   - Call `list_invoices` (supports optional `state`, `customerRef`, `overdueOnly`, and keyword `query`) to review invoices with exact integer-cents totals, overdue status, and aging buckets.
   - Call `get_invoice` to inspect a single invoice's customer profile, line items, payment ledger, totals, and overdue status.
   - Call `get_ar_aging` to retrieve the workspace A/R aging distribution (`Current`, `1–30d`, `31–60d`, `61–90d`, `90d+`, plus `0–30d` rollup), cash collection stats (`collected30dCents`, `collected90dCents`, `collectionRateBps`, `averageDaysToPay`), 6-month collection trend, and per-customer balance breakdown.
   - Call `get_integrations` to check whether Worksuite and Agents are bound in this workspace.

2. **Create, Edit & Issue Invoices:**
   - Call `create_invoice` to create a new draft invoice referencing an existing `CustomerAccount`.
   - Call `add_invoice_line` to add billable rows using exact integer `unitPriceCents` (e.g. `12500` = `$125.00`). Line items can only be mutated while the invoice is `draft`.
   - Call `issue_invoice` to freeze line items and transition a draft invoice to `issued`. Stamps `issuedAt` (defaults to today UTC) and computes `dueAt` from the customer's `paymentTermsDays` if omitted.

3. **Record Payments Safely:**
   - Call `record_invoice_payment` against `issued` or `partially_paid` invoices using `ach`, `wire`, `card`, `check`, or `credit`.
   - Overpayments strictly exceeding `balanceDueCents` are rejected with HTTP 409 (`Overpayment`).
   - Exact settlement transitions the invoice to `paid`; partial payments move it to `partially_paid`.

4. **Publish Account Statements (Worksuite):**
   - Call `publish_statement_doc` to publish a Markdown Account Statement document into Worksuite via `documentlibraries/default/create-document`.
   - If Worksuite is not bound or accessible in the workspace, the tool returns `{ available: false, reason, previewMarkdown }`. Present `previewMarkdown` cleanly so the user can publish with their session, copy, or download it as `.md`.

## Exact Integer-Cents & Rounding Rules

- All amounts use `int`/`int64` cents — never floating-point arithmetic.
- Tax is computed in basis points with half-up rounding: `(subtotalCents * taxRateBps + 5000) / 10000`.
- When drafting overdue reminder emails for customers, clearly cite the invoice number, issue/due dates, days past due, exact balance due, and payment remittance instructions.
