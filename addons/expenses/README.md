# addon-expenses

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://github.com/railgrid/railgrid)
[![SaaS Killer](https://img.shields.io/badge/Category-SaaS%20Killer-067246)](./SPEC.md)
[![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-14152a)](./SPEC.md)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](./LICENSE)

Standalone, self-hosted expense management and commercial spend control add-on for [Railgrid](https://github.com/railgrid/railgrid) — replacing Ramp, Expensify, and Brex with zero external SaaS keys.

## Features

- **Policies & Rules (`ExpensePolicy`):** Allowed categories, per-item max limits, receipt-required thresholds, auto-approval ceilings, approvers, and monthly budget ceilings.
- **Reports & Line Items (`ExpenseReport`):** Cluster-scoped workflow objects backed by a PostgreSQL ledger (`expense_items`, `expense_audit_log`) using strict integer-cents arithmetic and forced Row-Level Security.
- **Lifecycle Workflow Verbs:** `add-item`, `delete-item`, `submit` (with automatic policy auto-approval), `approve`, `reject`, `reimburse`, and `publish-audit-packet` — all POST-only, `{"input": ...}` enveloped, and authorized with `call.Allowed`.
- **Optional Platform Integrations (`Spec.Requires` optional + `Uses`):**
  - **Worksuite (`worksuite.railgrid.ai`):** Publishes Expense Audit Packets via virtual `documentlibraries/default/create-document` directly, degrading cleanly to HTTP `200` `{available: false, reason, previewMarkdown}` with **"Publish with your session"**, **Copy Markdown**, and **Download `.md`** fallbacks when unavailable.
  - **Agents (`agents.ai.railgrid.ai`):** Slide-over **Finance Controller Copilot** (`<AgentThread>` drawer) with embedded `skills/expense-ops/SKILL.md` (`tags: [expenses, finance, spend, policy]`) and `ctx.publishViewState` skill-tag routing.
- **Companion Cross-Addon Links (`ctx.fetch`):**
  - **Approvals (`approvals.samples.railgrid.ai`):** Correlates linked governance approval requests on `ReportDetail`.
  - **Vendors (`vendors.samples.railgrid.ai`):** Surfaces inline merchant risk-tier badges (`CRITICAL` / `HIGH` / `MEDIUM` / `LOW`), risk scores, and SOC 2 / DPA / SSO status.
- **Policy Compliance & Formula-Safe CSV Export:** `/overview`, `/items`, `/summary` (including `?format=csv`), `/export` (CWE-1236 formula-safe RFC-4180 CSV), and RBAC-gated `/integrations`.
- **MCP Assistant Tools:** `list_expense_reports`, `get_expense_report`, `create_expense_report`, `add_expense_item`, `submit_expense_report`, `review_expense_report`, `get_spend_summary`, `get_compliance_report`, `get_integrations`, and `publish_audit_packet`.
- **Console UI (`portal/`):** Violet Circuit light/dark micro-frontend featuring the Connected Apps bar, Executive KPI strip (`tabular-nums`), SVG **Spend-by-Category** and **Policy-Compliance** donut charts, itemized policy violation & vendor risk badges, formula-safe CSV export, Worksuite Audit Packet modal, linked Approvals/Vendors cards, and right slide-over **Finance Controller Copilot** drawer.

## Development & Verification

```bash
# Regenerate deepcopy & CRDs
GOWORK=off make generate

# Run Go vet & tests with real PostgreSQL (including forced RLS verification)
GOWORK=off go vet ./...
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_expenses?sslmode=disable" \
  GOWORK=off go test -race -count=1 ./...

# Test, typecheck, and build the portal micro-frontend
cd portal && npm test && npx vue-tsc --noEmit && npm run build

# Build the full add-on binary (with embedded portal/dist + skills)
GOWORK=off make build
```

See [SPEC.md](./SPEC.md) for full API, schema, and security details.

## Non-Affiliation Disclaimer

`addon-expenses` is an independent community project under `railgrid/addon-samples` and is not affiliated with, endorsed by, or sponsored by Expensify, Ramp, Brex, or any third-party expense management vendor.
