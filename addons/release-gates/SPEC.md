# `addon-release-gates` Specification

## Overview
- **Template:** `addon` (KRM objects only, no relational database)
- **Add-on name:** `release-gates`
- **Go module:** `github.com/railgrid/addon-samples/addons/release-gates`
- **API group/version:** `releases.samples.railgrid.ai/v1alpha1`

## Cluster-Scoped Kinds

### `FreezeWindow` (`freezewindows`)
- **`spec`**
  - `displayName` (`string`, optional): human-readable label
  - `environments` (`[]string`, required, min 1): target environments
  - `services` (`[]string`, optional): target services (empty = all services)
  - `startsAt` (`metav1.Time`, required): inclusive start timestamp
  - `endsAt` (`metav1.Time`, required): exclusive end timestamp
  - `reason` (`string`, optional): freeze rationale
  - `owner` (`string`, optional): responsible team or person
- **`status`**
  - `active` (`bool`): `true` while `startsAt <= now < endsAt`
  - `phase` (`Scheduled` | `Active` | `Ended`)
  - `observedGeneration` (`int64`)
  - `conditions` (`Ready`)

### `DeployOverride` (`deployoverrides`)
- **`spec`**
  - `freezeRef` (`string`, required): target `FreezeWindow` name
  - `environment` (`string`, required): target environment
  - `service` (`string`, optional): target service (empty = all services)
  - `requester` (`string`, optional): requesting identity
  - `justification` (`string`, required): urgency and rollback rationale
  - `durationMinutes` (`int`, default `60`, min `1`, max `240`): override TTL
- **`status`**
  - `phase` (`Pending` | `Approved` | `Expired` | `Denied` | `Revoked`)
  - `approvedBy` (`string`)
  - `approvedAt` (`*metav1.Time`)
  - `expiresAt` (`*metav1.Time`)
  - `decisionNote` (`string`)
  - `observedGeneration` (`int64`)
  - `conditions` (`Ready`)

## Evaluation Logic (`gates/`)
Pure function `Evaluate(now, env, service, freezes, overrides)` returning:
```json
{
  "allowed": false,
  "blockedByFreeze": "holiday-freeze",
  "overriddenBy": "",
  "reason": "..."
}
```
An active freeze matching `env` (and `service` if `spec.services` is non-empty) blocks deployment unless an `Approved`, unexpired (`now < expiresAt`) `DeployOverride` matches that freeze, environment, and service. Freezes and overrides are sorted by name for deterministic results.

## Reconcilers (`controllers/`)
- **Watch-driven only** (no goroutine loops or tickers).
- **`FreezeWindowReconciler`**: validates `endsAt > startsAt`, computes `Scheduled`/`Active`/`Ended` and `active`, writes status only on change, and returns exact `RequeueAfter` until `startsAt` (when `Scheduled`) or `endsAt` (when `Active`).
- **`DeployOverrideReconciler`**: watches `FreezeWindow` objects to re-reconcile referencing overrides; validates `freezeRef` exists and `durationMinutes <= 240`; initializes empty phase to `Pending`; transitions `Approved` overrides to `Expired` once `now >= expiresAt` using exact `RequeueAfter(expiresAt - now)`.

## Verbs (`main.go`)
- `POST /apis/releases.samples.railgrid.ai/v1alpha1/freezewindows/{name}/check-allowed` (`ReadOnly: true`) — body `{"input": {"environment": "...", "service": "..."}}`
- `POST /apis/releases.samples.railgrid.ai/v1alpha1/deployoverrides/{name}/approve` — `Pending` -> `Approved`, sets `approvedBy`, `approvedAt`, `expiresAt`, optional `note`
- `POST /apis/releases.samples.railgrid.ai/v1alpha1/deployoverrides/{name}/deny` — `Pending` -> `Denied`, requires `note`
- `POST /apis/releases.samples.railgrid.ai/v1alpha1/deployoverrides/{name}/revoke` — `Approved` -> `Revoked`, optional `note`

## MCP Tools (`tools.go`)
Every tool verifies caller permissions with `call.Allowed(...)` before acting:
- `check_deploy_allowed(environment, service?)`
- `request_deploy_override(name, freezeRef, environment, service?, justification, durationMinutes?)` (always creates `Pending`, never self-approves)
- `list_active_freezes(environment?, service?)`

## Console Pages (`portal/`)
1. **Release Gates** (`gates`, default): live deploy-status banner, KPI summary, active/scheduled freeze windows table, interactive **Check Deploy Gate** tester, inline create freeze form, and **Ask the assistant**.
2. **Overrides** (`overrides`): `Pending` / `Active` / `History` tabs, inline **Approve** / **Deny** / **Revoke** actions with decision note drawer, and create override form using `<FormSelect>` for freeze windows.
3. Resource detail routes: `freezewindows/{name}` and `overrides/{name}`.
