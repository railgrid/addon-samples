# addon-stripe-ops

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

> *Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

A Railgrid reference add-on built on the `addon-database` template for **Stripe billing lookups and human-approved refunds**, featuring per-connection policy caps, a workspace-scoped Postgres audit timeline, and safe MCP agent tooling (agents can look up customers and draft `PendingApproval` refund requests, but **cannot** approve or issue refunds).

## Zero-Credential Demo Mode

`mode: mock` is the default on `StripeConnection` and provides **deterministic demo data out of the box with zero Stripe credentials required**:

- `acme@example.com` (`cus_mock_acme`) — Enterprise Annual
- `northwind@example.com` (`cus_mock_northwind`) — Growth Monthly
- `globex@example.com` (`cus_mock_globex`) — Scale Monthly (includes partially refunded charge)
- `initech@example.com` (`cus_mock_initech`) — Pro Monthly (includes duplicate `$79.00` charge)
- `umbrella@example.com` (`cus_mock_umbrella`) — Team Monthly (includes `$950.00` charge exceeding the default `$500.00` policy cap)

Open **Connections & Lookup** and click **Create Demo Mock Connection** to explore immediately.

## Live Mode Setup

To talk to the real Stripe REST API (`https://api.stripe.com/v1/...`), create a Secret in the workspace's `default` namespace containing `apiKey` and carrying the claim label `railgrid.ai/owner=stripe-ops`:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: stripe-live-key
  namespace: default
  labels:
    railgrid.ai/owner: stripe-ops
stringData:
  apiKey: sk_live_replace_me
```

Then create a `StripeConnection` with `mode: live`, `secretRef: stripe-live-key`, and your desired `maxRefundCents` policy cap (default `50000` = `$500.00`). API keys are never logged or returned in error messages.

## Development & Verification

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Database tests in `audit/audit_test.go` gracefully skip when `RAILGRID_TEST_POSTGRES_URL` is unset. Run them against a local Postgres with `make postgres && make test-database`.

See [SPEC.md](./SPEC.md) for the full API, schema, verb, MCP tool, and UI specification.
