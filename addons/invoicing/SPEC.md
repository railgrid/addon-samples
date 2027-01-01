# `addon-invoicing` Specification

Wholesale standalone invoicing, payments ledger, and Accounts Receivable (A/R) aging add-on for Railgrid workspaces with zero external SaaS dependencies.

## API Group & Resources

- **Group / Version:** `invoicing.samples.railgrid.ai/v1alpha1`
- **Scope:** Cluster-scoped CRDs (`scope=Cluster`)
- **Monetary Representation:** Exact integer cents (`int64`) and integer basis points (`taxRateBps`) across CRDs, PostgreSQL, Go domain logic, and Console UI. Zero floating-point arithmetic is used for currency math.

### `CustomerAccount` (`customeraccounts`)
- **Spec:** `displayName`, `billingEmail`, `companyAddress`, `taxId`, `paymentTermsDays` (default `30`), `currency` (ISO 4217, default `USD`), `notes`
- **Status:** `invoiceCount`, `openBalanceCents`, `totalPaidCents`, `overdueCount`, `observedGeneration`, `conditions`

### `Invoice` (`invoices`)
- **Spec:** `invoiceNumber`, `customerRef`, `currency` (default `USD`), `state` (`draft` | `issued` | `partially_paid` | `paid` | `voided`), `taxRateBps` (0–10000), `issuedAt` (`YYYY-MM-DD`), `dueAt` (`YYYY-MM-DD`), `notes`, `paymentInstructions`, `voidReason`
- **Status:** `lineItemCount`, `subtotalCents`, `taxCents`, `totalCents`, `paidCents`, `balanceDueCents`, `overdue`, `daysPastDue`, `observedGeneration`, `conditions`

## PostgreSQL Schema (`migrations/0001_create_invoicing.sql`)

Both tables include `workspace` and are governed by forced row-level security (`railgrid_workspace` policy with `USING` and `WITH CHECK`):

1. `invoice_line_items`: PK `(workspace, id)`, `invoice_uid`, `invoice_name`, `description`, `quantity` (`> 0`), `unit_price_cents` (`>= 0`), `amount_cents` (`>= 0`), `sort_order`, `created_at`. Index `(workspace, invoice_uid, sort_order ASC)`.
2. `invoice_payments`: PK `(workspace, id)`, `invoice_uid`, `invoice_name`, `amount_cents` (`> 0`), `method` (`ach` | `wire` | `card` | `check` | `credit`), `reference`, `note`, `recorded_by`, `paid_at`. Index `(workspace, invoice_uid, paid_at DESC)`.

Finalizer `invoicing.samples.railgrid.ai/ledger` removes all `invoice_line_items` and `invoice_payments` belonging to an Invoice UID prior to deletion.

## Verbs (POST-only, `{"input": ...}` envelope, caller-authorized)

| Verb | Guard & Effect |
| --- | --- |
| `invoices/<name>/add-line` | `draft` only; computes `quantity * unitPriceCents`, inserts row, updates status totals |
| `invoices/<name>/delete-line` | `draft` only; removes line item by `id`, updates status totals |
| `invoices/<name>/issue` | `draft` with ≥1 line item; freezes lines, transitions to `issued`, stamps `issuedAt` and default `dueAt` from customer payment terms |
| `invoices/<name>/record-payment` | `issued` or `partially_paid` only; rejects overpayments beyond `balanceDueCents`, records payment, transitions to `partially_paid` or `paid` |
| `invoices/<name>/void` | Non-paid / non-voided only; requires non-empty `reason`, transitions to `voided` |

## Backend Read Endpoints (GET-only, caller-authorized)

- `GET /overview`: KPIs (`openReceivablesCents`, `overdueCents`, `collected30dCents`, `draftTotalCents`), recent invoices, customer balance summaries
- `GET /aging`: A/R aging report across `current`, `1_30`, `31_60`, `61_90`, `90_plus` buckets with customer breakdown and open invoices
- `GET /invoice-detail/<name>`: Full invoice detail (customer, line items, payments, exact totals, aging bucket, days past due); supports `?format=csv`
- `GET /export`: Full ledger JSON export or RFC-4180 CSV (`?format=csv`)

## MCP Tools (caller-authorized)

`list_invoices`, `get_invoice`, `create_invoice`, `add_invoice_line`, `issue_invoice`, `record_invoice_payment`, `get_ar_aging`

## Exact Rounding & Aging Rules

- **Tax:** Half-up integer division using quotient/remainder split to prevent `int64` overflow: `taxCents = floor((subtotalCents * taxRateBps + 5000) / 10000)`
- **Balance:** `max(0, totalCents - paidCents)`
- **Aging buckets (UTC calendar days past `dueAt`):** `<= 0` → `current`, `1..30` → `1_30`, `31..60` → `31_60`, `61..90` → `61_90`, `> 90` → `90_plus`. Draft, paid, voided, and zero-balance invoices always classify as `current` with `daysPastDue = 0`.
