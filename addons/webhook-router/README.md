# addon-webhook-router

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

*Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

An inbound webhook router add-on for Railgrid with HMAC-SHA256 verification, event filtering, workspace-scoped Postgres delivery history, replay, event simulation, MCP inspection tools, and Console UI pages.

## What It Includes

- **API (`webhooks.samples.railgrid.ai/v1alpha1`)**: cluster-scoped `WebhookEndpoint` kind with `spec` (`displayName`, `source`, `signatureHeader`, `signatureAlgorithm`, `secretRef`, `eventFilter`, `targetNote`, `enabled`) and `status` delivery counters + `Ready` condition.
- **HMAC Verification (`verify/`)**: constant-time `hmac.Equal` supporting both `sha256=<hex>` and raw `<hex>` signatures, plus wildcard event filtering (`invoice.*`, `*`) and credential header redaction.
- **Postgres Storage (`migrations/`, `deliveries/`)**: workspace-scoped `webhook_deliveries` table with finalizer cleanup on `WebhookEndpoint` deletion.
- **Custom Verbs**: `deliver`, `replay`, and `simulate` on `webhookendpoints`.
- **Backend Endpoints**:
  - `GET /deliveries?endpoint=&eventType=&verified=&limit=50`
  - `GET /stats`
- **MCP Tools** (all enforcing `call.Allowed`): `list_recent_deliveries`, `inspect_delivery`, `replay_delivery`, `simulate_webhook`.
- **Console UI (`portal/`)**: **Deliveries** dashboard (KPI tiles, filters, expandable JSON payload inspector, 1-click replay, Ask the assistant) and **Endpoints** management (including 1-click **Create Demo Endpoint + Simulate Event**).

## Signing Secret Setup

When `spec.signatureAlgorithm` is `hmac-sha256`, the add-on reads `default/<secretRef>`. Its core `secrets` permission claim is scoped to `get` only on secrets labeled `railgrid.ai/owner: webhook-router`:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: stripe-webhook-secret
  namespace: default
  labels:
    railgrid.ai/owner: webhook-router
type: Opaque
stringData:
  secret: whsec_your_signing_secret
```

Accepted secret keys are `secret`, `signingSecret`, `key`, or `token` (or any single-key Secret). Signing secrets are never logged or returned.

## Local Development & Verification

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Database integration tests in `deliveries/deliveries_test.go` skip cleanly when `RAILGRID_TEST_POSTGRES_URL` is unset. To run them against a local Postgres container:

```sh
make postgres
GOWORK=off make test-database
make postgres-stop
```

See [SPEC.md](./SPEC.md) for full API and schema details.
