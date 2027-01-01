---
name: uptime-sre
description: Monitor synthetic probes and heartbeats, analyze P50/P95/P99 latency and 90-day SLA trends, correlate Statuspage incidents and Runbooks, publish SLA reports to Worksuite, and create Draft Factory remediation WorkItems.
tags: [uptime, sre, monitoring, sla]
---

# Uptime SRE & Synthetic Monitoring

Use this skill when investigating monitor health, latency percentiles, availability SLAs, maintenance windows, or alert policies in the Uptime add-on (`uptime.samples.railgrid.ai/v1alpha1`).

## Workflow

1. **Assess live workspace availability and integrations**
   - Call `get_uptime_overview` for global 30-day uptime, up/degraded/down/paused counts, average p95/p99 latency, firing alerts, and per-monitor check strips.
   - Call `get_integrations` to inspect optional **Edges** (`KubernetesCluster`, `LinuxServer`), **Infrastructure** (`Instance`), **Worksuite**, **Factory**, and **Agents** connectivity.

2. **Diagnose latency and error spikes**
   - Call `get_monitor_checks` (with optional `monitor`, `search`, and `limit`) to inspect recent probe status codes, error messages, SSL certificate days remaining, and regional anomalies.
   - Call `get_sla_report` with `days` (`7`, `30`, or `90`) to quantify availability percentages and P50/P95/P99 latency percentiles across monitors.
   - Record synthetic probes or heartbeats with `record_check_result`, or silence alerts during planned changes with `pause_monitor` / `MaintenanceWindow`.

3. **Publish SLA reports to Worksuite**
   - Call `publish_sla_report` to generate a structured Markdown SLA & reliability report and store it in Worksuite (`documentlibraries/default/create-document`).
   - If Worksuite is unavailable via the add-on service account, share the returned `previewMarkdown` so the operator can publish with their own session or download the `.md` file.

4. **Track remediation safely in Factory**
   - Call `create_remediation_workitem` to turn repeated failures, latency budget breaches, or expiring certificates into a tracked engineering task.
   - Remediation WorkItems are **always created in `state: "Draft"`** (never `"Active"`) so humans review scope before execution.
   - If the workspace Factory CRD rejects `Draft` (schema lag), present the returned copyable `Draft` YAML/JSON manifest.

## Guardrails

- Never bypass `call.Allowed` workspace RBAC checks or suppress active incidents without explicit operator confirmation.
- Escape `LIKE` wildcards (`\`, `%`, `_`) when searching check messages; never treat user input as raw SQL or CSV formulas.
- Treat absent optional integrations gracefully; core synthetic monitoring, heartbeats, alerting, and SLA reporting work standalone with zero external SaaS keys.
