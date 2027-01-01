# addon-oncall

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.

`addon-oncall` is a Railgrid reference add-on (`addon-backend` template) for managing on-call provider connections, incident lifecycles, workspace-scoped audit timelines, and assistant-driven postmortems.

## Features

- **Custom Resources (`oncall.samples.railgrid.ai/v1alpha1`, cluster-scoped):**
  - `OnCallConnection` (`oncallconnections`): `mock`, `pagerduty`, and `grafana-oncall` provider configurations.
  - `Incident` (`incidents`): incident lifecycle (`Triggered` → `Acknowledged` → `Resolved`), responder metadata, optional affected edge cluster (`edges.railgrid.ai`), and postmortem draft.
- **Workspace-scoped Postgres Timeline:** immutable `incident_timeline` table accessed strictly through `db.Workspace`, cleaned up by an `Incident` finalizer on deletion.
- **Scoped Secret Access:** core `secrets` permission claim restricted to `MatchLabels: {"railgrid.ai/owner": "oncall"}` in `default/<secretRef>`. API tokens are never logged or returned in errors.
- **Lifecycle Verbs on `incidents`:** `ack`, `escalate`, `resolve`, `add-note`.
- **Backend Endpoints:** `GET /timeline?incident=<uid>&limit=50` and `GET /summary`.
- **MCP Tools:** `list_open_incidents`, `get_incident_timeline`, `add_incident_note`, `ack_incident`, `draft_postmortem` (each enforces `call.Allowed`).
- **Console UI (`portal/`):**
  - **Incidents**: KPI summary cards, phase tabs, severity filter, inline Ack/Escalate/Resolve, detail view with timeline, note composer, postmortem draft, and **Ask the assistant**.
  - **Connections**: create and inspect connections with 1-click **Create Demo Mock Connection** and **Seed Demo Incidents** buttons.

## Quick Start

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Database integration tests run when `RAILGRID_TEST_POSTGRES_URL` is set (`make postgres` then `GOWORK=off make test-database`).

## Provider Secrets

For `pagerduty` or `grafana-oncall` connections, create a Secret in the workspace's `default` namespace labeled `railgrid.ai/owner=oncall` with key `token` (or `apiKey`):

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: oncall-pagerduty-token
  namespace: default
  labels:
    railgrid.ai/owner: oncall
type: Opaque
stringData:
  token: "<your-api-token>"
```

See [SPEC.md](SPEC.md) for the full API, schema, verb, endpoint, and UI specification.
