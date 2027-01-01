# addon-experiments

![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)
![SaaS Killer](https://img.shields.io/badge/Category-SaaS%20Killer-067246)
![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-0ea5e9)
![License](https://img.shields.io/badge/License-Apache%202.0-blue)

Flagship A/B testing, deterministic SHA-256 traffic bucketing, frequentist statistical analysis, and Railgrid platform integration suite — a self-hosted replacement for Statsig, GrowthBook, and Optimizely with **zero external SaaS keys**.

## Highlights

- **Deterministic SHA-256 bucketing:** Pure, repeatable assignment returning bucket basis points (`0..9999`) with independent allocation and variant salts (`GET /assign`).
- **Exact frequentist statistical engine:**
  - Pooled two-proportion z-test, two-sided p-value, relative & absolute lift %, unpooled Wald 95% confidence intervals (`ciLower`/`ciUpper`), and achieved statistical power (`observedPower`).
  - Interactive **Power & Sample Size Calculator** (`GET /sample-size` + client-side sensitivity curve) using Acklam's inverse normal CDF.
  - Sequential **Cumulative Conversion & p-Value Trend** series, **Dimension / Segment Breakdown**, direction-aware **Primary + Guardrail Pulse Scoreboard**, and chi-squared **Sample Ratio Mismatch (SRM)** warnings (`p < 0.01` warning / `p < 0.001` critical).
- **Multi-tenant PostgreSQL with forced RLS & idempotent ingestion:** Raw `experiment_events` (with `segment` attribution) and atomic `experiment_daily_rollups` updated in a single idempotent CTE (`ON CONFLICT (workspace, id) DO NOTHING RETURNING ...`), isolated per workspace via forced non-superuser RLS and cleaned up on CR deletion via finalizer.
- **Commercial Statsig / GrowthBook Console UI:**
  - **Experiments List:** 1×4 executive KPI strip (`tabular-nums`), live 6-pill Railgrid Platform status bar, Status/Tag/Repository filters, inline lift + mini CI whisker sparklines, and a 3-step Create Experiment modal (Hypothesis/Code/Flag → Primary/Guardrails → Traffic Split Sliders totaling 100% + Power Estimator).
  - **Experiment Detail:** Target Sample Size progress bar, Primary & Guardrail Pulse cards, **SVG Forest Plot** around the 0% baseline, dual-mode **Sequential Conversion / p-Value Trend SVG** with hover tooltips, **1-click Export Readout (Markdown)** & **Export Results (formula-safe CSV)**, **Warehouse & Semantic SQL** tab, **Assignment & Exposure Debugger**, **Code & Rollout** tab (Code PRs + Worksuite Readout with direct-session fallback + Draft Factory WorkItem), and a slide-over **Experiment Analyst** `<AgentThread>` drawer.
  - **Metrics Catalog:** Source badges (`Native SDK`, `Semantic AI`, `Data Warehouse`), live SemanticModel / DataWarehouse Table browsers, and interactive Power & Sample Size Calculator.

## Optional Railgrid Platform Integrations (`Spec.Requires` + `Uses`)

All 6 platform add-ons are declared with `Optional: true` in `Spec.Requires` and matching `Uses` claims (`main.go`). Every handler degrades gracefully (`available: false`, never HTTP 500) when optional add-ons are absent or unauthorized:

| Platform Add-on | API Group | Claimed Resources & Verbs | Capability |
| --- | --- | --- | --- |
| `semantic-ai` | `semantic-ai.railgrid.ai` | `semanticmodels` (`get`,`list`), `describe-model`, `generate-sql`, `search-semantics` (`create`) | Compile governed Ossie SQL for experiment metrics |
| `data-warehouse` | `data-warehouse.railgrid.ai` | `warehouses` (`get`,`list`), `tables` (`get`,`list`), `query-table`, `execute-sql` (`create`) | Execute read-only warehouse SQL to ingest exposures & conversions |
| `worksuite` | `worksuite.railgrid.ai` | `documents` (`get`,`list`,`create`), `documentlibraries` (`get`,`list`), `list-documents`, `create-document` (`create`) | Publish Statsig-style Markdown Experiment Readouts (with direct user-session fallback) |
| `code` | `code.railgrid.ai` | `repositories` (`get`,`list`), `pullrequests` (`get`,`list`) | Link experiments to repositories, feature flags, and open PRs |
| `factory` | `factory.providers.railgrid.ai` | `pipelines` (`get`,`list`), `workitems` (`get`,`list`,`create`) | Create **`state: "Draft"`** rollout / flag-cleanup WorkItems (never `"Active"`) |
| `agents` | `agents.ai.railgrid.ai` | `agents` (`get`,`list`), `agents/run` (`create`), `runs` (`get`,`list`) | Slide-over Experiment Analyst `<AgentThread>` drawer pre-seeded with experiment context |

## MCP Tools & Bundled Agent Skill

All MCP tools verify caller RBAC via `call.Allowed` before reading or mutating workspace objects:

- **Core Experiment & Metric Tools:** `list_experiments`, `get_experiment_results`, `create_experiment`, `assign_variant`, `record_experiment_event`, `update_experiment_state`, `list_metrics` (+ SDK-generated `list_*` / `get_*` read tools)
- **Analytics & Platform Integration Tools:** `get_integrations`, `calculate_sample_size`, `sync_warehouse_metrics`, `publish_experiment_readout`, `create_rollout_workitem`
- **Bundled Skill (`//go:embed all:skills`):** `skills/experiment-analysis/SKILL.md` (`railgrid+skill://experiments/experiment-analysis/SKILL.md`, tags: `experiments`, `analytics`, `ab-testing`, `statistics`) guides workspace agents through SRM-first auditing, 95% CI & guardrail evaluation, warehouse SQL sync, Worksuite readouts, and Draft Factory rollouts.

## Live Workspace Notes (`railgrid-dev`)

- **Worksuite virtual `default` library:** Worksuite serves `documentlibraries/default/create-document` virtually when 0 `DocumentLibrary` CRs exist. If cross-addon `verbcall` returns 404/403 in a workspace, `publish-readout` degrades cleanly (`available: false` + full Markdown), and the UI offers **"Publish with your session"** (calling Worksuite directly via `ctx.fetch`) plus 1-click Markdown copy/download.
- **Factory `Draft`-only enforcement:** `create-rollout-workitem` unconditionally submits `spec.state: "Draft"` (never `"Active"`). On older Factory CRD schemas that do not yet permit `"Draft"`, the verb returns structured remediation guidance plus ready-to-copy Draft YAML and JSON manifests instead of failing with HTTP 502.

## Development & Verification

```bash
# Regenerate deepcopy & CRDs
GOWORK=off make generate

# Build portal + Go binary
GOWORK=off make build

# Run Go vet & unit tests (including portal Vitest)
GOWORK=off go vet ./...
GOWORK=off make test

# Run full Go race tests against PostgreSQL (including non-superuser forced RLS)
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_experiments?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...

# Frontend typecheck, unit tests, and bundle build
cd portal && npm test && npx vue-tsc --noEmit && npm run build

# Verify generated artifacts are clean
GOWORK=off make verify-generate
```

See [SPEC.md](SPEC.md) for API schemas, endpoints, verbs, and statistical definitions.

---

*Not affiliated with or endorsed by Statsig, GrowthBook, Optimizely, Eppo, or Railgrid Inc. Licensed under the Apache License, Version 2.0.*
