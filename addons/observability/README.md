# addon-observability

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

*Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

A Railgrid reference add-on providing unified observability across **Mock**, **Prometheus**, and **Datadog** telemetry sources:

- **Cluster-scoped CRDs** (`observability.samples.railgrid.ai/v1alpha1`): `TelemetrySource` and `SilenceRequest`.
- **Workspace-scoped Postgres persistence**: `telemetry_monitors` table synced by watch-driven reconcilers (`RequeueAfter` polling & finalizer cleanup on delete).
- **Approval-gated silence workflow**: Assistants can draft `PendingApproval` silences via MCP (`draft_silence_request`), while only human operators can `approve`, `reject`, or `revoke` them via verbs. Active silences automatically expire via TTL `RequeueAfter`.
- **Backend endpoints**: `GET /monitors?state=&service=&q=` and `GET /overview`.
- **MCP tools**: `query_telemetry`, `list_firing_monitors`, and `draft_silence_request` (intentionally excludes `approve`).
- **Console UI (`portal/`)**: Observability dashboard with KPI tiles, alert filtering, interactive Query Explorer, and Ask the assistant; Silences & Sources approval queue with 1-click **Add Demo Telemetry Source**.

See [SPEC.md](SPEC.md) for the full design contract.

## Secrets

Core `secrets` access is strictly scoped via `MatchLabels: {"railgrid.ai/owner": "observability"}`. Create credentials in namespace `default`:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: datadog-creds
  namespace: default
  labels:
    railgrid.ai/owner: observability
stringData:
  apiKey: "<your-datadog-api-key>"
  appKey: "<your-datadog-app-key>"
```

## Development

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Database tests in `monitors/` skip cleanly unless `RAILGRID_TEST_POSTGRES_URL` is set (`make postgres && make test-database`).
