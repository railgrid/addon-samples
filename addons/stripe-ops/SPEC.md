# `addon-stripe-ops` Specification

- **Template:** `addon-database` (KRM objects + workspace-scoped Postgres)
- **Add-on name:** `stripe-ops`
- **API group:** `stripeops.samples.railgrid.ai/v1alpha1`
- **Go module:** `github.com/railgrid/addon-samples/addons/stripe-ops`

## Kinds (cluster-scoped)

### 1. `StripeConnection` (`stripeconnections`)
- `spec`:
  - `displayName` (`string`, required)
  - `mode` (`mock` | `live`, default `mock`)
  - `secretRef` (`string`, optional in `mock`; Secret name in `default` namespace holding `apiKey` in `live`, labeled `railgrid.ai/owner=stripe-ops`)
  - `maxRefundCents` (`int64`, default `50000`)
- `status`:
  - `accountName` (`string`)
  - `currency` (`string`)
  - `observedGeneration` (`int64`)
  - `conditions` (`Validated`, `Ready`)

### 2. `RefundRequest` (`refundrequests`)
- `spec`:
  - `connectionRef` (`string`, required)
  - `chargeID` (`string`, required)
  - `customerEmail` (`string`, required)
  - `amountCents` (`int64`, required, `>= 1`)
  - `reason` (`duplicate` | `fraudulent` | `requested_by_customer`)
  - `notes` (`string`, optional)
- `status`:
  - `phase` (`PendingApproval` | `Issued` | `Rejected` | `Failed`)
  - `stripeRefundID` (`string`)
  - `reviewedBy` (`string`)
  - `reviewedAt` (`*metav1.Time`)
  - `lastError` (`string`)
  - `observedGeneration` (`int64`)
  - `conditions` (`Ready`)

## Database (`migrations/0001_create_refund_audit_events.sql`)

Workspace-scoped via `db.Workspace` (`$1` is always the workspace):

```sql
CREATE TABLE refund_audit_events (
    workspace TEXT NOT NULL,
    object_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    actor TEXT NOT NULL,
    detail TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX refund_audit_events_by_object
    ON refund_audit_events (workspace, object_uid, created_at);
```

Finalizer `stripeops.samples.railgrid.ai/audit-events` deletes all rows for `object_uid` when a `RefundRequest` is deleted.

## Stripe Client Modes

- **`mock` (default):** Deterministic fixture store with 5 realistic SaaS customers (`acme@example.com`, `northwind@example.com`, `globex@example.com`, `initech@example.com`, `umbrella@example.com`), subscriptions, and charges. Zero Stripe credentials required.
- **`live`:** Real Stripe REST API client (`https://api.stripe.com/v1/...`, injectable base URL for tests) reading `apiKey` from the workspace `Secret` referenced by `spec.secretRef`. API keys are never logged or leaked in errors.

## Verbs

- On `stripeconnections`:
  - `lookup-customer` (POST `{query}`, `ReadOnly: true`): searches by email, customer ID, or name; returns customers, subscriptions, and recent charges.
- On `refundrequests`:
  - `approve-and-issue` (POST `{note?}`): enforces `phase == PendingApproval` and `amountCents > 0 && amountCents <= connection.Spec.MaxRefundCents`, issues refund via Stripe REST API or mock client, writes Postgres audit event, transitions to `Issued`.
  - `reject` (POST `{note}`): transitions `PendingApproval` → `Rejected`, records `reviewedBy`/`reviewedAt`/`lastError`, writes Postgres audit event.
  - `audit-events` (GET, `ReadOnly: true`): returns Postgres `refund_audit_events` timeline for that `RefundRequest`.

## MCP Tools (all enforce `call.Allowed`)

- `lookup_customer`: read-only billing lookup.
- `draft_refund_request`: creates a `PendingApproval` `RefundRequest` for human review.
- `approve-and-issue` and `reject` are intentionally **not** exposed to MCP agents.

## Console Pages (`portal/`)

1. **Refund Queue** (`refunds`, default): pending approval cards with policy cap indicator (`<= maxRefundCents`), **Approve & Issue / Reject** buttons, table of all requests, New Refund Request form, and detail view with Postgres audit timeline.
2. **Connections & Lookup** (`connections`): manage `StripeConnection`s with a 1-click **Create Demo Mock Connection** button, interactive customer billing lookup panel with quick **Draft Refund** actions, and **Ask the assistant**.
