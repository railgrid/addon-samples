# `addon-error-triage` Specification

- **Add-on name:** `error-triage`
- **Go module:** `github.com/railgrid/addon-samples/addons/error-triage`
- **Template:** `addon-database` (railgrid SDK `v0.4.33`)
- **API group/version:** `errors.samples.railgrid.ai/v1alpha1`

## Kinds (Cluster-scoped)

### `ErrorSource` (`errorsources`)
Configures a mock, Sentry, or Rollbar provider synchronized into the workspace.

- **`spec`**:
  - `displayName` (string, required, 1–128 chars)
  - `provider` (`mock` | `sentry` | `rollbar`, default `mock`)
  - `organization` (string, optional; required for `sentry`)
  - `project` (string, optional; required for `sentry`)
  - `baseURL` (string, optional; overrides provider endpoint)
  - `secretRef` (string, optional; Secret in `default` labeled `railgrid.ai/owner=error-triage`, key `token`)
  - `pollIntervalMinutes` (int32, default `5`, min `1`, max `1440`)
- **`status`**:
  - `openIssueCount` (int)
  - `lastSyncedAt` (`*metav1.Time`)
  - `lastError` (string)
  - `observedGeneration` (int64)
  - `conditions` (`Validated`, `Ready`)

### `ErrorIssue` (`errorissues`)
Represents a production exception tracked through triage.

- **`spec`**:
  - `sourceRef` (string, required)
  - `externalID` (string, required)
  - `title` (string, required)
  - `culprit` (string, optional)
  - `service` (string, optional)
  - `level` (`fatal` | `error` | `warning`, default `error`)
  - `eventCount` (int64)
  - `userCount` (int64)
  - `firstSeen` (string, RFC3339)
  - `lastSeen` (string, RFC3339)
  - `stackSummary` (string)
  - `repositoryRef` (string, optional link to a `code` repository)
- **`status`**:
  - `phase` (`Unresolved` | `Triaged` | `Ignored` | `Resolved`, default `Unresolved`)
  - `assignee` (string)
  - `triageNote` (string)
  - `linkedPR` (string)
  - `resolvedBy` (string)
  - `resolvedAt` (`*metav1.Time`)
  - `observedGeneration` (int64)
  - `conditions` (`Ready`)

## Database Schema

`migrations/0001_create_error_triage_log.sql`:

```sql
CREATE TABLE error_triage_log (
    workspace TEXT NOT NULL,
    issue_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    action TEXT NOT NULL,
    actor TEXT NOT NULL,
    detail TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX error_triage_log_by_issue ON error_triage_log (workspace, issue_uid, created_at);
```

All queries go through `db.Workspace(...)`. The `ErrorIssue` reconciler holds finalizer `errors.samples.railgrid.ai/triage-log` and deletes matching rows before the object is removed.

## Claims

```go
install.Claim{
    Group:       "",
    Resource:    "secrets",
    Verbs:       []string{"get"},
    MatchLabels: map[string]string{"railgrid.ai/owner": "error-triage"},
}
```

## Verbs on `errorissues`

| Verb | Method | ReadOnly | Input |
|------|--------|----------|-------|
| `assign` | POST | `false` | `{"assignee": string, "note"?: string}` |
| `resolve` | POST | `false` | `{"note"?: string, "linkedPR"?: string}` |
| `ignore` | POST | `false` | `{"note": string}` |
| `reopen` | POST | `false` | `{"note"?: string}` |
| `triage-log` | GET | `true` | query `?limit=` |

Mutating verbs write the Postgres audit row first, then update `ErrorIssue.status`, and perform best-effort upstream status sync for `sentry`/`rollbar`.

## MCP Tools

Every tool enforces `call.Allowed(...)`:
- `list_open_errors`
- `get_error_detail`
- `triage_error`
- `resolve_error`

## Console Pages

1. **Error Queue** (`issues`, default): KPI cards, status filter tabs, severity/source `<FormSelect>` filters, event/user counts, inline Assign / Resolve / Ignore actions, and issue detail view with stack trace, Postgres triage log, and **Ask the assistant**.
2. **Sources** (`sources`): manage `ErrorSource`s with a 1-click **Create Demo Mock Source + Seed Errors** action and source creation/detail views.
