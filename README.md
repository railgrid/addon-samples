# Railgrid Add-on Samples

Reference add-on samples for [Railgrid](https://github.com/railgrid/railgrid), organized as a monorepo compatible with Railgrid's multi-project monorepo support.

> [!IMPORTANT]
> **Sample software only — no commercial support.**
> The add-ons in this repository are Apache 2.0 sample and reference implementations demonstrating what can be built with Railgrid. They carry no commercial SLA or support commitment; fork and adapt them as your own. For core platform issues or commercial support, see [railgrid/railgrid](https://github.com/railgrid/railgrid) and [railgrid.ai](https://railgrid.ai).

---

## Using This Monorepo with Railgrid

Each add-on lives in its own self-contained directory at `addons/<name>/` with its own `go.mod`, `Dockerfile`, CRDs (`*.samples.railgrid.ai`), and Vue 3 console UI (`portal/`). There is intentionally **no** root `go.work`, `go.mod`, or `package.json`, so importing any single add-on into a Railgrid development sandbox never pulls in unrelated sibling modules.

Each add-on also has a matching path-filtered GitHub Actions workflow at `.github/workflows/build-<name>.yaml` that:
- Runs only when `addons/<name>/**` or `.github/workflows/build-<name>.yaml` changes (or on `<name>/v*` tags / manual dispatch).
- Verifies generated code, runs `go vet`, unit tests (with Postgres 17 for database/backend add-ons), portal tests/build, and `go build`.
- Publishes container images to `ghcr.io/<owner>/<repo>/<name>/addon` tagged `sha-<commit>` and `latest` (matching Railgrid's subpath package naming for both this repository and forks).

### Spawn an Add-on Project in Railgrid

1. **Fork or import `railgrid/addon-samples`** into your Railgrid workspace.
2. When importing in the Railgrid Console, **monorepo discovery** detects each `addons/<name>` directory automatically and pre-configures its subpath (`addons/<name>`) and workflow (`.github/workflows/build-<name>.yaml`).
3. **Select the matching template** from the catalog below (`addon`, `addon-database`, or `addon-backend`). *(Discovery currently defaults Go projects to `application`, so be sure to choose the add-on template listed for the sample.)*
4. Iterate live inside your workspace sandbox with full KRM CRDs, Postgres RLS (where applicable), RBAC-gated verbs/MCP tools, and Console pages.

---

## Add-on Catalog (35 Samples)

### Wholesale Standalone Engines (28)

*Zero external SaaS dependencies or API keys required. Drop into a workspace and run standalone.*

#### Revenue, Support & Reliability

| Add-on | Template | API Group | Replaces | What it does |
| --- | --- | --- | --- | --- |
| [`crm`](addons/crm) | `addon-backend` | `crm.samples.railgrid.ai` | HubSpot / Attio | Accounts, contacts, deals, Kanban pipeline, weighted forecast & activity timeline |
| [`helpdesk`](addons/helpdesk) | `addon-backend` | `helpdesk.samples.railgrid.ai` | Zendesk / Intercom | Ticket queue, SLA timers, macros, internal notes, canned replies & CSAT tracking |
| [`statuspage`](addons/statuspage) | `addon-backend` | `statuspage.samples.railgrid.ai` | Statuspage.io / Instatus | Service components, incident updates, maintenance windows & JSON/RSS feeds |
| [`feedback-board`](addons/feedback-board) | `addon-backend` | `feedback.samples.railgrid.ai` | Canny / Linear Asks | Feature requests, ARR-weighted voting, duplicate merging & roadmap states |
| [`uptime`](addons/uptime) | `addon-backend` | `uptime.samples.railgrid.ai` | BetterStack / Pingdom | HTTP/JSON probe definitions, p50/p95/p99 latency stats, SLA tracking & heartbeat bars |

#### Operations, Finance & Growth

| Add-on | Template | API Group | Replaces | What it does |
| --- | --- | --- | --- | --- |
| [`forms`](addons/forms) | `addon-backend` | `forms.samples.railgrid.ai` | Typeform / Tally | Form builder, conditional fields, submission ledger & summary analytics |
| [`expenses`](addons/expenses) | `addon-backend` | `expenses.samples.railgrid.ai` | Expensify / Ramp | Expense reports, policy rules, approval workflows & integer-cents reimbursement ledger |
| [`contracts`](addons/contracts) | `addon-backend` | `contracts.samples.railgrid.ai` | DocuSign / Ironclad | Contract lifecycle, SHA-256 tamper-evident e-signature audit chain & renewal alerts |
| [`experiments`](addons/experiments) | `addon-backend` | `experiments.samples.railgrid.ai` | Statsig / Optimizely | A/B experiments, SHA-256 deterministic bucketing, z-test/Wald CI & SRM detection |
| [`go-links`](addons/go-links) | `addon-backend` | `golinks.samples.railgrid.ai` | GoLinks / Bitly / Dub | Internal short links (`go/<slug>`), collections, click analytics & safe redirect validation |

#### Alignment, Knowledge & Workflow

| Add-on | Template | API Group | Replaces | What it does |
| --- | --- | --- | --- | --- |
| [`changelog`](addons/changelog) | `addon-backend` | `changelog.samples.railgrid.ai` | LaunchNotes / Headway / Beamer | Release notes, categorized feed, draft/publish lifecycle & reader reactions |
| [`okrs`](addons/okrs) | `addon-backend` | `okrs.samples.railgrid.ai` | Lattice / Ally | Cycles, nested objectives & key results, weighted `big.Int` rollups & pace tracking |
| [`wiki`](addons/wiki) | `addon-backend` | `wiki.samples.railgrid.ai` | Notion / Confluence / GitBook | Spaces, versioned docs, `tsvector` + GIN full-text search, backlinks & LCS line diffs |
| [`surveys`](addons/surveys) | `addon-backend` | `surveys.samples.railgrid.ai` | Delighted / Qualtrics | NPS/CSAT/CES campaigns, histograms, segment breakdowns, theme tags & CSV export |
| [`approvals`](addons/approvals) | `addon-backend` | `approvals.samples.railgrid.ai` | Zip / Slack Approvals | Multi-stage quorum approval engine, duplicate-vote rejection, SLA watch & audit log |
| [`scheduler`](addons/scheduler) | `addon-backend` | `scheduler.samples.railgrid.ai` | Calendly / Cal.com | Availability schedules, IANA timezone slot generation & double-booking prevention |

#### Back-Office, IT, People & Operations

| Add-on | Template | API Group | Replaces | What it does |
| --- | --- | --- | --- | --- |
| [`invoicing`](addons/invoicing) | `addon-backend` | `invoicing.samples.railgrid.ai` | FreshBooks / Harvest | Customer accounts, integer-cents invoices, tax math, partial payments & A/R aging buckets |
| [`assets`](addons/assets) | `addon-backend` | `assets.samples.railgrid.ai` | Snipe-IT / Kandji / Torii | Hardware & SaaS license inventory, depreciation, seat capacity locks & warranty watch |
| [`runbooks`](addons/runbooks) | `addon-backend` | `runbooks.samples.railgrid.ai` | FireHydrant / PagerDuty Process | Step-by-step runbook execution console, approval gates, rollback notes & SLA variance |
| [`standups`](addons/standups) | `addon-backend` | `standups.samples.railgrid.ai` | Geekbot / Range | Async team check-ins, IANA TZ streaks, mood trends, blocker radar & Markdown/CSV digests |
| [`vendors`](addons/vendors) | `addon-backend` | `vendors.samples.railgrid.ai` | Vanta Vendor Risk / Tropic | SaaS vendor spend rollups, risk scoring, SOC2/DPA watchlist & security assessments |
| [`onboarding`](addons/onboarding) | `addon-backend` | `onboarding.samples.railgrid.ai` | Rippling / Enboarder | Employee & customer onboarding playbooks, phased checklists & overdue task radar |
| [`recruiting`](addons/recruiting) | `addon-backend` | `recruiting.samples.railgrid.ai` | Greenhouse / Ashby | Job openings, candidate pipeline funnel, stage stepper & structured interview scorecards |
| [`timeoff`](addons/timeoff) | `addon-backend` | `timeoff.samples.railgrid.ai` | Gusto / BambooHR / Calamari | Leave policies, integer-hour balances, immutable ledger & team OOO calendar |

#### Platform-Agnostic Telemetry & Eventing

| Add-on | Template | API Group | Category | What it does |
| --- | --- | --- | --- | --- |
| [`analytics`](addons/analytics) | `addon-backend` | `analytics.samples.railgrid.ai` | Product Analytics | Provider-agnostic event ingestion, funnels, retention cohorts & saved insights |
| [`observability`](addons/observability) | `addon-backend` | `observability.samples.railgrid.ai` | Telemetry | Provider-agnostic telemetry, monitor triage & approval-gated silences |
| [`webhook-router`](addons/webhook-router) | `addon-backend` | `webhooks.samples.railgrid.ai` | Event Routing | HMAC-verified inbound webhook ledger, replay desk & agent routing |
| [`error-triage`](addons/error-triage) | `addon-database` | `errors.samples.railgrid.ai` | Error Tracking | Provider-agnostic production error triage and fix handoff |

### SaaS Bridges & Reference Operational Add-ons (7)

*Governance primitives, delivery controls, and external system bridges (with zero-credential mock/demo modes where external systems apply).*

| Add-on | Template | API Group | Category | What it does |
| --- | --- | --- | --- | --- |
| [`k8s-access`](addons/k8s-access) | `addon` | `access.samples.railgrid.ai` | Governance Bridge | Time-bounded JIT Kubernetes access requests with human approval & automatic expiry |
| [`stripe-ops`](addons/stripe-ops) | `addon-database` | `stripeops.samples.railgrid.ai` | SaaS Bridge | Stripe billing/invoice inspector with human-approved refund workflows (includes mock mode) |
| [`market-radar`](addons/market-radar) | `addon-backend` | `radar.samples.railgrid.ai` | Research Agent | Competitor changelog, docs & RSS tracker with diff history |
| [`flags`](addons/flags) | `addon` | `flags.samples.railgrid.ai` | DevOps Engine | Feature flag registry, rollout rules & kill switches |
| [`cert-watch`](addons/cert-watch) | `addon` | `certs.samples.railgrid.ai` | Security Bridge | Live TLS certificate, DNS & HTTP endpoint monitoring |
| [`release-gates`](addons/release-gates) | `addon` | `releases.samples.railgrid.ai` | Delivery Governance | Deploy freeze windows and time-bounded emergency overrides |
| [`oncall`](addons/oncall) | `addon-backend` | `oncall.samples.railgrid.ai` | Incident Bridge | On-call incident timeline, escalation verbs & agent triage |

---

## Templates Reference

| Template | When to use it |
| --- | --- |
| **`addon`** | State fits Kubernetes-style workspace objects (KRM), reconcilers, verbs, MCP tools, and Console pages |
| **`addon-database`** | Adds a workspace-scoped Postgres database (`FORCE ROW LEVEL SECURITY`) for history, logs, or queryable rows |
| **`addon-backend`** | Adds backend HTTP endpoints and background reconcilers deriving queryable state into Postgres |

---

## Local Development

Each sample is built and tested independently from its own directory:

```bash
cd addons/<name>
make generate
make verify-generate
make vet
make test
make build
```

For `addon-database` and `addon-backend` samples, database tests run against a real Postgres 17 instance when `RAILGRID_TEST_POSTGRES_URL` is set (or via `make postgres && make test-database`):

```bash
RAILGRID_TEST_POSTGRES_URL="postgres://addon:addon@127.0.0.1:15432/addon?sslmode=disable" go test -race -count=1 ./...
```

To build a sample container image from the repository root:

```bash
docker build -f addons/<name>/Dockerfile addons/<name>
```

---

## Links

- **Platform & Docs:** [railgrid.ai](https://railgrid.ai) · [Documentation](https://railgrid.ai/docs/) · [Railgrid Cloud](https://console.railgrid.ai)
- **Core Repo & Scaffold:** [railgrid/railgrid](https://github.com/railgrid/railgrid) · [railgrid/scaffold-addon](https://github.com/railgrid/scaffold-addon)
- **License:** [Apache 2.0](LICENSE)
