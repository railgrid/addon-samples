---
name: approval-ops
description: Triage multi-stage IT, access, security, legal, headcount, and purchase approval requests, enforce quorum and SLA rules, correlate spend/contract/vendor context, publish Worksuite audit trails, and draft Factory follow-up WorkItems.
tags: [approvals, governance, workflow, audit]
---

# Approvals Governance & Workflow Operations

Use this skill when inspecting approval queues, reviewing SLA breach risk, evaluating multi-stage quorum progress, recording approve/reject/escalate/cancel decisions, publishing immutable audit trails to Worksuite, or creating Draft follow-up WorkItems in Factory via `addon-approvals` (`approvals.samples.railgrid.ai/v1alpha1`).

## Standard Operating Workflow

1. **Discover workspace integrations & policy context**
   - Call `get_integrations` first to see which optional Railgrid platform add-ons are bound (`worksuite`, `factory`, `code`, `agents`).
   - Call `list_approval_policies` to understand stage sequences, authorized approvers, quorum thresholds, and SLA hour targets.

2. **Triage pending & SLA-breached requests**
   - Call `list_pending_approvals` (optionally filtering by `actor`, `category`, or `priority`). Results are ordered by SLA urgency (breached pending requests first, then earliest `dueAt`).
   - Call `get_approval_request` to inspect the full CR spec, stage-by-stage quorum progress, policy stages, and immutable PostgreSQL decision history.
   - Use `get_approval_audit` (optionally with `request` or `q`) to audit historical approvals, rejections, and escalations across the workspace.

3. **Record decisions safely**
   - Call `decide_approval` with `decision` (`approve`, `reject`, `escalate`, or `cancel`).
   - **Duplicate-vote protection:** Each unique actor may approve a stage only once; quorum requires distinct approvers.
   - **Rejection requires rationale:** Always supply a clear, factual `comment` when calling `reject`.
   - Never approve a request on behalf of another stakeholder without explicit authorization.

4. **Publish Audit Trails to Worksuite**
   - Call `publish_audit_doc` with the `request` name (and optional `library`, `title`, `executiveSummary`) to publish a formatted Markdown audit packet directly into Worksuite (`documentlibraries/{library}/create-document`).
   - If Worksuite is unavailable via the add-on service account (`available: false`), surface the returned `previewMarkdown` so the operator can publish using their own session or copy/download the `.md` file.

5. **Create Follow-up WorkItems in Factory (`Draft` only)**
   - Call `create_followup_workitem` with the `request` name and optional `pipelineRef` to track provisioning, procurement onboarding, or remediation work.
   - Follow-up WorkItems are **strictly created in `spec.state: "Draft"`** (never `"Active"`).
   - If Factory is unavailable, has zero pipelines, or returns `schemaLag: true`, present the returned `manifestYAML` / `manifestJSON` remediation manifest without ever downgrading to `"Active"`.

## Safety & Guardrails

- Never invent approval votes, bypass stage quorum, or fabricate policy thresholds.
- Never paste payment card numbers, API keys, credentials, or SSNs into decision comments, justifications, Worksuite audit docs, or Factory WorkItems.
- Always surface exact monetary values using the request currency and minor-unit amounts (`amountCents`).
