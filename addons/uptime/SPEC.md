# Uptime Add-on Specification (`addon-uptime`)

Standalone SaaS-killer replacement for Pingdom, Better Stack, and Checkly built on the Railgrid add-on SDK (`github.com/railgrid/railgrid v0.4.35`) with **zero external SaaS keys**.

- **Add-on Name:** `uptime`
- **Go Module:** `github.com/railgrid/addon-samples/addons/uptime`
- **API Group:** `uptime.samples.railgrid.ai/v1alpha1`

## Custom Resource Definitions (Cluster-Scoped)

All kinds use `+kubebuilder:resource:scope=Cluster` and `+kubebuilder:subresource:status`.

### `UptimeMonitor` (`uptimemonitors`, shortName `umon`)
- **Spec:**
  - `displayName` (`string`, 1..120)
  - `checkType` (`http | tcp | dns | ssl | heartbeat`)
  - `target` (`string`, 1..512)
  - `method` (`string`, optional, default `GET`)
  - `expectedStatus` (`int`, optional, default `200` for `http`)
  - `timeoutSeconds` (`int`, 1..120, optional, default `10`)
  - `intervalSeconds` (`int`, 10..86400, optional, default `60`)
  - `region` (`string`, optional)
  - `paused` (`bool`, optional)
  - `alertPolicyRef` (`string`, optional)
  - `tags` (`[]string`, optional, max 20)
- **Status:**
  - `state` (`up | degraded | down | paused | unknown`)
  - `uptime24h` (`string`, e.g. `"99.95%"`)
  - `uptime30d` (`string`, e.g. `"99.98%"`)
  - `p50LatencyMs` (`int`)
  - `p95LatencyMs` (`int`)
  - `lastStatusCode` (`int`)
  - `lastCheckedAt` (`*metav1.Time`)
  - `consecutiveFailures` (`int`)
  - `sslDaysRemaining` (`*int`)
  - `acknowledged` (`bool`)
  - `observedGeneration` (`int64`)
  - `conditions` (`[]metav1.Condition`)
- **Finalizer:** `uptime.samples.railgrid.ai/checks` removes all `uptime_checks` rows for `monitor_uid` before deletion completes.

### `AlertPolicy` (`alertpolicies`, shortName `upol`)
- **Spec:**
  - `displayName` (`string`, 1..120)
  - `failureThreshold` (`int`, 1..20, default `2`)
  - `recoveryThreshold` (`int`, 1..20, default `1`)
  - `latencyBudgetMs` (`int`, 0..120000, optional)
  - `severity` (`warning | critical`)
  - `escalationNote` (`string`, optional)
- **Status:**
  - `monitorCount` (`int`)
  - `firingCount` (`int`)
  - `observedGeneration` (`int64`)
  - `conditions` (`[]metav1.Condition`)

### `MaintenanceWindow` (`maintenancewindows`, shortName `umw`)
- **Spec:**
  - `displayName` (`string`, 1..120)
  - `description` (`string`, optional)
  - `monitorRefs` (`[]string`, optional; empty means all workspace monitors)
  - `startsAt` (`metav1.Time`)
  - `endsAt` (`metav1.Time`)
  - `status` (`scheduled | active | completed | cancelled`)
- **Status:**
  - `observedGeneration` (`int64`)
  - `conditions` (`[]metav1.Condition`)

## Database Schema (`migrations/0001_create_uptime_checks.sql`)

Single workspace-scoped table `uptime_checks`:
- `workspace text NOT NULL`
- `id text NOT NULL`
- `monitor_uid text NOT NULL`
- `monitor_name text NOT NULL`
- `region text NOT NULL DEFAULT 'global'`
- `status text NOT NULL CHECK (status IN ('up', 'degraded', 'down'))`
- `status_code int NOT NULL DEFAULT 0`
- `latency_ms int NOT NULL CHECK (latency_ms >= 0)`
- `ssl_days_remaining int`
- `error_message text NOT NULL DEFAULT ''`
- `checked_at timestamptz NOT NULL`
- `PRIMARY KEY (workspace, id)`
- Indexes: `(workspace, monitor_uid, checked_at DESC)` and `(workspace, checked_at DESC)`

