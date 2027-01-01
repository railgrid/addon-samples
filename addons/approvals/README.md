# addon-approvals

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://railgrid.ai)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-Internal%20Approvals-067246)](#features)
[![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-0ea5e9)](#architecture)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](../../LICENSE)

> **Non-Affiliation Disclaimer:** This repository is a community-maintained add-on in `railgrid/addon-samples` and is not affiliated with, endorsed by, or sponsored by Zip, ApprovalMax, ServiceNow, Coupa, or any commercial procurement SaaS vendor.

`addon-approvals` is a standalone, self-hosted **multi-stage IT, access, security, legal, headcount, and purchase approval engine** for Railgrid workspaces — zero external SaaS keys required.

## Features

- **Multi-Stage Quorum Engine:** Sequential policy stages with configurable unique-approver quorum, duplicate-vote protection, and instant rejection halt.
- **Exact Minor-Unit Math:** Monetary thresholds and totals stored strictly as `int64` cents — zero floating-point rounding drift.
- **SLA Urgency & Turnaround Analytics:** Automatic deadline calculation from policy `slaHours`, live breach detection, SLA met-rate KPI, bucketed turnaround SVG chart, and category volume breakdown.
- **Optional Railgrid Platform Integrations (`Spec.Requires` `Optional: true`):**
  - **Worksuite (`worksuite.railgrid.ai`):** Publish compliance-ready Markdown audit trails directly via `documentlibraries/default/create-document` (with **"Publish with your session"** `ctx.fetch` fallback, Copy, and Download `.md` when unavailable).
  - **Factory (`factory.providers.railgrid.ai`):** Create follow-up provisioning WorkItems strictly pinned to `spec.state: "Draft"` (never `"Active"`), with YAML/JSON schema-lag remediation manifests when `Draft` isn't supported yet or zero pipelines exist.
  - **Code (`code.railgrid.ai`):** Correlate pull requests with approval requests.
  - **Agents (`agents.ai.railgrid.ai`):** Slide-over **Governance Copilot** (`<AgentThread>`) powered by the embedded `skills/approval-ops/SKILL.md` skill (`tags: [approvals, governance, workflow, audit]`).
- **Companion Cross-Addon Context (`ctx.fetch`):** Automatically correlates live **Expenses** (`expenses.samples.railgrid.ai`), **Contracts** (`contracts.samples.railgrid.ai`), and **Vendors** (`vendors.samples.railgrid.ai`) records on approval detail pages, degrading gracefully when absent.
- **Immutable Audit Trail & Safe Exports:** PostgreSQL `approval_decisions` table protected by workspace-scoped forced Row-Level Security (`USING` + `WITH CHECK`), finalizer cleanup, escaped-`LIKE` search (`GET /audit?q=...`), and formula-safe RFC 4180 CSV exports.
- **MCP-Native:** Nine authorized MCP tools (`list_pending_approvals`, `get_approval_request`, `create_approval_request`, `decide_approval`, `list_approval_policies`, `get_approval_audit`, `get_integrations`, `publish_audit_doc`, `create_followup_workitem`).
- **Console UI:** Connected Apps bar, Executive KPI strip (`tabular-nums`), SLA Turnaround SVG Chart, Visual Multi-Stage Approval Chain Stepper, Related Workspace Context cards, Publish Audit & Draft Follow-up modals, slide-over Governance Copilot, and Policies Library with dynamic stage builder.

## Architecture

- **API Group:** `approvals.samples.railgrid.ai/v1alpha1`
- **CRDs:** `ApprovalPolicy` (`approvalpolicies`), `ApprovalRequest` (`approvalrequests`)
- **Verbs (POST):** `approve`, `reject`, `escalate`, `cancel`, `publish-audit-doc`, `create-followup-workitem`
- **Endpoints (GET):** `/overview`, `/inbox`, `/audit`, `/integrations`
- **Embedded Skill:** `skills/approval-ops/SKILL.md` (`//go:embed all:skills`)

See [SPEC.md](SPEC.md) for the complete contract.

## Development & Verification

```bash
# Regenerate deepcopy & CRDs
GOWORK=off make generate

# Build portal + Go binary
GOWORK=off make build

# Run Go vet & tests with real Postgres (including non-superuser forced RLS)
GOWORK=off go vet ./...
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_approvals?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...

# Portal unit tests, typecheck & production build
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```

## License

Apache License 2.0. See [LICENSE](../../LICENSE).
