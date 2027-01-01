# addon-statuspage

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://railgrid.ai)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-Zero%20API%20Keys-067246)](#)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](../../LICENSE)

A standalone, self-hosted **Atlassian Statuspage / Better Stack replacement** built as a Railgrid add-on — **zero external SaaS keys**, workspace-isolated Postgres with forced Row-Level Security, optional deep Railgrid platform integrations, watch-driven Kubernetes controllers, MCP tools + embedded `incident-comms` skill, and a commercial Violet Circuit Console UI.

> **Reference Disclaimer:** This repository is an Apache 2.0–licensed reference add-on maintained under `railgrid/addon-samples` demonstrating a production-ready Railgrid add-on with CRDs, Postgres RLS, optional platform `Uses`, verbs, backend endpoints, MCP tools, embedded skills, and Console UI.

## What You Get

- **CRDs (`statuspage.samples.railgrid.ai/v1alpha1`)**: `ServiceComponent`, `StatusIncident`, `MaintenanceWindow` (cluster-scoped).
- **90-Day Uptime History & Incident Timelines**: Postgres tables (`statuspage_daily_uptime`, `statuspage_updates`) strictly scoped per workspace with forced RLS and finalizer cleanup.
- **Optional Platform Integrations (`Spec.Requires` all `Optional: true`)**:
  - **Edges (`edges.railgrid.ai`)**: Live `KubernetesCluster` and `LinuxServer` connectivity health mapped to components.
  - **Infrastructure (`infrastructure.railgrid.ai`)**: Live `Instance` readiness badges mapped to components.
  - **Worksuite (`worksuite.railgrid.ai`)**: 1-click **Publish Blameless Postmortem** via virtual `documentlibraries/default/create-document` with direct user-session retry, **Copy Markdown**, and **Download `.md`** fallback.
  - **Factory (`factory.providers.railgrid.ai`)**: 1-click **Create Remediation WorkItem** strictly forcing `spec.state: "Draft"` (never `"Active"`), returning copyable `Draft` YAML/JSON on unavailable or schema-lag responses.
  - **Agents (`agents.ai.railgrid.ai`)**: Right slide-over `<AgentThread>` **Incident Comms Copilot** powered by the bundled `skills/incident-comms/SKILL.md` skill.
- **Companion Cross-Addon Integrations (`ctx.fetch`)**:
  - **`addon-helpdesk` (`helpdesk.samples.railgrid.ai`)**: Correlated open/urgent/SLA-breached customer support ticket spike detection on incident detail pages.
  - **`addon-runbooks` (`runbooks.samples.railgrid.ai`)**: 1-click jump links to matching mitigation runbooks.
- **7 Verbs**: `servicecomponents/set-status`, `servicecomponents/record-uptime`, `statusincidents/post-update`, `statusincidents/resolve`, `statusincidents/publish-postmortem`, `statusincidents/create-followup-workitem`, `maintenancewindows/transition`.
- **4 Backend Endpoints (RBAC-gated)**: `GET /summary`, `GET /updates`, `GET /uptime`, `GET /integrations`.
- **10 MCP Tools + Embedded Skill**: `get_status_summary`, `create_incident`, `post_incident_update`, `resolve_incident`, `set_component_status`, `schedule_maintenance`, `list_incidents`, `get_integrations`, `publish_postmortem_doc`, `create_followup_workitem`, plus `skills/incident-comms/SKILL.md` (`tags: [statuspage, incidents, uptime, sre]`).
- **Commercial Console UI**:
  - **Status Overview**: Overall System Health Hero Banner, Connected Apps bar, **Public Status Preview** toggle, crisp **90-Day Daily Uptime Bar Strip SVG** with interactive hover tooltips (`tabular-nums`), live **Edge / Infra Health Mapping** badges, and 1-click **Seed Demo**.
  - **Incident Detail**: Progression stepper (`Investigating → Identified → Monitoring → Resolved`), chronological timeline, **Helpdesk Ticket Spike** card, **Mitigation Runbooks**, copyable **Customer Comms Templates**, Worksuite Postmortem & Factory Draft modals, and slide-over **Incident Comms Copilot**.
  - **Incidents & Components**: Formula-safe RFC 4180 **Export CSV** on incidents, components, and maintenance windows, plus Edge/Infra resource mapping modal.

See [SPEC.md](SPEC.md) for the complete architecture and API specification.

## Development & Verification

```bash
# Build portal + Go binary
GOWORK=off make build

# Run Vitest + typecheck + Go tests + vet
cd portal && npm test && npx vue-tsc --noEmit && npm run build && cd ..
GOWORK=off go vet ./...

# Run real-Postgres + non-superuser RLS integration tests
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_statuspage?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...
```

## License

Licensed under the [Apache License, Version 2.0](../../LICENSE).