Every query executes through `database.Workspace` with `$1` bound to the workspace cluster ID. Postgres Row-Level Security (`FORCE ROW LEVEL SECURITY`) is automatically enforced by `sdk/database` on non-superuser roles.

## State Derivation Rules

1. If `spec.paused` is `true`, state is `paused`.
2. If no checks have been recorded, state is `unknown`.
3. During an active `MaintenanceWindow` covering the monitor (explicitly listed in `monitorRefs` or empty `monitorRefs`), alerting is suppressed (`consecutiveFailures` does not trigger `down` escalation while active maintenance covers the check window, and `firingCount` excludes monitors under active maintenance).
4. Otherwise:
   - `consecutiveFailures >= failureThreshold` (default `2`) → `down`.
   - Latest check is `degraded`, or `p95LatencyMs > latencyBudgetMs` (when budget > 0), or `consecutiveFailures > 0` below `failureThreshold` → `degraded`.
   - Otherwise → `up`.
5. `recoveryThreshold` requires that many consecutive `up` checks before clearing an incident state when coming back from `down`.
6. Recording a new `down` check resets `acknowledged` to `false`.

## Verbs (POST, `{"input": ...}` envelope, `call.Allowed` enforced)

- `uptimemonitors/{name}/record-check`
- `uptimemonitors/{name}/pause`
- `uptimemonitors/{name}/resume`
- `uptimemonitors/{name}/acknowledge`
- `maintenancewindows/{name}/transition`

## Backend Endpoints (GET, `call.Allowed` enforced)

- `GET /overview` — Global KPIs (`avgUptime30d`, `monitorsTotal`, `monitorsUp`, `monitorsDegraded`, `monitorsDown`, `monitorsPaused`, `monitorsUnknown`, `avgP95LatencyMs`, `firingAlerts`) and monitor summaries with their last 30 check-bar statuses.
- `GET /checks?monitorUID=&monitor=&limit=100` — Check-run history (max limit 500).
- `GET /sla?days=30` — Per-monitor and workspace-wide SLA availability and latency percentiles over `days` (1..365).

## MCP Tools (`call.Allowed` enforced)

- `get_uptime_overview`
- `list_monitors`
- `create_monitor`
- `record_check_result`
- `get_monitor_checks`
- `pause_monitor`
- `get_sla_report`

## Controllers (Watch-Driven, Multicluster, No Polling Loops)

- `UptimeMonitorReconciler`: manages `uptime.samples.railgrid.ai/checks` finalizer, recomputes metrics/state from `uptime_checks` + referencing `AlertPolicy` + active `MaintenanceWindow`s, writes `status`.
- `AlertPolicyReconciler`: counts referencing `UptimeMonitor`s and firing alerts, writes `status`.
- `MaintenanceWindowReconciler`: validates window time range and updates status; triggers watch-mapped re-reconciliation of affected `UptimeMonitor`s and `AlertPolicy`s while preserving `clusterName`.

## Console Micro-Frontend (`portal/`)

Built with Vue 3 + Vite (IIFE `main.js`, global `RailgridAddonUptime`) using Railgrid's Violet Circuit light-default design tokens and `@portal/portalkit` components:
- `monitors` (`MonitorListView.vue`) — KPI summary cards, filter bar, live monitor table with 30-check availability strip, p95 latency, SSL expiry badge, quick Pause/Resume, New Monitor modal, and idempotent 1-click **Seed Demo Workspace**.
- `monitors/{name}` (`MonitorDetailView.vue`) — p50/p95/24h/30d KPI cards, latency bar SVG chart, check-run history table, **Record Synthetic Check** modal, Pause/Resume/Acknowledge controls, and Delete action.
- `policies` (`PoliciesAndMaintenanceView.vue`) — Manage `AlertPolicy`s and `MaintenanceWindow`s with transition controls (`scheduled → active → completed | cancelled`).
