# addon-analytics Specification

## Overview

`addon-analytics` is a Railgrid reference add-on built from the `addon-backend` template.

- **Add-on name:** `analytics`
- **Go module:** `github.com/railgrid/addon-samples/addons/analytics`
- **API group:** `analytics.samples.railgrid.ai/v1alpha1`
- **Claims:** core `secrets` (`get`) narrowed with `MatchLabels: {"railgrid.ai/owner": "analytics"}`

## Kinds (Cluster-scoped)

### `AnalyticsSource` (`analyticssources`)
- **Spec:** `displayName`, `provider` (`mock` | `posthog` | `mixpanel`, default `mock`), `projectId`, `baseUrl`, `secretRef`, `pollIntervalMinutes` (default `30`, min `5`).
- **Status:** `trackedEvents`, `lastSyncedAt`, `lastError`, `observedGeneration`, `conditions` (`Validated`, `Ready`).

### `SavedInsight` (`savedinsights`)
- **Spec:** `sourceRef`, `displayName`, `insightType` (`trend` | `funnel` | `retention`), `events` (`[]string`), `rangeDays` (default `14`), `breakdownBy`, `featureFlagKey`.
- **Status:** `lastComputedAt`, `headlineValue`, `deltaPercent`, `lastError`, `observedGeneration`, `conditions` (`Ready`).

## Database (`migrations/0001_create_insight_snapshots.sql`)

Workspace-scoped table accessed exclusively via `db.Workspace(...)`:

- `insight_snapshots(workspace, insight_uid, id, insight_name, insight_type, headline_value, delta_percent, payload_json, captured_at)`
- Primary key: `(workspace, id)`
- Index: `(workspace, insight_uid, captured_at DESC)`
- Deleted automatically on `SavedInsight` deletion via the `analytics.samples.railgrid.ai/snapshots` finalizer.

## Providers (`providers/`)

- **`mock`:** Deterministic SaaS trends, funnels, retention cohorts, and feature-flag variant conversion lifts.
- **`posthog`:** Real PostHog Query & Event Definitions REST API client (injectable `baseUrl`, token from `default/<secretRef>`).
- **`mixpanel`:** Real Mixpanel Query & Event Names REST API client (injectable `baseUrl`, token from `default/<secretRef>`).

API tokens are never logged or included in error responses.

## Verbs

- `POST analyticssources/<name>/run-query` (`ReadOnly: true`) — `{insightType, events, rangeDays?, breakdownBy?, featureFlagKey?}`.
- `POST savedinsights/<name>/refresh` — recomputes and persists a new snapshot row, updating `SavedInsight.status`.

## Backend Endpoints

- `GET /snapshots?insight=<uid>&limit=30` — lists snapshots newest-first (authorized with `call.Allowed` on `savedinsights` `list`).
- `GET /summary` — returns the latest snapshot per `SavedInsight` in the workspace.

## MCP Tools

All tools enforce `call.Allowed(...)` before acting:

- `run_analytics_query`
- `list_insights_summary`
- `refresh_insight`

## Console UI (`portal/`)

- **Insights** (default): KPI snapshot cards with delta badges, interactive Query Builder for trends/funnels/retention, 1-click **Add Demo Source & Insights**, **Ask the assistant**.
- **Sources**: manage `AnalyticsSource`s and `SavedInsight`s, plus detail views with snapshot history and refresh.
