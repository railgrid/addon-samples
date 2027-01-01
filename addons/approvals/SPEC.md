# `addon-approvals` Specification

## Overview

`addon-approvals` is a standalone, zero-external-key Railgrid add-on providing a multi-stage IT, access, security, legal, headcount, and purchase approval workflow engine backed by Kubernetes Resource Model (KRM) objects and workspace-isolated PostgreSQL with forced row-level security.

- **Add-on Name:** `approvals`
- **API Group / Version:** `approvals.samples.railgrid.ai/v1alpha1`
- **Database Migration:** `migrations/0001_create_approvals.sql`
- **Console Custom Element:** `<railgrid-addon-approvals>` (`RailgridAddonApprovals`)

## Custom Resources (Cluster-Scoped)

### `ApprovalPolicy` (`approvalpolicies`)

Defines reusable sequential approval stages, quorum rules, and SLA targets.

- `spec`: `displayName`, `description`, `category` (`purchase | access | security | legal | headcount`), `minAmountCents` (`int64`), `slaHours` (`int`), `stages` (`[]PolicyStage`: `key`, `label`, `approvers`, `quorum >= 1`), `tags`.
- `status`: `requestCount`, `pendingCount`, `breachedCount`, `observedGeneration`, `conditions`.

### `ApprovalRequest` (`approvalrequests`)

Tracks a single request through its policy's sequential review stages.

- `spec`: `title`, `description`, `category`, `policyRef`, `requester`, `team`, `amountCents` (`int64`), `currency`, `priority` (`low | normal | high | urgent`), `state` (`pending | approved | rejected | cancelled`), `currentStageIndex`, `submittedAt`, `dueAt`, `resolvedAt`, `justification`.
- `status`: `stageCount`, `approvalsInStage`, `requiredInStage`, `decisionCount`, `slaBreached`, `escalated`, `observedGeneration`, `conditions`.
- **Finalizer:** `approvals.samples.railgrid.ai/decisions` deletes all `approval_decisions` rows for `request.UID` before releasing deletion.

## PostgreSQL Schema

```sql
CREATE TABLE approval_decisions (
    workspace text NOT NULL,
    id text NOT NULL,
    request_uid text NOT NULL,
    request_name text NOT NULL,
    stage_key text NOT NULL,
    stage_label text NOT NULL,
    actor text NOT NULL,
    decision text NOT NULL CHECK (decision IN ('approved', 'rejected', 'escalated', 'cancelled', 'commented')),
    comment text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);
```

Indexes:
- `approval_decisions_by_request (workspace, request_uid, created_at ASC)`
- `approval_decisions_by_time (workspace, created_at DESC)`

Row-level security is enabled and forced by `github.com/railgrid/railgrid/pkg/addons/sdk/database` using `workspace = current_setting('railgrid.workspace', true)` for both `USING` and `WITH CHECK`.

## Verbs (POST-only, `{"input": ...}` envelope)

All verbs enforce `call.Allowed` (`update` on `approvalrequests/<name>`):

| Verb | Behavior |
| --- | --- |
| `approvalrequests/approve` | Validates `pending`, rejects duplicate actor vote in current stage (`409`), records immutable decision, evaluates quorum, advances stage or finalizes `approved`. |
| `approvalrequests/reject` | Requires non-empty `comment` (`400`), records immutable decision, transitions immediately to `rejected`. |
| `approvalrequests/escalate` | Records `escalated` decision and bumps priority to `urgent`. |
| `approvalrequests/cancel` | Records `cancelled` decision and transitions to `cancelled`. |

## Read Endpoints (GET-only)

All endpoints enforce `call.Allowed`:

| Endpoint | Query Parameters | Purpose |
| --- | --- | --- |
| `/overview` | — | KPIs (pending, breached, approved spend cents, avg turnaround hours), category breakdown, policy summaries, recent requests. |
| `/inbox` | `actor`, `state`, `category`, `priority`, `q` | Filterable request queue sorted by SLA urgency. |
| `/audit` | `request`, `limit` | Immutable decision audit trail (`ASC` for single request, `DESC` workspace-wide). |

## MCP Tools

All MCP tools enforce `call.Allowed`:

- `list_pending_approvals`
- `get_approval_request`
- `create_approval_request`
- `decide_approval`
- `list_approval_policies`
- `get_approval_audit`

## Console UI Routes

- `inbox` (default): KPI cards, filters, SLA-sorted queue, 1-click Demo Seeder, New Request modal.
- `requests/<name>`: Multi-stage quorum stepper, SLA banner, decision actions, metadata & justification, immutable audit trail.
- `policies` / `policies/<name>`: Policies library, stage pipeline previews, New/Edit/Delete modal with dynamic stage builder.
