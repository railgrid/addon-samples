# addon-uptime

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://github.com/railgrid/railgrid)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-Better%20Stack%20%7C%20Pingdom%20%7C%20Datadog%20Synthetics-067246)](SPEC.md)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](../../LICENSE)

Standalone synthetic monitoring, heartbeat tracking, SLA reporting, alert policies, and maintenance windows for [Railgrid](https://github.com/railgrid/railgrid) workspaces — a wholesale Better Stack / Pingdom / Datadog Synthetics replacement with **zero external SaaS keys**.

## Highlights

- **Cluster-scoped CRDs (`uptime.samples.railgrid.ai/v1alpha1`):** `UptimeMonitor`, `AlertPolicy`, `MaintenanceWindow`
- **Multi-tenant Postgres storage:** `uptime_checks` with strict `$1` workspace scoping, non-superuser Row-Level Security (`FORCE ROW LEVEL SECURITY`), escaped `LIKE` search wildcards (`\`, `%`, `_`), and finalizer-driven cleanup
- **Watch-driven multicluster controllers:** No polling loops or goroutine timers
- **Optional Platform `Uses` (`Optional: true`, gracefully degraded):**
  - `edges` (`edges.railgrid.ai`): `kubernetesclusters`, `linuxservers` (`get`/`list`)
  - `infrastructure` (`infrastructure.railgrid.ai`): `instances` (`get`/`list`)
  - `worksuite` (`worksuite.railgrid.ai`): `documents`, `documentlibraries`, virtual `documentlibraries/default/create-document` (with **Markdown preview** + **"Publish with your session"** fallback + Copy/Download `.md`)
  - `factory` (`factory.providers.railgrid.ai`): `pipelines`, `workitems` (strictly forces `spec.state: "Draft"` remediation WorkItems + copyable `Draft` YAML/JSON on schema lag)
  - `agents` (`agents.ai.railgrid.ai`): `agents`, `agents/run`, `runs` powering the slide-over `<AgentThread>` **SRE Copilot**
- **Companion Cross-Addon Integrations (`ctx.fetch`):**
  - `statuspage` (`statuspage.samples.railgrid.ai`): correlated active/recent incidents on monitor list and detail views
  - `runbooks` (`runbooks.samples.railgrid.ai`): matching remediation runbooks with 1-click jump links
- **Embedded Skill:** `skills/uptime-sre/SKILL.md` (`tags: [uptime, sre, monitoring, sla]`) embedded via `//go:embed all:skills` and surfaced via `ctx.publishViewState`
- **Verbs (all RBAC-gated with `call.Allowed`):** `record-check`, `pause`, `resume`, `acknowledge`, `publish-sla-report`, `create-remediation-workitem`, and maintenance window `transition`
- **Backend endpoints:** `GET /overview`, `GET /checks` (with UID/name validation & literal `search`), `GET /sla`, `GET /integrations`
- **MCP tools:** `get_uptime_overview`, `list_monitors`, `create_monitor`, `record_check_result`, `get_monitor_checks`, `pause_monitor`, `get_sla_report`, `get_integrations`, `publish_sla_report`, `create_remediation_workitem`
- **Console UI:** Violet Circuit light-default micro-frontend with Connected Apps bar, Executive KPI strip (`tabular-nums`), SVG **90-day Uptime sparklines** & **P50/P95/P99 Latency curves**, formula-safe RFC 4180 CSV export, **Publish SLA Report → Worksuite**, **Create Remediation → Factory Draft**, correlated Statuspage/Runbooks cards, slide-over **SRE Copilot**, and idempotent **Seed Demo**

See [SPEC.md](SPEC.md) for the full API, database schema, and state-derivation specification.

## Development

```sh
GOWORK=off make generate        # regenerate deepcopy methods and CRDs
GOWORK=off make build           # build portal/dist/main.js + bin/addon
GOWORK=off make test            # run Vitest + Go unit tests
GOWORK=off make vet             # run go vet ./...
```

Run Postgres integration & RLS isolation tests:

```sh
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_uptime?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...
```

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](../../LICENSE). This standalone community add-on is provided as-is without warranty, independently maintained under `github.com/railgrid/addon-samples/addons/uptime`.
