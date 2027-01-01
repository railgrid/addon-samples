---
name: vendor-risk-ops
description: Manage SaaS vendor spend, renewal alerts, SOC 2/DPA compliance reviews, deterministic risk scoring, and Worksuite Risk Memos.
tags: [vendors, security, tprm, spend]
---

# Vendor Risk & SaaS Spend Operations

Use this skill when inspecting SaaS vendor spend, evaluating third-party risk posture, conducting security reviews, tracking renewals, or publishing executive Risk Memos to Worksuite.

## Core Concepts
- **`Vendor`** (`vendors.samples.railgrid.ai/v1alpha1`): Stores category, department, lifecycle status, inherent risk tier, data classification, exact integer `annualSpendCents`, renewal dates, auto-renew flag, SOC 2 expiry, DPA status/expiry, SSO enforcement, and subprocessor flag.
- **`SecurityReview`** (`vendors.samples.railgrid.ai/v1alpha1`): Onboarding, annual, incident, or renewal review seeded with 8 default SOC 2 / DPA / SSO / DR controls in PostgreSQL (`vendor_assessments`, forced workspace RLS).
- **Deterministic Risk Score (0–100):** Additive integer scoring across data classification, subprocessor role, SOC 2 / DPA validity, SSO enforcement, and unresolved failed findings (clamped to `100`).
- **Exact Integer Math:** Spend rollups use `int64` USD cents; compliance rates use basis points (`passed * 10000 / (passed + failed)`).

## Recommended Workflows
1. **Executive Spend & Risk Snapshot:** Call `get_spend_summary`, `list_vendors`, and `get_expiring_compliance` (`withinDays: 45` default) to surface top spend categories, auto-renew traps, and expired/expiring SOC 2 or DPA attestations.
2. **Conduct Security Review:** Call `start_security_review` for a vendor, record findings with `record_vendor_assessment`, and verify critical failed controls before finalizing with `complete_security_review`.
3. **Critical Finding Guard:** Approving a review (`status: "approved"`) with open critical findings is blocked unless an explicit `overrideReason` is recorded or `status: "conditional"` is chosen.
4. **Publish Risk Memo to Worksuite:** Call `publish_risk_memo` for a `SecurityReview` to publish a structured executive memo to Worksuite (`documentlibraries/default/create-document`). If the add-on identity lacks Worksuite access, present the returned `previewMarkdown` so the user can publish with their own session, copy, or download `.md`.
5. **Check Workspace Integrations:** Call `get_integrations` to confirm availability of optional platform add-ons (`worksuite`, `code`, `agents`).
