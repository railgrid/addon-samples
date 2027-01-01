# `addon-oncall` Specification

## Overview

- **Template:** `addon-backend` (KRM objects + workspace-scoped Postgres + background reconciler + backend HTTP endpoints)
- **Add-on name:** `oncall`
- **API group/version:** `oncall.samples.railgrid.ai/v1alpha1`
- **Cross-add-on dependency:** `edges.UseKubernetesClusters()` (optional affected-edge enrichment)
- **Core claim:** `secrets` (`get`, `list`, `watch`), scoped with `MatchLabels: {"railgrid.ai/owner": "oncall"}`

## Custom Resources (cluster-scoped)

### `OnCallConnection` (`oncallconnections`)

- **Spec:**
  - `displayName` (`string`, optional)
  - `provider` (`mock` | `pagerduty` | `grafana-oncall`, default `mock`)
  - `secretRef` (`string`, optional when `provider=mock`; references `default/<secretRef>` labeled `railgrid.ai/owner=oncall` with key `token` or `apiKey`)
  - `serviceIDs` (`[]string`, optional)
  - `pollIntervalMinutes` (`int32`, default `5`, min `1`, max `1440`)
- **Status:**
  - `incidentCount` (`int32`)
  - `lastSyncedAt` (`*metav1.Time`)
  - `lastError` (`string`, never contains secrets)
  - `observedGeneration` (`int64`)
  - `conditions` (`Validated`, `Ready`)

### `Incident` (`incidents`)

- **Spec:**
  - `connectionRef` (`string`, required)
  - `externalID` (`string`, optional)
  - `title` (`string`, required)
  - `service` (`string`, optional)
  - `severity` (`sev1` | `sev2` | `sev3` | `sev4`, required)
  - `summary` (`string`, optional)
  - `affectedEdge` (`string`, optional; references `edges.railgrid.ai` `KubernetesCluster`)
- **Status:**
  - `phase` (`Triggered` | `Acknowledged` | `Resolved`)
  - `acknowledgedBy` (`string`), `acknowledgedAt` (`*metav1.Time`)
  - `resolvedBy` (`string`), `resolvedAt` (`*metav1.Time`)
  - `postmortemDraft` (`string`)
  - `lastError` (`string`)
  - `observedGeneration` (`int64`)
  - `conditions` (`Ready`)

## Database Schema (`migrations/0001_create_incident_timeline.sql`)

```sql
CREATE TABLE incident_timeline (
    workspace text NOT NULL,
    incident_uid text NOT NULL,
    id text NOT NULL,
    event_type text NOT NULL,
    actor text NOT NULL,
    message text NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX incident_timeline_by_incident
    ON incident_timeline (workspace, incident_uid, created_at);
```

All queries go through `db.Workspace(...)`. The `Incident` finalizer (`oncall.samples.railgrid.ai/timeline`) deletes all timeline rows for an incident's UID before releasing deletion.

## Providers (`providers/`)

- `mock`: deterministic sample incidents across `sev1`–`sev4` with optional `serviceIDs` filtering.
- `pagerduty`: PagerDuty REST API v2 client (`Authorization: Token token=...`, injectable `baseURL`).
- `grafana-oncall`: Grafana OnCall API token validation and alert-group client (injectable `baseURL`).

## Reconcilers (`controllers/`)

- `OnCallConnectionReconciler`: validates credentials, polls active incident count, updates status when changed, and paces sync via `RequeueAfter(pollIntervalMinutes)`.
- `IncidentReconciler`: manages finalizer cleanup, ensures deterministic `created` timeline entry, initializes `status.phase=Triggered`, performs non-fatal affected-edge lookup, and sets `Ready`.

## Verbs on `incidents` (`verbs.go`)

- `POST .../incidents/<name>/ack` (`{"input": {"note": "..."}}`): `Triggered` → `Acknowledged`, records actor/time and appends `acknowledged` timeline row.
- `POST .../incidents/<name>/escalate` (`{"input": {"target": "...", "note": "..."}}`): validates target and appends `escalated` timeline row.
- `POST .../incidents/<name>/resolve` (`{"input": {"note": "...", "postmortemDraft": "..."}}`): → `Resolved`, records actor/time/draft and appends `resolved` timeline row.
- `POST .../incidents/<name>/add-note` (`{"input": {"message": "..."}}`): appends `note` timeline row.

## Backend Endpoints (`backend.go`)

- `GET .../timeline?incident=<uid>&limit=50`
- `GET .../summary` (workspace counts by phase and severity computed from live `Incident` objects in kcp)

## MCP Tools (`tools.go`)

All tools enforce `call.Allowed(...)` before acting:

- `list_open_incidents`
- `get_incident_timeline`
- `add_incident_note`
- `ack_incident`
- `draft_postmortem`

## Console UI (`portal/`)

- **Incidents** (default): KPI summary cards, phase filter tabs, severity filter (`<FormSelect>`), inline **Ack / Escalate / Resolve** actions, detail view with timeline, note composer, postmortem draft, and **Ask the assistant**.
- **Connections**: manage `OnCallConnection` objects with **Create Demo Mock Connection** and **Seed Demo Incidents** quick actions.
