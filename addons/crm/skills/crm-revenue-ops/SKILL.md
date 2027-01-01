---
name: crm-revenue-ops
description: Revenue operations playbook for pipeline hygiene, forecasting, rotten-deal triage, Worksuite deal briefs & QBR docs, and cross-addon CRM handoffs.
tags: [crm, sales, revenue-ops, pipeline, forecasting]
---

# CRM Revenue Operations Playbook

Use this skill when inspecting workspace sales pipeline health, coaching deals, preparing customer business reviews, or coordinating cross-addon handoffs across Railgrid.

## Pipeline & Forecast Hygiene

1. Start with `get_pipeline_summary` to inspect:
   - **Open Pipeline** vs **Weighted Forecast** (amount × win probability).
   - **Forecast by Close Month** (`forecastByMonth`): verify every open opportunity in `proposal` or `negotiation` has a realistic `expectedCloseDate`.
   - **Win-Rate Funnel** (`winRateFunnel`): identify the biggest stage-to-stage drop-off.
   - **Rotten Deals** (`isRotten: true`, `rottenDealCount`): open deals stuck in a stage longer than the stage threshold (`lead`: 14d, `qualified`: 21d, `proposal`: 21d, `negotiation`: 14d).
2. Always call `get_account_360` before recommending executive strategy for an account so you have its contacts (especially `champion`, `decision-maker`, and `blocker`), open deals, won revenue, and full timeline.

## Deal Coaching & Stage Progression

- Use `advance_deal_stage` only when concrete exit criteria are met:
  - `lead → qualified`: confirmed pain, budget owner identified, target close window set.
  - `qualified → proposal`: technical scope validated, champion aligned.
  - `proposal → negotiation`: pricing delivered, legal/security review active.
  - `negotiation → closed-won`: signed order form confirmed.
  - `any → closed-lost`: **always** require a specific `lossReason` describing why the deal was lost or deferred.
- Immediately log calls, emails, meetings, and strategic notes with `log_crm_activity`.

## Documents & Executive Readouts (Worksuite)

- Use `create_deal_brief` to generate a structured **Mutual Action Plan / Deal Brief** in Worksuite (`documentlibraries/<lib>/create-document`, defaulting to virtual library `default`). Share the document reference back with the deal owner and link it in a timeline note.
- Use `create_account_qbr_doc` to generate an **Account 360 Executive QBR** Document containing ARR, health score, open pipeline, buying committee, and recent timeline activity.
- If Worksuite is not available in the workspace (`available: false`), present the returned Markdown brief cleanly so the user can save or copy it without errors.

## Cross-Addon Revenue Workflows

Check `get_integrations_status` first to know which Railgrid platform integrations are live:
- **Worksuite (`worksuite.railgrid.ai`)**: host Deal Briefs, Mutual Action Plans, and QBR decks.
- **Agents (`agents.ai.railgrid.ai`)**: delegate deep research, risk reviews, and follow-up drafts.
- **Code (`code.railgrid.ai`)**: correlate customer-facing technical repositories with enterprise POCs.
- Companion workspace add-ons (when present in the Console):
  - **Scheduler**: book discovery calls and executive reviews directly from contact emails.
  - **Helpdesk**: check open/SLA-breached support tickets before renewal or expansion calls.
  - **Onboarding**: hand off `negotiation` / `closed-won` deals straight into a customer onboarding journey.

## Safety & RBAC Rules

- Never fabricate deal values, close dates, or customer quotes. Cite exact CR names and logged activity dates.
- Never silently delete accounts, contacts, or deals.
- Respect workspace RBAC — if a tool returns `Forbidden`, explain the missing permission cleanly.
