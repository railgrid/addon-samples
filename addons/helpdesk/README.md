# `addon-helpdesk`

[![Built for Railgrid](https://img.shields.io/badge/Built%20for-Railgrid-0f172a?style=flat-square)](https://railgrid.ai)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-Replaces%20Zendesk%20%7C%20Intercom%20%7C%20Freshdesk-059669?style=flat-square)](#)
[![Zero External Keys](https://img.shields.io/badge/External%20SaaS%20Keys-Zero-2563eb?style=flat-square)](#)

Standalone native customer support and helpdesk add-on for Railgrid (`helpdesk.samples.railgrid.ai/v1alpha1`). Replaces Zendesk, Intercom, and Freshdesk directly inside your Railgrid workspace with zero external SaaS keys.

## Features

- **3-Pane Commercial Support Inbox (`InboxView.vue`)**:
  - Container-aware `@container` layout that fits cleanly inside the Railgrid Console sidebar at `1440x900` and `1280x800` (auto-collapsing the right Context Rail into a slide-over drawer under `1120px` container width).
  - Saved views (`All Open`, `Unassigned`, `SLA At Risk`, `My Open`, `Resolved`) & queue filters with live `tabular-nums` badge counts, persisted per workspace in `localStorage`.
  - Scrollable ticket list with priority dots, unread highlights, live SLA countdown pills (`FRT` / `RES`), and linked artifact badges (`WI`, `KB`, Planner key).
  - Threaded conversation pane distinguishing `Customer` requests, `Public Reply` messages, and dashed amber `Internal Note` entries, paired with a segmented composer and `/` slash-command macro picker.
  - Keyboard shortcuts (`j`/`k` move, `r` reply, `n` internal note, `e` resolve/reopen, `/` search & macro picker, `⌘⏎` send, `?` shortcuts dialog).
  - Formula-safe **CSV Export** for both the filtered inbox view and metrics summary.
- **2×2 SVG Analytics Dashboard (`MetricsView.vue`)**: SLA Compliance Gauge, Volume by Status & Priority bar chart, First-Response & Resolution Time trend line, CSAT 5★→1★ distribution, and per-queue compliance table.
- **Support Queues & Reply Macros (`QueuesAndMacrosView.vue`)**: Inline edit/create (`patchQueue`/`patchMacro`), SLA target ratio bars, `/slug` macro shortcuts, and live composer preview.
- **Threaded Conversations (PostgreSQL + RLS)**: Workspace-isolated `helpdesk_messages` storage with forced row-level security and finalizer cleanup on ticket deletion.
- **Companion `addon-crm` Enrichment (`portal/src/lib/railgridIntegrations.ts`)**: Probes `crm.samples.railgrid.ai/v1alpha1` via `ctx.fetch` (never hardcoded in `Uses`) to display Account Name, Tier, ARR (`arrCents`), Health (`healthScore`), Owner, and Open Deals (`amountCents`) directly in the Ticket Context Rail.

## Optional Platform Integrations (`Spec.Requires` / `Uses`)

All 5 platform integrations are declared with `Optional: true` and degrade gracefully (`available: false`, zero HTTP 500s) when absent or forbidden:

| Add-on | API Group | Usage |
| --- | --- | --- |
| `factory` | `factory.providers.railgrid.ai` | Escalate tickets to **`state: "Draft"`** `WorkItem`s (never `"Active"`) on a selected `Pipeline`. Shows ready-to-copy Draft YAML/JSON remediation if the workspace CRD rejects `"Draft"`. |
| `planner` | `planner.providers.railgrid.ai` | Link existing Planner `Issue`s and optionally post triage comments via `boards/add-comment` when a `Board` is configured. |
| `worksuite` | `worksuite.railgrid.ai` | Publish structured root-cause KB articles via `documentlibraries/<lib>/create-document` (falls back to virtual `default` when 0 `DocumentLibrary` CRs exist). Returns `{ available: false, previewMarkdown }` on 403/404 and offers a **"Publish with your session"** `ctx.fetch` fallback plus Copy Markdown. |
| `code` | `code.railgrid.ai` | Surface matching `PullRequest`s in the Ticket Context Rail by ticket tags, name, and linked pipeline repository. |
| `agents` | `agents.ai.railgrid.ai` | Slide-over AI Triage Copilot drawer (`<AgentThread>`) publishing `ctx.publishViewState` with `skillTags: ['helpdesk', 'support']`. |

## API, Verbs, MCP Tools & Skill

- **HTTP Endpoints**:
  - `GET /inbox` — filtered, prioritized tickets with SLA projection and linked artifact metadata
  - `GET /messages` — chronological thread messages (enforces canonical `ticketUID` match when `ticket` is provided)
  - `GET /metrics` — workspace-wide SLA, latency, priority, status, CSAT, and per-queue metrics
  - `GET /integrations` — RBAC-gated live availability & bounded lists for Factory, Planner, Worksuite, Code, and Agents
- **Ticket Verbs** (`POST /tickets/{name}/{verb}` with `{ "input": ... }`):
  - `reply`, `transition`, `assign`, `rate`
  - `escalate-factory` — creates a `Draft` Factory `WorkItem` and links it via annotation + internal audit note
  - `publish-kb-doc` — publishes a troubleshooting KB article to Worksuite (or returns `{ available: false, previewMarkdown }`)
  - `link-planner` — links a Planner `Issue` (gracefully handles absent boards)
- **MCP Tools** (all enforce `call.Allowed` RBAC):
  - `list_inbox`, `get_ticket_thread`, `create_ticket`, `reply_to_ticket`, `transition_ticket`, `assign_ticket`, `apply_macro`, `get_helpdesk_metrics`, `get_integrations`, `escalate_ticket_to_factory`, `publish_kb_doc`, `link_planner_issue`
- **Bundled Skill**: `skills/support-triage/SKILL.md` (`tags: [helpdesk, support, triage, sla]`), embedded via `//go:embed all:skills`.

## Live `railgrid-dev` Notes

- Worksuite's cross-addon service-account `create-document` call currently returns 404/403 when zero `DocumentLibrary` CRs exist or `grant-content` denies the SA; use the built-in **"Publish with your session"** button (direct `ctx.fetch`) or Copy Markdown fallback.
- If a workspace runs an older Factory `WorkItem` CRD that only accepts `["Active", "Cancelled"]` for `spec.state`, `escalate-factory` fails closed with HTTP `400 FactoryDraftSchemaUnsupported` and offers a copyable `Draft` YAML/JSON manifest — `addon-helpdesk` never creates `"Active"` WorkItems automatically.

## Development

```bash
# Regenerate deepcopy and CRDs
make generate

# Run Go vet & tests with race detector (and optional real Postgres 16 RLS test)
go vet ./...
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_helpdesk?sslmode=disable" go test -race -count=1 ./...

# Run Portal unit tests, typecheck, and bundle build
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```

See [SPEC.md](./SPEC.md) for the base API, schema, verb, endpoint, and MCP tool specification.
