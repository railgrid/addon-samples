# `addon-webhook-router` Specification

## Overview

- **Template:** `addon-backend`
- **Add-on name:** `webhook-router`
- **Go module:** `github.com/railgrid/addon-samples/addons/webhook-router`
- **API group:** `webhooks.samples.railgrid.ai/v1alpha1`
- **Primary kind (cluster-scoped):** `WebhookEndpoint` (`webhookendpoints`)

## Custom Resource: `WebhookEndpoint`

### `spec`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `displayName` | `string` | `""` | Human-readable label shown in the console. |
| `source` | `string` | required | Sender label (e.g. `stripe`, `github`, `shopify`, `custom`). |
| `signatureHeader` | `string` | `"X-Signature-256"` | HTTP header carrying the sender signature. |
| `signatureAlgorithm` | `hmac-sha256` \| `none` | `"hmac-sha256"` | Signature verification mode. |
| `secretRef` | `string` | `""` | Secret name in `default` namespace labeled `railgrid.ai/owner=webhook-router`. Optional when `none`. |
| `eventFilter` | `[]string` | `[]` | Allowed event types (exact match or trailing `*`, e.g. `invoice.*`). Empty allows all. |
| `targetNote` | `string` | `""` | Routing description and assistant hint. |
| `enabled` | `*bool` | `true` | Controls whether deliveries are accepted. |

### `status`

- `totalDeliveries` (`int64`)
- `verifiedDeliveries` (`int64`)
- `rejectedDeliveries` (`int64`)
- `lastDeliveryAt` (`*metav1.Time`)
- `lastError` (`string`)
- `observedGeneration` (`int64`)
- `conditions` (`[]metav1.Condition`, condition type `Ready`)

## Database Schema

Migration: `migrations/0001_create_webhook_deliveries.sql`

```sql
CREATE TABLE webhook_deliveries (
    workspace TEXT NOT NULL,
    endpoint_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    endpoint_name TEXT NOT NULL,
    source TEXT NOT NULL,
    event_type TEXT NOT NULL,
    verified BOOLEAN NOT NULL,
    status TEXT NOT NULL,
    headers_json TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    error_message TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL,
    replayed_count INT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX webhook_deliveries_by_endpoint
    ON webhook_deliveries (workspace, endpoint_uid, received_at DESC);
```

All queries run through `db.Workspace(cluster)` so `$1` is always the workspace ID. The `WebhookEndpointReconciler` holds finalizer `webhooks.samples.railgrid.ai/deliveries` and deletes all rows for `endpoint_uid` before releasing the finalizer on deletion.

## Security & Secret Claim

- Core `secrets` permission claim is scoped to `MatchLabels: {"railgrid.ai/owner": "webhook-router"}` with verb `get` only.
- Signing secrets are never logged or returned in API responses, error messages, or MCP outputs.
- HMAC-SHA256 verification (`verify/`) uses constant-time `hmac.Equal` and accepts both `sha256=<hex>` and raw `<hex>`.
- Sensitive request headers (`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`) are redacted before persistence.
- Every backend endpoint and MCP tool checks caller RBAC with `call.Allowed(...)`.

## Verbs on `webhookendpoints`

- `POST .../webhookendpoints/<name>/deliver` — `{eventType, headers?, signature?, payload}`
  - Verifies HMAC-SHA256 signature against `default/<secretRef>` when configured.
  - Applies `eventFilter`.
  - Persists row to Postgres and updates endpoint status counters.
- `POST .../webhookendpoints/<name>/replay` — `{deliveryID}`
  - Re-evaluates stored delivery against current endpoint settings, increments `replayed_count`, returns replay receipt.
- `POST .../webhookendpoints/<name>/simulate` — `{eventType?}`
  - Generates a realistic sample event for `spec.source`, signs it when configured (or uses an ephemeral simulation key if `secretRef` is unset), verifies/persists it, and updates counters.

## Backend Endpoints

- `GET .../deliveries?endpoint=&eventType=&verified=&limit=50`
- `GET .../stats` — totals (`total`, `verified`, `rejected`, `filtered`, `replayed`), `verificationRate`, `bySource`, `byEventType`.

## MCP Tools

- `list_recent_deliveries`
- `inspect_delivery`
- `replay_delivery`
- `simulate_webhook`

## Console UI (`portal/`)

1. **Deliveries** (default): KPI tiles (`Total`, `Verified`, `Rejected`, `Replayed`), filters by endpoint / eventType / status, expandable formatted JSON payload & header inspector, 1-click **Replay**, **Ask the assistant**.
2. **Endpoints**: manage `WebhookEndpoint` objects, 1-click **Create Demo Endpoint + Simulate Event**, create form, detail view with scoped deliveries and simulator.
