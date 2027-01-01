# `addon-observability` Specification

- **Module:** `github.com/railgrid/addon-samples/addons/observability`
- **Add-on name:** `observability`
- **API group/version:** `observability.samples.railgrid.ai/v1alpha1`
- **Template:** `addon-backend` (cluster-scoped kinds + reconcilers + Postgres + backend endpoints + verbs + MCP tools + Console pages)

## Kinds (Cluster-scoped)

### `TelemetrySource` (`telemetrysources`)
- `spec`: `displayName`, `provider` (`mock` | `datadog` | `prometheus`, default `mock`), `baseURL`, `secretRef` (namespace `default`, label `railgrid.ai/owner=observability`), `pollIntervalMinutes` (default `5`, min `1`, max `1440`).
- `status`: `monitorCount`, `firingCount`, `lastSyncedAt`, `lastError` (redacted), `observedGeneration`, `conditions` (`Validated`, `Ready`).
- Reconciler: holds finalizer `observability.samples.railgrid.ai/monitors` to delete derived Postgres rows on object deletion; polls provider monitors into `telemetry_monitors` via `RequeueAfter(pollIntervalMinutes)`.

### `SilenceRequest` (`silencerequests`)
- `spec`: `sourceRef`, `monitorID`, `monitorName`, `durationMinutes` (default `30`, min `1`, max `480`), `reason`, `requester`.
- `status`: `phase` (`PendingApproval` | `Active` | `Expired` | `Rejected` | `Revoked`), `externalSilenceID`, `approvedBy`, `approvedAt`, `expiresAt`, `decisionNote`, `observedGeneration`, `conditions` (`Ready`).
- Reconciler: initializes empty phase to `PendingApproval`; transitions `Active` silences to `Expired` via TTL `RequeueAfter`.

## Database (`migrations/0001_create_telemetry_monitors.sql`)
- `telemetry_monitors` keyed by `(workspace, id)` with index `(workspace, source_uid)` and `(workspace, state, updated_at DESC)`.
- All SQL executes through `db.Workspace(...)` (`$1` = logical cluster).

## Verbs
- `telemetrysources/query` (`POST`, `ReadOnly: true`): `{kind: "metrics"|"logs", query, rangeMinutes?}`
- `silencerequests/approve` (`POST`): `{note?}` — `PendingApproval` -> `Active`
- `silencerequests/reject` (`POST`): `{note}` — `PendingApproval` -> `Rejected`
- `silencerequests/revoke` (`POST`): `{note?}` — `Active` -> `Revoked`

## Backend Endpoints
- `GET /monitors?state=&service=&q=&limit=`
- `GET /overview` (counts by state + active silence count + firing highlights)

## MCP Tools (Human-in-the-loop)
- `query_telemetry`
- `list_firing_monitors`
- `draft_silence_request` (creates `PendingApproval`; `approve` is intentionally NOT exposed to agents)

Every endpoint and MCP tool enforces `call.Allowed(...)`.

## Console UI (`portal/`)
1. **Observability** (default): KPI summary tiles, state filter tabs, search/service filters, firing alerts table with Draft Silence action, interactive Query Explorer (`FormSelect` + verb invocation), and Ask the assistant.
2. **Silences & Sources**: Pending/Active/History silence approval queue (Approve/Reject/Revoke), 1-click **Add Demo Telemetry Source** button, and TelemetrySource create/detail views.

## Security
- Core `secrets` claim is strictly scoped with `MatchLabels: {"railgrid.ai/owner": "observability"}`.
- Credentials are never logged, persisted to status, or returned in responses; provider errors pass through `providers.RedactSecrets`.
