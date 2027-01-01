# Status Page Add-on Specification (`addon-statuspage`)

A standalone, zero-external-SaaS replacement for Atlassian Statuspage and Instatus built on the Railgrid Add-on SDK.

## Identity

- **Add-on name:** `statuspage`
- **API group:** `statuspage.samples.railgrid.ai/v1alpha1`
- **Go module:** `github.com/railgrid/addon-samples/addons/statuspage`
- **External dependencies / API keys:** None (self-contained in kcp + Railgrid-managed Postgres)

## Custom Resource Definitions (Cluster-scoped)

All CRDs are cluster-scoped (`+kubebuilder:resource:scope=Cluster`) and declare explicit `+kubebuilder:resource:path=<plural>`.

### `ServiceComponent` (`servicecomponents`)
- **Spec:**
  - `displayName` (`string`, required)
  - `group` (`string`, default `"Core Services"`)
  - `description` (`string`, optional)
  - `status` (`operational | degraded | partial_outage | major_outage | maintenance`, default `operational`)
  - `displayOrder` (`int32`, default `0`)
- **Status:**
  - `uptime30d` (`string`, e.g. `"99.982%"`)
  - `uptime90d` (`string`, e.g. `"99.941%"`)
  - `activeIncidents` (`int32`)
  - `observedGeneration` (`int64`)
  - `conditions` (`[]metav1.Condition`)
- **Finalizer:** `statuspage.samples.railgrid.ai/uptime` — deletes all `statuspage_daily_uptime` rows owned by `metadata.uid` before release.

### `StatusIncident` (`statusincidents`)
- **Spec:**
  - `title` (`string`, required)
  - `impact` (`none | minor | major | critical`, default `minor`)
  - `status` (`investigating | identified | monitoring | resolved`, default `investigating`)
  - `affectedComponents` (`[]string`, `ServiceComponent` object names)
  - `startedAt` (`*metav1.Time`, optional)
  - `resolvedAt` (`*metav1.Time`, optional)
  - `postmortemSummary` (`string`, optional)
- **Status:**
  - `updateCount` (`int32`)
  - `lastUpdateAt` (`*metav1.Time`)
  - `durationMinutes` (`int32`)
  - `observedGeneration` (`int64`)
  - `conditions` (`[]metav1.Condition`)
- **Finalizer:** `statuspage.samples.railgrid.ai/updates` — deletes all `statuspage_updates` rows owned by `metadata.uid` before release.

### `MaintenanceWindow` (`maintenancewindows`)
- **Spec:**
  - `title` (`string`, required)
  - `description` (`string`, optional)
  - `affectedComponents` (`[]string`, `ServiceComponent` object names)
  - `scheduledStart` (`metav1.Time`, required)
  - `scheduledEnd` (`metav1.Time`, required, must be after `scheduledStart`)
  - `status` (`scheduled | in_progress | completed | cancelled`, default `scheduled`)
- **Status:**
  - `observedGeneration` (`int64`)
  - `conditions` (`[]metav1.Condition`)

## Relational Storage (`migrations/0001_create_statuspage_tables.sql`)

Both tables include `workspace text NOT NULL` and are automatically protected by Postgres Row-Level Security (`ENABLE` + `FORCE ROW LEVEL SECURITY`) via `sdk/database`.

- `statuspage_updates`: `(workspace, incident_uid, incident_name, id, status, message, author, created_at)`, primary key `(workspace, id)`, indexed on `(workspace, incident_uid, created_at ASC)`.
- `statuspage_daily_uptime`: `(workspace, component_uid, component_name, day, uptime_pct, downtime_minutes, incidents_count)`, primary key `(workspace, component_uid, day)`, indexed on `(workspace, day DESC)`.

## Controllers (Watch-Driven, No Goroutine Loops)

1. **`ServiceComponent` reconciler**: manages `uptime` finalizer, computes `uptime30d` / `uptime90d` from Postgres and `activeIncidents` from unresolved `StatusIncident` CRs. Watches `StatusIncident` via a custom `mchandler.EventHandler` preserving `clusterName` and mapping both old and new `affectedComponents`.
2. **`StatusIncident` reconciler**: manages `updates` finalizer, reconciles `updateCount`, `lastUpdateAt`, `durationMinutes`, and `Ready` condition.
3. **`MaintenanceWindow` reconciler**: validates `scheduledEnd > scheduledStart` and status enum, reconciles `observedGeneration` and `Ready` condition.

## Verbs (`POST /apis/statuspage.samples.railgrid.ai/v1alpha1/<resource>/<name>/<verb>`)

All verbs enforce caller authorization via `call.Allowed`.

- `servicecomponents/set-status` — transition component operational state
- `servicecomponents/record-uptime` — upsert daily uptime sample and refresh 30d/90d status
- `statusincidents/post-update` — append chronological timeline update and transition incident status
- `statusincidents/resolve` — mark incident resolved, store optional postmortem, append resolution update
- `maintenancewindows/transition` — transition maintenance window state

## Backend Endpoints (`GET /apis/statuspage.samples.railgrid.ai/v1alpha1/<endpoint>`)

All endpoints enforce caller authorization via `call.Allowed`.

- `GET /summary` — overall banner status, KPI counts, grouped components with 90-day daily uptime strips, active/recent incidents, and upcoming/in-progress maintenance windows
- `GET /updates?incidentUID=&incident=` — chronological timeline updates
- `GET /uptime?componentUID=&component=&days=90` — daily uptime samples and 30d/90d averages

## MCP Tools

All tools enforce caller authorization via `call.Allowed`.

- `get_status_summary`
- `create_incident`
- `post_incident_update`
- `resolve_incident`
- `set_component_status`
- `schedule_maintenance`
- `list_incidents`

## Console UI (`portal/`)

Built with Violet Circuit light-default tokens, `@portal/portalkit` components, `ctx.fetch` transport, and `padding-bottom: 72px` FAB clearance:

- **Status (`status`)** — `StatusOverviewView.vue`: overall status banner, 4 KPI cards (`ResourceStatCards`), grouped components with 90-day daily uptime bar strips, active incidents, upcoming maintenance, and 1-click idempotent **Seed Demo Workspace**.
- **Incidents (`incidents` & `incidents/{name}`)** — `IncidentsView.vue` & `IncidentDetailView.vue`: incident list, creation modal, timeline composer, and resolve/postmortem workflow.
- **Components (`components`, `components/{name}`, `maintenance/{name}`)** — `ComponentsAndMaintenanceView.vue`: manage `ServiceComponent`s (quick status updates, daily uptime logging) and `MaintenanceWindow`s (schedule & lifecycle transitions).
