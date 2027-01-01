# addon-crm

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)
![Category: SaaS Killer](https://img.shields.io/badge/Category-SaaS%20Killer-6B48E8?style=flat-square)

> *Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs. Replaces HubSpot/Pipedrive/Attio with a standalone native Railgrid engine.*

A production-quality, standalone **CRM add-on** for Railgrid built natively on the Railgrid add-on SDK (`kcp` CRDs + watch-driven reconcilers + workspace-scoped Postgres + MCP tools + bundled agent skill + Console micro-frontend) with **zero external SaaS dependencies or API keys**.

## What You Get

- **Native Kubernetes-style API (`crm.samples.railgrid.ai/v1alpha1`):** `Account`, `Contact`, and `Deal` cluster-scoped kinds with automatic status rollups, `Ready` conditions, and RBAC.
- **Workspace-scoped Postgres Activity Timeline:** `crm_activities` stores notes, calls, emails, meetings, and immutable `stage_change` audit records with strict workspace isolation, forced non-superuser RLS, and finalizer cleanup.
- **Watch-driven Reconcilers:** Real-time rollups across `Account`, `Contact`, and `Deal` with zero polling loops or goroutines.
- **Optional Platform Integrations (`Spec.Requires` with `Optional: true`):**
  - **Worksuite (`worksuite.railgrid.ai`):** publishes formatted Mutual Action Plan / Deal Briefs and Account 360 Executive QBR documents via `verbcall.Call` (`documentlibraries/<lib>/create-document`, defaulting to virtual `default`). Gracefully returns `{available: false, markdown}` on `404`/`403`/`NoMatchError`, and the UI offers both **Publish with your session** (direct `ctx.fetch`) and **Copy Markdown**.
  - **Agents (`agents.ai.railgrid.ai`):** powers the collapsible **Deal / Account / Pipeline Strategist Drawer (`<AgentThread>`)** with `skillTags: ['crm', 'sales']`.
  - **Code (`code.railgrid.ai`):** live availability & repository counts inside `GET /integrations`.
- **Companion SaaS-Killer Probes (`portal/src/lib/railgridIntegrations.ts` via `ctx.fetch`):**
  - **Scheduler (`scheduler.samples.railgrid.ai`):** upcoming calls matched by contact emails + **Book Discovery Call** modal with live slot picking.
  - **Onboarding (`onboarding.samples.railgrid.ai`):** active journey status + 1-click **Hand Off to Customer Onboarding** on Proposal / Negotiation / Closed-Won deals.
  - **Helpdesk (`helpdesk.samples.railgrid.ai`):** open/SLA-breached support tickets matched by account domain or contact email.
- **Verbs & Read Endpoints (all RBAC-enforced via `call.Allowed`):**
  - `GET /pipeline` — stage rollups, unweighted/weighted KPIs, **forecast by close month**, **cumulative win-rate funnel**, and **rotten-deal age (`isRotten`, `rottenDealCount`)**.
  - `GET /integrations` — RBAC-gated (`allowCRMReader`) live status for `worksuite`, `agents`, and `code`.
  - `GET /activities`, `GET /search`
  - `POST deals/{name}/advance-stage`, `POST deals/{name}/log-activity`, `POST deals/{name}/create-brief`
  - `POST accounts/{name}/log-activity`, `POST accounts/{name}/create-qbr-doc`
- **Bundled Agent Skill (`skills/crm-revenue-ops/SKILL.md`):** embedded via `//go:embed all:skills` and exposed as `railgrid+skill://crm/crm-revenue-ops/SKILL.md`.
- **AI-Ready MCP Tools:** `search_crm`, `get_pipeline_summary`, `get_account_360`, `log_crm_activity`, `advance_deal_stage`, `create_deal`, `get_integrations_status`, `create_deal_brief`, `create_account_qbr_doc`.
- **Commercial Attio / HubSpot Console UI:**
  - **Pipeline:** Connected Railgrid Apps status bar, symmetric 1×4 KPI strip, collapsible **Revenue Forecast by Close Month** & **Stage Conversion Funnel** SVG charts, Quick-Filter chips (`All`, `Closing This Month`, `At Risk`, `High Value`), drag-and-drop Kanban Board + Table switcher, formula-safe **Export CSV**, and global **`⌘K` Quick Jump** palette.
  - **Deal Detail & Account 360:** Split-pane Record Layout (Activity Timeline + composer/filters | inline-editable Inspector + Connected Railgrid Apps cards + 1-click Worksuite/Scheduler/Onboarding actions), **Win/Loss Reason** capture in `StageTransitionModal`, and slide-over **Deal Strategist Drawer**.
  - **Accounts & Contacts:** KPI bars, tier/role filter chips, modal creation flows, and formula-safe **Export CSV**.

## Live `railgrid-dev` Integration Note

- In `railgrid-dev`, `kcp`'s APIExport virtual workspace requires a `DocumentLibrary/default` CR for cross-addon `verbcall.Call` subresource routing, and Worksuite enforces caller permissions on `create-document`. When backend `create-brief` / `create-qbr-doc` returns `{available: false, markdown}`, `WorksuiteDocModal` surfaces a **Publish with your session** button calling `ctx.fetch` directly and falls back honestly to **Copy Markdown** if denied.

## Development & Verification

```sh
# Regenerate deepcopy and CRDs
GOWORK=off make generate && GOWORK=off make verify-generate

# Build portal bundle and Go binary
GOWORK=off make build

# Run Vitest + Go tests
GOWORK=off make test

# Run Go tests with race detector against real Postgres (incl. forced non-superuser RLS)
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_crm?sslmode=disable" \
  GOWORK=off go test -race -count=1 ./...

# Vet
GOWORK=off go vet ./...

# Portal checks
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```

See [SPEC.md](SPEC.md) for the complete architecture and schema specification.

## License

Apache 2.0 — see [LICENSE](../../LICENSE).
