# `addon-helpdesk` Specification

Standalone wholesale helpdesk Railgrid add-on (`helpdesk`, API group `helpdesk.samples.railgrid.ai/v1alpha1`) replacing Zendesk, Intercom, and Freshdesk with zero external SaaS keys.

## Architecture

- **Control Plane (kcp CRDs)**: Cluster-scoped custom resources for `SupportQueue`, `Ticket`, and `ReplyMacro` stored natively in the workspace.
- **PostgreSQL (`sdk/database`)**: Workspace-scoped `helpdesk_messages` table (`PRIMARY KEY (workspace, id)`) storing chronological public replies and internal agent notes, cleaned up on `Ticket` deletion via finalizer `helpdesk.samples.railgrid.ai/messages`.
- **Watch-Driven Reconcilers**: Multicluster reconcilers (`controllers/helpdesk.go`) compute SLA deadlines, evaluate SLA breach state, aggregate queue counters (`openCount`, `breachedCount`, `avgCSAT`), and schedule `RequeueAfter` strictly for the next open SLA deadline (zero background ticker/goroutine loops).
- **RBAC Enforcement**: Every verb, HTTP endpoint, and MCP tool enforces `call.Allowed` against the caller's workspace RBAC permissions before reading or mutating resources or Postgres rows.

## Custom Resource Definitions (`helpdesk.samples.railgrid.ai/v1alpha1`)

### `SupportQueue` (`supportqueues`, Cluster-scoped)
- **Spec**:
  - `displayName` (`string`, required)
  - `description` (`string`, optional)
  - `defaultAssignee` (`string`, optional)
  - `routingTags` (`[]string`, optional)
  - `firstResponseSLASeconds` (`int`, min `60`, default `3600`)
  - `resolutionSLASeconds` (`int`, min `60`, default `86400`)
- **Status**:
  - `openCount`, `breachedCount`, `avgCSAT`, `observedGeneration`, `conditions`

### `Ticket` (`tickets`, Cluster-scoped)
- **Spec**:
  - `queueRef` (`string`, required)
  - `subject` (`string`, required)
  - `description` (`string`, optional)
  - `requesterEmail` (`string`, required)
  - `requesterName` (`string`, optional)
  - `priority` (`low|normal|high|urgent`, default `normal`)
  - `status` (`open|pending|resolved|closed`, default `open`)
  - `assignee` (`string`, optional)
  - `tags` (`[]string`, optional)
  - `csatRating` (`*int`, `1..5`, optional)
  - `csatComment` (`string`, optional)
- **Status**:
  - `firstResponseAt`, `resolvedAt`, `firstResponseDueAt`, `resolutionDueAt`, `slaBreached`, `messageCount`, `lastMessageAt`, `observedGeneration`, `conditions`

### `ReplyMacro` (`replymacros`, Cluster-scoped)
- **Spec**:
  - `title` (`string`, required)
  - `body` (`string`, required)
  - `queueRef` (`string`, optional)
  - `setStatus` (`open|pending|resolved|closed`, optional)
  - `tags` (`[]string`, optional)
- **Status**:
  - `observedGeneration`, `conditions`

## Database Schema (`migrations/0001_create_helpdesk_messages.sql`)

- Table `helpdesk_messages`:
  - `workspace text NOT NULL`
  - `ticket_uid text NOT NULL`
  - `ticket_name text NOT NULL`
  - `id text NOT NULL`
  - `author text NOT NULL`
  - `visibility text NOT NULL CHECK (visibility IN ('public', 'internal'))`
  - `body text NOT NULL`
  - `macro_ref text NOT NULL DEFAULT ''`
  - `created_at timestamptz NOT NULL DEFAULT now()`
  - `PRIMARY KEY (workspace, id)`
  - Index `helpdesk_messages_ticket_idx` on `(workspace, ticket_uid, created_at ASC)`

## Resource Verbs (`verbs.go`)

- `POST` `tickets/reply` — Append a `public` reply or `internal` note to Postgres, update `firstResponseAt` (if first public non-requester agent reply), `messageCount`, `lastMessageAt`, and `slaBreached`.
- `POST` `tickets/transition` — Transition ticket `spec.status` (`open|pending|resolved|closed`), maintain `status.resolvedAt`, and recompute `slaBreached`.
- `POST` `tickets/assign` — Set or clear `spec.assignee`.
- `POST` `tickets/rate` — Record `spec.csatRating` (`1..5`) and optional `spec.csatComment`.

## HTTP Endpoints (`backend.go`)

- `GET /inbox` — Filter and sort inbox tickets (`queue`, `status`, `priority`, `assignee`, `tag`, `breached`, `q`, `limit`).
- `GET /messages` — List chronological messages for a ticket (`ticket` or `ticketUID`).
- `GET /metrics` — Workspace-wide ticket counts, SLA breach rate, average first-response/resolution times, CSAT average, and per-queue breakdown.

## MCP Tools (`tools.go`)

- `list_inbox` (read-only)
- `get_ticket_thread` (read-only)
- `create_ticket`
- `reply_to_ticket`
- `transition_ticket`
- `assign_ticket`
- `apply_macro`
- `get_helpdesk_metrics` (read-only)
