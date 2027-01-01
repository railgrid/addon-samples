# addon-vendors

**Vanta TPRM / Vendr SaaS Spend** replacement add-on for Railgrid (`vendors.samples.railgrid.ai/v1alpha1`, element `<railgrid-addon-vendors>`). Works fully standalone with zero external SaaS keys, and lights up optional platform & companion integrations whenever bound in a workspace.

## API Kinds (cluster-scoped)
- **`Vendor`** (`vendors`): Tracks vendor metadata, category, department, lifecycle status, inherent risk tier, data classification, exact `int64` `annualSpendCents`, contract start/renewal dates, auto-renew flag, SOC 2 expiration, DPA signed/expiration, SSO enforcement, and subprocessor flag. Status carries deterministic `riskScore` (0–100), `reviewCount`, `openFindingsCount`, `soc2ExpiringSoon`, `soc2Expired`, and `renewalSoon`.
- **`SecurityReview`** (`securityreviews`): Formal onboarding, annual, incident, or renewal security review linked to a `Vendor`. Status carries `assessmentCount`, `passedCount`, `failedCount`, `naCount`, `openFindingsCount`, and exact integer `complianceBps` (`passed * 10000 / (passed + failed)`).

## Postgres Schema
- **`vendor_assessments`** (`migrations/0001_create_vendor_assessments.sql`): Leading `workspace text NOT NULL` column with forced row-level security (`railgrid_workspace`). Stores the 8 core SOC 2/DPA/SSO/DR control items and risk findings per `SecurityReview` with advisory-lock concurrency protection.

## Optional Platform Integrations (`Uses` + `Spec.Requires` `Optional: true`)
All integrations degrade cleanly to `available: false` (HTTP `200`, never HTTP `500`) when unbound, missing RBAC, or unreachable:
- **`worksuite`** (`worksuite.railgrid.ai`): `documents`, `documentlibraries`, `documentlibraries/list-documents`, `documentlibraries/create-document`. Publishes executive Risk Memos via virtual `documentlibraries/default/create-document` directly, returning `previewMarkdown` + a **"Publish with your session"** `ctx.fetch` fallback, Copy Markdown, and Download `.md` when unavailable.
- **`code`** (`code.railgrid.ai`): `repositories`, `pullrequests`.
- **`agents`** (`agents.ai.railgrid.ai`): `agents`, `agents/run`, `runs` powering the slide-over **TPRM Analyst Copilot**.

## Companion Cross-Addon Integrations (`ctx.fetch`)
- **`contracts`** (`contracts.samples.railgrid.ai`): Matches signed `Agreement` CRs to vendors in the registry and vendor detail view.
- **`expenses`** (`expenses.samples.railgrid.ai`): Surfaces related `ExpenseReport` spend and policy violation counts on vendor detail pages.

## Embedded Agent Skill
- **`skills/vendor-risk-ops/SKILL.md`** (`tags: [vendors, security, tprm, spend]`) embedded via `//go:embed all:skills` and wired to `Addon.Skills`. Portal pages publish `ctx.publishViewState({ mode, skillTags: ['vendors', 'security'] })` (gated by `ctx.viewStateSkillTags`).

## Verbs (`POST {"input": ...}`)
- `vendors/<name>/start-review` — creates a `SecurityReview` and atomically seeds default controls in `vendor_assessments`.
- `securityreviews/<name>/record-assessment` — records control `result` (`pending` | `pass` | `fail` | `na`), `severity`, `findingNote`, `remediationDue`, and `remediationStatus`.
- `securityreviews/<name>/complete-review` — finalizes `approved` | `conditional` | `rejected` (blocks `approved` when critical findings are open unless `overrideReason` is supplied).
- `securityreviews/<name>/update-remediation` — transitions a failed finding's `remediationStatus` to `open` | `mitigated` | `accepted`.
- `securityreviews/<name>/publish-risk-memo` — publishes a structured Risk Memo Markdown `Document` to Worksuite (returns HTTP `200` with `available: false` + `previewMarkdown` when unavailable).

## Read Endpoints
- `GET /overview` — KPIs, spend rollups, `compliancePosture`, enriched vendor rows, and compliance/renewal watchlist (≤45 days).
- `GET /integrations` — RBAC-gated (`vendors` `list`) live probe of optional platform add-ons (`worksuite`, `code`, `agents`).
- `GET /vendor-detail/<name>` — vendor profile, risk score breakdown, reviews, and open findings.
- `GET /review-detail/<name>` — review metadata, ordered assessment checklist, and compliance summary.
- `GET /export` — RFC-4180 CSV export with CWE-1236 formula neutralization (`=`, `+`, `-`, `@`, `\t`, `\r`, `\n`, leading whitespace).

## MCP Tools
All 9 tools enforce `call.Allowed` RBAC checks:
`list_vendors`, `get_vendor_risk`, `start_security_review`, `record_vendor_assessment`, `complete_security_review`, `get_expiring_compliance`, `get_spend_summary`, `get_integrations`, `publish_risk_memo`.

## Portal Routes
- `vendors` (default) — Spend & Risk Overview with Connected Apps bar, KPI strip, renewal watchlist, linked contract counts, and slide-over TPRM Copilot
- `vendors/<name>` — Vendor Risk & Spend Profile with deterministic risk breakdown, linked Contracts & Expenses cards, and reviews
- `reviews/<name>` — Interactive Security Assessment Checklist with **Publish Risk Memo → Worksuite** modal & session fallback
- `spend` — Spend & Compliance Analytics with Spend-by-Category SVG Donut, Spend-by-Risk-Tier SVG Chart, Renewal Radar SVG Timeline, and SOC 2/DPA/SSO Compliance Checklist

## Local Checks
```sh
go vet ./...
RAILGRID_TEST_POSTGRES_URL='postgres://postgres:postgres@127.0.0.1:5439/addon_vendors?sslmode=disable' go test -race -count=1 ./...
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```
