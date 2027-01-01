# addon-error-triage

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

*Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

A Railgrid reference add-on (`errors.samples.railgrid.ai/v1alpha1`) for triaging production exceptions from **mock**, **Sentry**, and **Rollbar** sources with workspace-scoped Postgres audit logs, kcp-authorized verbs, MCP tools, and Console pages.

## Features

- **Custom Resources (cluster-scoped):**
  - `ErrorSource` (`errorsources`) — configures a `mock`, `sentry`, or `rollbar` feed, polls via watch-driven `RequeueAfter`, and reports `Validated` / `Ready` conditions plus open issue counts.
  - `ErrorIssue` (`errorissues`) — tracks exception metadata, stack summary, severity (`fatal` | `error` | `warning`), lifecycle phase (`Unresolved` | `Triaged` | `Ignored` | `Resolved`), assignee, note, linked PR, and resolution metadata.
- **Provider Clients (`providers/`):**
  - `mock`: 5 realistic production exceptions with stack summaries, event counts, and affected users.
  - `sentry`: Sentry REST API v0 issues list & status update client (`Authorization: Bearer <token>`).
  - `rollbar`: Rollbar REST API v1 items list & status update client (`X-Rollbar-Access-Token: <token>`).
  - Provider secrets are read from `default/<secretRef>` (key `token`) and require label `railgrid.ai/owner=error-triage` matching the add-on's narrowed `secrets` claim. Tokens are never logged or returned in errors.
- **Workspace-Scoped Postgres Audit Log (`triage/`, `migrations/`):**
  - `error_triage_log` stores immutable triage actions keyed by `(workspace, id)` and indexed by `(workspace, issue_uid, created_at)`.
  - `ErrorIssue` reconciler holds finalizer `errors.samples.railgrid.ai/triage-log` to clean up rows on object deletion.
- **Verbs on `errorissues`:** `assign`, `resolve`, `ignore`, `reopen`, and read-only `triage-log`.
- **MCP Tools (`call.Allowed` enforced):** `list_open_errors`, `get_error_detail`, `triage_error`, `resolve_error`.
- **Console UI (`portal/`):**
  - **Error Queue**: KPI summary cards, status tabs, severity & source filters, inline Assign / Resolve / Ignore modals, detail view with formatted stack trace, Postgres triage log, and **Ask the assistant**.
  - **Sources**: manage error sources and create a **Demo Mock Source + Seed Errors** in one click.

## Quick Verification

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Postgres tests in `triage/triage_test.go` run automatically when `RAILGRID_TEST_POSTGRES_URL` is set (`make postgres && make test-database`) and skip cleanly otherwise.

See [SPEC.md](SPEC.md) for the full API, schema, verb, and tool specification.
