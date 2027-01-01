---
name: runbook-ops
description: Execute operational runbooks across Railgrid Edges and Infrastructure, enforce approval gates, correlate Statuspage incidents, publish Worksuite audit reports, and draft Factory automation WorkItems.
tags: [runbooks, sre, incidents, edges]
---

# Runbooks SRE Operations & Incident Response

Use this skill when discovering runbooks, launching and guiding live incident executions, inspecting Edge or Infrastructure targets, checking reliability/MTTR trends, publishing post-execution audit reports to Worksuite, or automating manual runbook steps via Draft Factory WorkItems in `addon-runbooks` (`runbooks.samples.railgrid.ai/v1alpha1`).

## Standard Operating Workflow

1. **Discover live workspace integrations & runbooks**
   - Call `get_integrations` first so you know which Railgrid platform add-ons are bound in the workspace (`edges`, `infrastructure`, `code`, `worksuite`, `factory`, `agents`) and which live Kubernetes clusters, Linux/macOS/Windows servers, Infrastructure instances, and Code repos exist.
   - Call `list_runbooks` (filtering by `service`, `severity`, `category`, `activeOnly`, or `q`) to pick the right active procedure for the incident or maintenance window.

2. **Launch and guide interactive executions**
   - Call `start_runbook_execution` with `runbook`, `environment` (`prod`, `staging`, `dev`), optional `incidentRef`, and optional `targetKind` / `targetName` pointing to a discovered Edge resource or Infrastructure instance.
   - Call `get_execution_detail` to inspect ordered steps, elapsed duration, SLA variance, approval gates, commands, and rollback notes.
   - Advance steps with `update_runbook_step` (`in_progress`, `completed`, `skipped`, `failed`), recording clear `outputNote` evidence on every transition.
   - **Approval gates are strict**: never bypass or skip a `requiresApproval` step without an explicit, documented `overrideReason` approved by the incident commander or on-call lead.
   - Finalize the run with `complete_runbook_execution` (`completed`, `failed`, or `aborted`) including a concise handoff `summary`.

3. **Analyze reliability & bottlenecks**
   - Call `get_reliability_metrics` and `search_runbook_history` to surface per-runbook success rates, MTTR vs estimated SLA, and recurring failing/slow steps.

4. **Publish Post-Execution Audit Reports to Worksuite**
   - After resolving or finalizing an execution, call `publish_audit_doc` with the `execution` name, `rootCause`, and `followUpActions`.
   - If Worksuite is not bound or unavailable via the add-on identity (`available: false`), hand back the generated `previewMarkdown` cleanly so the operator can publish with their own session or copy/download the Markdown report.

5. **Automate toil steps safely in Factory (`Draft` only)**
   - For repetitive or failure-prone manual steps, call `automate_step_workitem` specifying the `runbook`, `stepId`, and target `pipelineRef`.
   - Automation WorkItems are **strictly created in `state: "Draft"`** (never `"Active"`) so an SRE reviews the scope and safety checks before autonomous execution begins.
   - If the cluster's Factory CRD rejects `Draft` (`schemaLag: true`), surface the returned `manifestYAML` / `manifestJSON` remediation manifest without ever downgrading to `"Active"`.

## Safety & Guardrails

- Never fabricate command outputs or mark steps `completed` without operator verification.
- Never paste credentials, kubeconfig secrets, SSH private keys, or API tokens into step `outputNote`, `summary`, Worksuite audit documents, or Factory WorkItems.
- Always surface a step's `rollbackNote` before suggesting any destructive production change.
