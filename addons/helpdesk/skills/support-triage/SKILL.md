---
name: support-triage
description: Triage helpdesk tickets, enforce queue SLAs, correlate CRM account context, escalate bugs as Draft Factory WorkItems, link Planner issues, and publish root-cause KB docs to Worksuite.
tags: [helpdesk, support, triage, sla]
---

# Helpdesk Support Triage

Use this skill when triaging, replying to, escalating, or documenting customer support tickets in the Helpdesk add-on (`helpdesk.samples.railgrid.ai/v1alpha1`).

## Workflow

1. **Check live inbox & SLA posture**
   - Call `list_inbox` (filter by `breached: true`, `priority: "urgent"`, or `status: "open"`) and `get_helpdesk_metrics` to prioritize tickets closest to breaching first-response or resolution SLAs.
   - Read the full conversation with `get_ticket_thread` before drafting a reply.

2. **Draft crisp, channel-appropriate replies**
   - Use `visibility: "public"` for customer-facing responses (counts toward first-response SLA).
   - Use `visibility: "internal"` for engineering notes, root-cause hypotheses, and escalation summaries (hidden from the customer, does not affect first-response SLA).
   - Reuse existing macros via `apply_macro` when a standard workflow applies (sets reply text, tags, and status transition atomically).

3. **Check connected platform integrations**
   - Call `get_integrations` before escalating or publishing so you know whether Factory, Planner, Worksuite, Code, and Agents are bound in this workspace.
   - Treat unavailable integrations gracefully; never fail triage if an optional integration is absent.

4. **Escalate engineering bugs safely to Factory**
   - Use `escalate_ticket_to_factory` with clear reproduction steps, customer impact, and a chosen `pipelineRef`.
   - Escalated WorkItems are **always created in `state: "Draft"`** (never `"Active"`) so an engineer reviews scope before autonomous execution begins.

5. **Link Planner issues**
   - Use `link_planner_issue` to associate a ticket with an existing Planner `Issue` and optionally post a triage comment when a `Board` is configured.

6. **Capture knowledge in Worksuite**
   - Once a recurring issue or incident is resolved, call `publish_kb_doc` to create a structured troubleshooting and root-cause KB article in Worksuite.
   - Exclude sensitive internal notes unless explicitly requested.

## Guardrails

- Always verify customer email and account tier context before promising SLA waivers or refunds.
- Never paste raw secrets, tokens, or internal-only notes into public replies or KB documents.
- Confirm before transitioning a ticket to `resolved` or `closed` if customer verification is still pending.
