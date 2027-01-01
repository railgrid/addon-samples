# addon-okrs

![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8?style=flat-square)
![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-OKRs-067246?style=flat-square)
![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-0a66c2?style=flat-square)
![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue?style=flat-square)

Standalone **Objectives & Key Results (OKRs)** Railgrid add-on replacing Lattice, WorkBoard, Ally, and Viva Goals with zero external SaaS keys.

## Features

- **Cluster-scoped CRDs (`okrs.samples.railgrid.ai/v1alpha1`):** `Cycle`, `Objective`, and `KeyResult` with exact `int64` (`math/big`) progress scoring (increasing & decreasing targets, currency cents, percentages, booleans) and weighted rollups.
- **Cycle-safe Alignment Tree:** Hierarchical Company → Department → Team tree with automatic cycle detection, expand/collapse controls, status filtering, and expected-pace tracking (`on_track`, `at_risk`, `behind`, `completed`).
- **Immutable Check-in History:** Workspace-scoped PostgreSQL table (`okr_checkins`) protected by forced row-level security (`railgrid.workspace`) and cleaned up via `okrs.samples.railgrid.ai/checkins` finalizer.
- **Optional Railgrid Platform Integrations (`Spec.Requires` all `Optional: true`):**
  - `worksuite` (`worksuite.railgrid.ai`): 1-click **Publish QBR → Worksuite** via virtual `documentlibraries/default/create-document` with clean `available: false` preview & browser-session fallback (`Publish with your session`, Copy Markdown, Download `.md`).
  - `planner` (`planner.providers.railgrid.ai`): live board & issue counts.
  - `code` (`code.railgrid.ai`): live repository & open/merged pull request counts.
  - `agents` (`agents.ai.railgrid.ai`): right slide-over **OKR Coach Copilot** drawer with bundled `skills/okr-coaching/SKILL.md` (`tags: [okrs, strategy, planning, qbr]`).
- **Companion Cross-Addon Signal Cards (via `ctx.fetch`, gracefully absent):**
  - `addon-crm`: Won ARR, Weighted Pipeline, & Win Rate surfaced next to Revenue KRs.
  - `addon-experiments`: significant A/B wins & lift highlights surfaced next to Growth/Activation KRs.
  - `addon-helpdesk`: SLA attainment % & CSAT surfaced next to Support/Reliability KRs.
- **Verbs & Read Endpoints:**
  - Endpoints: `/overview`, `/alignment` (with `confidenceDistribution`, `statusDistribution`, `paceTrajectory`), `/checkins`, `/integrations` (all RBAC-gated).
  - Verbs: `keyresults/checkin`, `objectives/update-status`, `objectives/publish-qbr-doc`, `cycles/close-cycle`, `cycles/publish-qbr-doc`.
- **MCP Tools:** `list_cycles`, `list_objectives`, `create_objective`, `create_key_result`, `record_okr_checkin`, `get_alignment_tree`, `get_at_risk_okrs`, `get_integrations_status`, `get_okr_metrics`, `publish_cycle_qbr_doc`, `publish_objective_qbr_doc`.
- **Console UI (`portal/`):** Light/Dark Violet Circuit pages (`alignment`, `objectives/<name>`, `cycles`) with Connected Apps bar, Live Railgrid Signal Cards, Cycle Pace vs Actual & Confidence Distribution SVG charts, Weekly Check-in Slider modal, formula-safe RFC 4180 CSV export, Markdown QBR export, and right slide-over `<AgentThread>` OKR Coach Copilot.

## Development

```bash
make generate
make build
make test
make verify-generate
```

Run database tests with forced non-superuser RLS verification:

```bash
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_okrs?sslmode=disable" \
  go test -race -count=1 -v ./...
```

Frontend verification:

```bash
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```

## Non-Affiliation Disclaimer

`addon-okrs` is a community-maintained add-on in `railgrid/addon-samples` and is not affiliated with, endorsed by, or sponsored by Lattice, WorkBoard, Ally.io, Microsoft Viva Goals, or Railgrid.
