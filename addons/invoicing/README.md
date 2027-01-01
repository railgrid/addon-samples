# addon-invoicing

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vue.js&logoColor=white)](https://vuejs.org/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-RLS-336791?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](../../LICENSE)

Wholesale standalone invoicing, payments ledger, and Accounts Receivable (A/R) aging add-on for Railgrid — zero external SaaS keys required.

## Highlights

- **Exact Integer-Cents Math:** All totals, basis-point taxes (half-up rounding), payments, collection rates, and balances use exact `int`/`int64` arithmetic with zero floating-point drift.
- **Cluster-Scoped CRDs:** `CustomerAccount` (`customeraccounts`) and `Invoice` (`invoices`) under `invoicing.samples.railgrid.ai/v1alpha1`.
- **PostgreSQL Forced-RLS Ledger:** Workspace-isolated `invoice_line_items` and `invoice_payments` tables cleaned up by the `invoicing.samples.railgrid.ai/ledger` finalizer on deletion.
- **Enforced Lifecycle Verbs:** `add-line`, `delete-line`, `issue`, `record-payment` (with strict overpayment rejection), `void` (requires reason), and `publish-statement-doc` (Worksuite Account Statement with graceful fallback).
- **A/R Aging, Cash Collections & Formula-Safe CSV:** Real-time aging buckets (`Current`, `1–30d`, `31–60d`, `61–90d`, `90d+`, plus `0–30d` rollup), 6-month cash collection trends, collection rate / avg DSO stats, SVG charts, and formula-safe RFC-4180 CSV export.
- **Optional Platform & Companion Integrations:**
  - Optional platform `Uses`: **Worksuite** (`documentlibraries/default/create-document` & `list-documents`, degrading to HTTP `200` `{ available: false, reason, previewMarkdown }` with **"Publish with your session"**, Copy, and Download `.md` fallbacks) and **Agents** (slide-over **AR Collections Copilot** drawer).
  - Companion cross-addon `ctx.fetch`: **CRM** (`crm.samples.railgrid.ai` live Account/ARR matching via `spec.arrCents / 100`) and **Contracts** (`contracts.samples.railgrid.ai` active agreement links).
- **Embedded Agent Skill:** `skills/billing-ar-ops/SKILL.md` (`tags: [invoicing, billing, ar, finance]`) embedded via `//go:embed all:skills` and surfaced with host-gated `ctx.publishViewState({ mode, skillTags: ['invoicing', 'billing'] })`.
- **Console Micro-Frontend (`portal/`):** Connected Apps bar, executive KPI strips (`tabular-nums`), SVG A/R aging & 6-month cash collection charts, linked CRM/Contracts/Worksuite context cards, print-clean Invoice Document Card, payment/void/statement modals, and right slide-over `<AgentThread>` **AR Collections Copilot** drawer built on Violet Circuit light/dark tokens.
- **MCP Tools:** `list_invoices`, `get_invoice`, `create_invoice`, `add_invoice_line`, `issue_invoice`, `record_invoice_payment`, `get_ar_aging`, `get_integrations`, and `publish_statement_doc`.

See [SPEC.md](SPEC.md) for the full API, schema, verb, and rounding specification.

## Development

```bash
GOWORK=off make generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Run database and forced-RLS tests against PostgreSQL:

```bash
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_invoicing?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...
```

## Non-Affiliation Disclaimer

`addon-invoicing` is a community-maintained add-on under `railgrid/addon-samples` and is not affiliated with, endorsed by, or sponsored by FreshBooks, Harvest, Stripe, Bill.com, QuickBooks, or any third-party invoicing vendor.
