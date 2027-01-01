---
name: expense-ops
description: Manage employee expense reports, policy compliance checks, approvals, reimbursements, spend analytics, and Worksuite audit packet publishing.
tags: [expenses, finance, spend, policy]
---

# Expense Operations & Spend Control

Use this skill when auditing employee expense reports, investigating policy violations, reviewing spend-by-category trends, approving or reimbursing reports, or publishing audit packets to Worksuite.

## Workflow & Lifecycle

`ExpenseReport` resources progress through:

1. `draft` — line items can be added or removed (`add-item`, `delete-item`).
2. `submitted` — locked for editing; awaits reviewer approval or rejection. Reports whose total is at or below the linked policy's `autoApproveUnderCents` with zero violations auto-approve on `submit`.
3. `approved` — approved by reviewer or `policy:auto-approve`; ready for payout via `reimburse`.
4. `rejected` — returned with a mandatory `reason`; editable again and can be resubmitted.
5. `reimbursed` — terminal settled payout state.

All monetary values use exact integer minor units (`amountCents`, `totalCents`, `reimbursableCents`). Never round or convert with floating-point approximations when auditing totals.

## Policy Compliance Checks

Each line item is evaluated against its report's `ExpensePolicy`:
- **Allowed categories:** flags categories outside `spec.categories` when configured.
- **Per-item cap:** flags items strictly greater than `spec.maxItemAmountCents`.
- **Receipt requirement:** flags items strictly greater than `spec.receiptRequiredOverCents` with an empty `receiptRef`.

Use `get_compliance_report` to review workspace-wide spend by category, compliance percentage, missing receipt count, over-limit count, and budget utilization bars.

## Audit Packets & Cross-App Context

- Call `publish_audit_packet` to generate a Markdown audit packet for an `ExpenseReport` (metadata, policy compliance summary, itemized ledger, and immutable audit timeline) and publish it to Worksuite `documentlibraries/default/create-document`. If Worksuite is unavailable or denied, return the `previewMarkdown` cleanly so the user can publish with their session or download `.md`.
- Cross-check companion `approvals` (`approvals.samples.railgrid.ai`) for governance sign-offs and `vendors` (`vendors.samples.railgrid.ai`) for merchant risk tier and SOC 2 / DPA / SSO posture before approving high-value software or vendor spend.

## Available MCP Tools

- `list_expense_reports` — filter by `state` or `department`.
- `get_expense_report` — fetch report CR, line items, and audit trail.
- `create_expense_report` — create a draft `ExpenseReport`.
- `add_expense_item` — add an integer-cents line item and evaluate policy rules.
- `submit_expense_report` — submit for approval (with policy auto-approve check).
- `review_expense_report` — `approve`, `reject`, or `reimburse`.
- `get_spend_summary` — department and category spend rollups with audit trail.
- `get_compliance_report` — spend-by-category shares, compliance rate, violation breakdown, and policy budgets.
- `get_integrations` — check optional `worksuite` and `agents` integration status.
- `publish_audit_packet` — build and publish an audit packet Document to Worksuite.
