---
name: incident-comms
description: Monitor live Edge and Infrastructure health, post customer-ready status page updates, correlate support spikes and runbooks, publish blameless Worksuite postmortems, and create Draft Factory remediation WorkItems.
tags: [statuspage, incidents, uptime, sre]
---

# Statuspage Incident Communications

Use this skill when managing service components, diagnosing outages, drafting customer status updates, publishing postmortems, or tracking remediation in the Statuspage add-on (`statuspage.samples.railgrid.ai/v1alpha1`).

## Workflow

1. **Assess live workspace health**
   - Call `get_status_summary` for overall status rollup, KPIs, 90-day component uptime strips, active incidents, and upcoming maintenance windows.
   - Call `get_integrations` to inspect live **Edge** (`KubernetesCluster`, `LinuxServer`) and **Infrastructure** (`Instance`) health alongside Worksuite, Factory, and Agents availability.

2. **Communicate clearly through incident lifecycle phases**
   - Follow the chronological progression: `investigating` → `identified` → `monitoring` → `resolved`.
   - Use calm, customer-facing, blame-free language stating: what is affected, who is impacted, what action is underway, and when the next update will arrive.
   - Never expose internal hostnames, secrets, stack traces, or customer PII in public status updates.
   - Use `post_incident_update` to append timeline updates and `resolve_incident` once stability is confirmed.

3. **Capture blameless postmortems in Worksuite**
   - After resolving a major or critical incident (or when requested), call `publish_postmortem_doc`.
   - Include root cause, mitigation steps, timeline milestones, customer impact, and concrete preventive action items.
   - If Worksuite is unavailable via the add-on service account, present the generated Markdown preview so the operator can publish with their own session or copy/download it.

4. **Track preventive remediation safely in Factory**
   - Call `create_followup_workitem` to turn postmortem action items into engineering work.
   - Remediation WorkItems are **always created in `state: "Draft"`** (never `"Active"`) so engineers review scope before execution.
   - If the workspace Factory CRD rejects `Draft` (schema lag), present the returned copyable `Draft` YAML/JSON manifest.

## Guardrails

- Confirm customer-facing impact severity (`none`, `minor`, `major`, `critical`) before escalating to `major` or `critical`.
- Keep public updates concise and factual — avoid speculation about root cause before it is confirmed.
- Treat unavailable optional integrations gracefully; core status page operations never depend on them.
