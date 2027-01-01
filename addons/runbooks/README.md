# addon-runbooks

Flagship Railgrid incident and operational runbook execution engine (`runbooks.samples.railgrid.ai/v1alpha1`) built for live operations across Railgrid **Edges** and **Infrastructure**.

## What it provides

- **Cluster-scoped CRDs** (integer-only numeric fields, zero `float64`):
  - `Runbook` (`runbooks`): reusable procedures with ordered steps, CLI/SQL command snippets, owner roles, approval gates, and rollback guards.
  - `RunbookExecution` (`runbookexecutions`): live and historical execution records with exact integer progress (`progressBps`), duration/SLA variance metrics, and target Edge/Infrastructure annotations.
- **Postgres step ledger** (`migrations/0001_create_runbook_step_runs.sql`):
  - `runbook_step_runs` with leading `workspace` tenant column for automatic forced row-level security (`railgrid_workspace`), CHECK constraints, unique `(workspace, execution_uid, step_order)` ordering, and advisory-lock concurrency protection.
- **Optional Railgrid Platform Integrations (`Spec.Requires` all `Optional: true`)**:
  - `edges` (`edges.railgrid.ai`): discovers live `KubernetesCluster`, `LinuxServer`, `MacOSServer`, and `WindowsServer` targets.
  - `infrastructure` (`infrastructure.railgrid.ai`): discovers provisioned `Instance` and catalog `Template` resources.
  - `code` (`code.railgrid.ai`): surfaces workspace `Repository` and correlated `PullRequest` context.
  - `worksuite` (`worksuite.railgrid.ai`): publishes **Post-Execution SRE Audit Reports** directly via virtual `documentlibraries/default/create-document` with clean degradation (`available: false`, `previewMarkdown`, direct **"Publish with your session"** + Copy/Download `.md` fallback).
  - `factory` (`factory.providers.railgrid.ai`): creates **Draft-only** (`spec.state: "Draft"`, never `"Active"`) automation `WorkItem`s for manual steps, with copyable YAML/JSON remediation on CRD schema lag (`schemaLag: true`).
  - `agents` (`agents.ai.railgrid.ai`): powers the slide-over `<AgentThread>` **Incident Responder Copilot** with embedded `skills/runbook-ops/SKILL.md`.
- **Companion Cross-Addon Integration (`ctx.fetch`)**:
  - `addon-statuspage` (`statuspage.samples.railgrid.ai`): correlates active Statuspage incidents with runbook services and Edge/Infrastructure targets.
- **Mutating verbs** (wrapped in `{"input": ...}` envelopes, RBAC-checked via `call.Allowed`):
  - `POST .../runbooks/<name>/start-execution` (supports `targetKind`, `targetName`, `targetLabel`)
  - `POST .../runbooks/<name>/clone-runbook`
  - `POST .../runbooks/<name>/automate-step-workitem` (strict `Draft`-only Factory `WorkItem`)
  - `POST .../runbookexecutions/<name>/update-step`
  - `POST .../runbookexecutions/<name>/complete-execution`
  - `POST .../runbookexecutions/<name>/publish-audit-doc` (Worksuite Post-Execution Audit Report)
- **Read endpoints** (all RBAC-checked via `call.Allowed`):
  - `GET .../overview`
  - `GET .../execution-detail/<name>[?format=csv]`
  - `GET .../history?runbook=&state=&environment=&severity=&service=&category=&q=&limit=`
  - `GET .../export?kind=history|execution&name=...` (formula-safe RFC 4180 CSV neutralizing `=`, `+`, `-`, `@`, `\t`, `\r`, `\n`, and leading whitespace)
  - `GET .../integrations` (live discovery across all 6 optional platform dependencies with graceful degradation)
- **10 MCP tools** (all RBAC-checked) + **embedded `skills/runbook-ops/SKILL.md`** (`tags: [runbooks, sre, incidents, edges]`):
  - `list_runbooks`, `get_execution_detail`, `start_runbook_execution`, `update_runbook_step`, `complete_runbook_execution`, `get_reliability_metrics`, `search_runbook_history`, `get_integrations`, `publish_audit_doc`, `automate_step_workitem`.
- **Console portal UI** (`railgrid-addon-runbooks`):
  - `runbooks` (Catalog): Connected Platform Apps bar (6 pills + Statuspage), active incident alert strip, KPI cards, severity/target filter chips, quick-launch execution modal with live Edge/Infrastructure target picker, dynamic steps editor.
  - `executions/<name>` (Live Execution Console): visual step-by-step progress timeline, live elapsed & step duration timers (`tabular-nums`), target Edge/Infrastructure context card with copyable diagnostic commands, rollback guard callouts, approval gates, correlated Statuspage incident banner, 1-click Worksuite Audit Report & Factory Draft automation modals, and right slide-over `<AgentThread>` Incident Responder Copilot.
  - `history` (History & Reliability): reliability KPI strip, MTTR & Success-Rate SVG analytics charts, step failure hotspots with 1-click Draft automation, and formula-safe CSV export.

## Development & Verification

```sh
make generate
make verify-generate
go vet ./...
RAILGRID_TEST_POSTGRES_URL='postgres://postgres:postgres@127.0.0.1:5439/addon_runbooks?sslmode=disable' go test -race -count=1 ./...
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```
