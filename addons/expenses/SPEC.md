# `addon-expenses` Specification

## Overview

`addon-expenses` is a standalone, self-hosted expense management Railgrid add-on replacing external SaaS tools such as Expensify and Ramp Expenses with zero external SaaS API keys.

- **Add-on name:** `expenses`
- **API group / version:** `expenses.samples.railgrid.ai/v1alpha1`
- **Scope:** Cluster-scoped CRDs (bound per kcp logical workspace)
- **Persistence:** kcp objects (policies & report headers/lifecycle) + PostgreSQL ledger (`expense_items`, `expense_audit_log`) with forced row-level security (`relrowsecurity=true`, `relforcerowsecurity=true`)

## Custom Resources

### `ExpensePolicy` (`expensepolicies`)

| Field | Type | Description |
| --- | --- | --- |
| `spec.displayName` | `string` | Human-readable policy name |
| `spec.description` | `string` | Scope and guidelines |
| `spec.categories` | `[]string` | Allowed categories (empty allows any) |
| `spec.maxItemAmountCents` | `int64` | Flags line items exceeding this minor-unit amount |
| `spec.autoApproveUnderCents` | `int64` | Auto-approves submitted reports at or below this total with zero violations |
| `spec.receiptRequiredOverCents` | `int64` | Flags items over this amount without `receiptRef` |
| `spec.monthlyBudgetCents` | `int64` | Monthly budget ceiling for utilization tracking |
| `spec.currency` | `string` | ISO-4217 code (default `USD`) |
| `spec.approvers` | `[]string` | Authorized approver identities |
| `status.reportCount` | `int32` | Total reports referencing the policy |
| `status.pendingCount` | `int32` | Reports awaiting review (`submitted`) |
| `status.approvedSpendCents` | `int64` | Sum of `approved` and `reimbursed` totals |
| `status.budgetUtilizationPct` | `int32` | Clamped integer percentage `0..100` |
| `status.observedGeneration` | `int64` | Last reconciled generation |
| `status.conditions` | `[]Condition` | Includes `Ready` |

### `ExpenseReport` (`expensereports`)

| Field | Type | Description |
| --- | --- | --- |
| `spec.title` | `string` | Short report title |
| `spec.employeeEmail` | `string` | Submitter email |
| `spec.department` | `string` | Cost center / department |
| `spec.policyRef` | `string` | Referenced `ExpensePolicy` name |
| `spec.state` | `enum` | `draft`, `submitted`, `approved`, `rejected`, `reimbursed` |
| `spec.currency` | `string` | ISO-4217 code (default `USD`) |
| `spec.notes` | `string` | Business context |
| `spec.submittedAt` | `string` | RFC-3339 timestamp |
| `spec.approvedBy` | `string` | Approver identity or `policy:auto-approve` |
| `spec.approvedAt` | `string` | RFC-3339 timestamp |
| `spec.reimbursedAt` | `string` | RFC-3339 timestamp |
| `spec.rejectionReason` | `string` | Reason recorded on rejection |
| `status.itemCount` | `int32` | Number of ledger line items |
| `status.totalCents` | `int64` | Integer-cents sum of all line items |
| `status.policyViolationCount` | `int32` | Count of line items with policy violations |
| `status.reimbursableCents` | `int64` | Integer-cents sum of reimbursable line items |
| `status.observedGeneration` | `int64` | Last reconciled generation |
| `status.conditions` | `[]Condition` | Includes `Ready` |

## PostgreSQL Schema (`migrations/0001_create_expenses.sql`)

- **`expense_items`**: PK `(workspace, id)`, `report_uid`, `report_name`, `merchant`, `category`, `amount_cents CHECK (amount_cents > 0)`, `currency`, `incurred_on`, `receipt_ref`, `memo`, `reimbursable`, `policy_violation`, `created_at`. Index `(workspace, report_uid, incurred_on DESC)`.
- **`expense_audit_log`**: PK `(workspace, id)`, `report_uid`, `report_name`, `actor`, `action`, `detail`, `amount_cents`, `created_at`. Index `(workspace, report_uid, created_at DESC)`.

## Lifecycle State Machine

- `draft` -> `submitted` (requires >= 1 line item; auto-approves to `approved` when `totalCents <= autoApproveUnderCents` and `policyViolationCount == 0`)
- `submitted` -> `approved` | `rejected` (rejection requires non-empty `reason`)
- `approved` -> `reimbursed`
- `rejected` -> `draft` | `submitted`

## Verbs (POST-only, `{"input": ...}` envelope, `call.Allowed`)

- `expensereports/add-item`
- `expensereports/delete-item`
- `expensereports/submit`
- `expensereports/approve`
- `expensereports/reject`
- `expensereports/reimburse`

## Read Endpoints (GET-only, `call.Allowed`)

- `/overview` — workspace KPIs, monthly spend by category, policy budget utilization bars, recent reports
- `/items` — line items filterable by `reportUID`, `category`, `violationsOnly`, `limit`
- `/summary` — department & category spend breakdown + audit trail (`?format=csv` returns RFC-4180 CSV)
- `/export` — dedicated RFC-4180 CSV ledger export (optional `reportUID`)

## MCP Tools (`call.Allowed`)

- `list_expense_reports`
- `get_expense_report`
- `create_expense_report`
- `add_expense_item`
- `submit_expense_report`
- `review_expense_report` (`approve` | `reject` | `reimburse`)
- `get_spend_summary`

## Controllers

- `ExpenseReportReconciler`: finalizer `expenses.samples.railgrid.ai/ledger`, deletes owned rows on report deletion, re-evaluates policy violations, writes integer-cents totals and `Ready` condition.
- `ExpensePolicyReconciler`: watches `ExpensePolicy` and `ExpenseReport` to aggregate `reportCount`, `pendingCount`, `approvedSpendCents`, `budgetUtilizationPct`, and `Ready`.

## Security & Isolation

- Integer-cents arithmetic throughout Go and PostgreSQL (never floating point for money totals).
- Every SQL statement runs through `db.Workspace(cluster)` binding `$1` to the logical cluster.
- Forced PostgreSQL RLS policies enforce read and `WITH CHECK` write isolation for non-superuser database roles.
- Every verb, read endpoint, and MCP tool checks caller authorization via `call.Allowed`.
