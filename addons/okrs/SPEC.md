# addon-okrs — Technical Specification

**API Group:** `okrs.samples.railgrid.ai/v1alpha1`
**Add-on Name:** `okrs`
**Scope:** Cluster-scoped CRDs + workspace-scoped PostgreSQL with forced row-level security (`railgrid.workspace`).

## Custom Resource Definitions

### `Cycle` (`cycles`, shortName `cyc`)
Time-boxed planning period (e.g., `Q1 2027`).
- **Spec:** `displayName`, `startsAt` (`YYYY-MM-DD`), `endsAt` (`YYYY-MM-DD`), `state` (`planning` | `active` | `closed`), `description`.
- **Status:** `objectiveCount`, `keyResultCount`, `avgProgressPct`, `atRiskCount`, `observedGeneration`, `conditions`.

### `Objective` (`objectives`, shortName `obj`)
Qualitative strategic goal aligned to a cycle and optional parent objective.
- **Spec:** `title`, `description`, `cycleRef`, `parentObjectiveRef`, `owner`, `team`, `level` (`company` | `department` | `team`), `state` (`on_track` | `at_risk` | `behind` | `completed` | `cancelled`).
- **Status:** `keyResultCount`, `progressPct`, `confidence`, `lastCheckinAt`, `observedGeneration`, `conditions`.

### `KeyResult` (`keyresults`, shortName `kr`)
Quantitative outcome attached to an Objective using exact integer (`int64`) math (supporting both increasing targets and decreasing targets like latency).
- **Spec:** `title`, `objectiveRef`, `cycleRef`, `owner`, `metricType` (`number` | `percent` | `currency_cents` | `boolean`), `startValue`, `targetValue`, `currentValue`, `weight`, `confidence` (`high` | `medium` | `low`), `notes`.
- **Status:** `progressPct`, `status` (`on_track` | `at_risk` | `behind` | `completed`), `checkinCount`, `lastCheckinAt`, `observedGeneration`, `conditions`.

## PostgreSQL Schema (`migrations/0001_create_okrs.sql`)

### `okr_checkins`
Immutable check-in history scoped per workspace with automatic `railgrid_workspace` RLS (`FORCE ROW LEVEL SECURITY`, `USING` and `WITH CHECK` on `current_setting('railgrid.workspace', true)`).
- Primary key: `(workspace, id)`
- Columns: `kr_uid`, `kr_name`, `objective_uid`, `objective_name`, `author`, `previous_value`, `new_value`, `progress_pct` (`CHECK 0..100`), `confidence` (`CHECK high|medium|low`), `note`, `created_at`.
- Indexes: `(workspace, kr_uid, created_at DESC)`, `(workspace, objective_uid, created_at DESC)`, `(workspace, created_at DESC)`.

## Verbs (POST-only, `{"input": ...}` envelope, `call.Allowed`)
- `keyresults/<name>/checkin` — updates `currentValue` + `confidence`, records immutable `okr_checkins` row, recomputes KR and parent Objective rollups immediately.
- `objectives/<name>/update-status` — sets `spec.state`.
- `cycles/<name>/close-cycle` — transitions cycle to `closed` and snapshots final summary metrics.

## Backend Endpoints (GET-only, `call.Allowed`)
- `/overview` — active cycle KPIs, team breakdown, and cycle briefs.
- `/alignment?cycle=<name>` — cycle-safe Company → Department → Team alignment tree with nested KRs.
- `/checkins?kr=<name>&objective=<name>&limit=50` — immutable check-in timeline.

## MCP Tools (`call.Allowed`)
`list_cycles`, `list_objectives`, `create_objective`, `create_key_result`, `record_okr_checkin`, `get_alignment_tree`, `get_at_risk_okrs`.

## Console UI (`portal/`)
- Package: `railgrid-addon-okrs-portal`, element: `railgrid-addon-okrs`, CSS scope: `.ok-app`.
- Routes: `alignment` (default), `objectives/<name>`, `cycles`.
- Uses Railgrid Violet Circuit light-default tokens, Lucide icons, `<FormSelect>`, `<ModalDialog>`, and `ctx.fetch` exclusively.
