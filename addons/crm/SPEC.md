# SPEC — `addon-crm`

## Overview
`addon-crm` is a **standalone, native Railgrid reference add-on** that replaces HubSpot, Pipedrive, and Attio wholesale inside any Railgrid workspace — with **zero external SaaS API keys** and complete multi-workspace isolation.

- **Add-on name:** `crm`
- **Module:** `github.com/railgrid/addon-samples/addons/crm`
- **API group:** `crm.samples.railgrid.ai/v1alpha1`
- **Template base:** `addon-backend` (`backend-v0.4.35`)

## Architecture
- **kcp (System of Record):** Cluster-scoped CRDs for `Account`, `Contact`, and `Deal` (`crds/`).
- **Postgres (`sdk/database`):** Workspace-scoped `crm_activities` timeline table with `workspace` first in primary key and indexes plus automatic row-level security (RLS) policies.
- **Reconcilers (Watch-driven, zero tickers/loops):**
  - `AccountReconciler`: watches `Account`, `Deal`, `Contact` (mapped by `accountRef`); computes `dealCount`, `openPipelineCents`, `wonRevenueCents`, `contactCount`, `activityCount`, `lastActivityAt`; finalizer cleans up `crm_activities`.
  - `ContactReconciler`: watches `Contact`, `Account`; validates `accountRef` exists and syncs `accountDisplayName`.
  - `DealReconciler`: watches `Deal`, `Account`; validates `accountRef`, tracks `stageEnteredAt` and `daysInStage`, counts activities; finalizer cleans up `crm_activities`.
- **RBAC Enforcement:** Every backend endpoint, verb, and MCP tool enforces `call.Allowed(...)` before reading or mutating workspace resources or database rows.

## Custom Resource Kinds

### `Account` (`accounts`)
- `spec`: `displayName`, `domain`, `industry`, `tier` (`enterprise` | `mid-market` | `smb`), `arrCents`, `owner`, `healthScore` (0..100, default 80), `tags`, `notes`.
- `status`: `dealCount`, `openPipelineCents`, `wonRevenueCents`, `contactCount`, `activityCount`, `lastActivityAt`, `observedGeneration`, `conditions` (`Ready`).

### `Contact` (`contacts`)
- `spec`: `accountRef`, `fullName`, `email`, `title`, `phone`, `role` (`champion` | `decision-maker` | `influencer` | `blocker` | `user`), `notes`.
- `status`: `accountDisplayName`, `observedGeneration`, `conditions` (`Ready`).

### `Deal` (`deals`)
- `spec`: `accountRef`, `primaryContactRef`, `displayName`, `amountCents`, `currency` (default `USD`), `stage` (`lead` | `qualified` | `proposal` | `negotiation` | `closed-won` | `closed-lost`), `probability` (0..100), `expectedCloseDate` (`YYYY-MM-DD`), `owner`, `nextStep`, `lossReason`.
- `status`: `daysInStage`, `stageEnteredAt`, `activityCount`, `lastActivityAt`, `observedGeneration`, `conditions` (`Ready`).

## Database Schema
Table: `crm_activities` (`migrations/0001_create_crm_activities.sql`)
- Columns: `workspace`, `entity_kind` (`Account` | `Deal`), `entity_uid`, `entity_name`, `id`, `activity_type` (`note` | `call` | `email` | `meeting` | `stage_change`), `subject`, `body`, `actor`, `occurred_at`.
- Primary key: `(workspace, id)`.
- Indexes: `(workspace, entity_kind, entity_uid, occurred_at DESC)` and `(workspace, occurred_at DESC)`.
- Ownership: Rows are deleted by the `Account` and `Deal` finalizers (`crm.samples.railgrid.ai/activities`).

## Verbs
- `POST .../deals/{name}/advance-stage` `{stage, note?, lossReason?, probability?}`
- `POST .../deals/{name}/log-activity` `{activityType, subject, body?, occurredAt?}`
- `POST .../accounts/{name}/log-activity` `{activityType, subject, body?, occurredAt?}`

## Backend Endpoints
- `GET .../pipeline` — Deals grouped by stage with counts, total value, weighted forecast, won revenue, and win rate.
- `GET .../activities?entityKind=&entityUID=&type=&includeDeals=&limit=50` — Chronological activity timeline.
- `GET .../search?q=&limit=20` — Unified search across `Account`, `Contact`, `Deal`, and `crm_activities`.

## MCP Tools
- `search_crm`
- `get_pipeline_summary`
- `get_account_360`
- `log_crm_activity`
- `advance_deal_stage`
- `create_deal`

## Console UI (`portal/`)
- **Pipeline** (default): KPI cards, Kanban Board / Table toggle, quick stage advance, search, New Deal modal, and idempotent 1-click **Seed Demo Workspace**.
- **Accounts**: searchable table with tier/health bars, ARR, pipeline, won revenue, New Account modal.
- **Account 360 Detail**: KPIs, linked deals, buying committee contacts with inline add, unified activity timeline composer, Ask the assistant.
- **Deal Detail**: interactive stage progression stepper, Win/Advance/Mark Lost modal (`lossReason` required on lost), deal facts, activity timeline composer, Ask the assistant.
- **Contacts**: searchable contact directory with role badges and inline create.
