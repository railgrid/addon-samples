# `addon-market-radar` Specification

- **Template:** `addon-backend` (KRM objects + workspace-scoped Postgres + background reconciler + backend HTTP endpoints)
- **Add-on name:** `market-radar`
- **API group:** `radar.samples.railgrid.ai/v1alpha1`
- **Go module:** `github.com/railgrid/addon-samples/addons/market-radar`

## Kinds (cluster-scoped)

### `WatchSource` (`watchsources`)

- **`spec`**:
  - `displayName` (`string`, required)
  - `category` (`competitor` | `ecosystem` | `release` | `industry`, required)
  - `sourceType` (`rss` | `webpage` | `mock`, required)
  - `url` (`string`, optional for `mock`, HTTP/HTTPS for `rss` and `webpage`)
  - `pollIntervalMinutes` (`int32`, default `60`, minimum `15`, maximum `10080`)
  - `tags` (`[]string`, optional)
- **`status`**:
  - `lastPolledAt` (`*metav1.Time`)
  - `lastItemCount` (`int`)
  - `contentHash` (`string`)
  - `lastError` (`string`)
  - `observedGeneration` (`int64`)
  - `conditions` (`[]metav1.Condition`, includes `Ready`)

## Database (`migrations/0001_create_radar_items.sql`)

Workspace-scoped via `sdk/database` (`db.Workspace`), with `workspace` first in primary key and indexes for row-level security:

```sql
CREATE TABLE radar_items (
    workspace TEXT NOT NULL,
    source_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    source_name TEXT NOT NULL,
    category TEXT NOT NULL,
    title TEXT NOT NULL,
    url TEXT NOT NULL,
    summary TEXT NOT NULL,
    published_at TIMESTAMPTZ NOT NULL,
    discovered_at TIMESTAMPTZ NOT NULL,
    fingerprint TEXT NOT NULL,
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, fingerprint)
);

CREATE INDEX radar_items_by_source ON radar_items (workspace, source_uid);
CREATE INDEX radar_items_by_discovered ON radar_items (workspace, discovered_at DESC);
```

A finalizer (`radar.samples.railgrid.ai/radar-items`) deletes all rows for `source_uid` before allowing a deleted `WatchSource` to finalize.

## Background Reconciler

Watch-driven reconciler (`controllers/watchsource.go`) uses `RequeueAfter(pollIntervalMinutes)` (no goroutine loops or tickers), with failure backoff capped at 5 minutes.

- **`rss`**: HTTP GET (15s timeout, 2 MiB body cap) parsing RSS 2.0 (`<rss><channel><item>`) and Atom (`<feed><entry>`) XML feeds.
- **`webpage`**: HTTP GET extracting `<title>`, `<meta name="description">` / `og:description` or body text snippet, and SHA-256 `contentHash` diff (emits an item only on first poll or when `contentHash` changes).
- **`mock`**: deterministic realistic competitor, ecosystem, release, and industry updates with zero external network requests.

Items compute a deterministic SHA-256 `fingerprint` for idempotent `ON CONFLICT (workspace, fingerprint) DO NOTHING` upserts into `radar_items`.

## Verbs & Backend Endpoints

- **Verb on `watchsources`**:
  - `POST /clusters/<workspace>/apis/radar.samples.railgrid.ai/v1alpha1/watchsources/<name>/poll-now` — immediately polls the source, updates `WatchSource.status`, and returns `{newItems, totalItems, contentHash, lastPolledAt}`.
- **Backend endpoints** (workspace-scoped, `GET` only, require `call.Allowed` list permission on `watchsources`):
  - `GET /clusters/<workspace>/apis/radar.samples.railgrid.ai/v1alpha1/items?category=&source=&q=&sinceDays=7` — filtered search across all sources in the workspace.
  - `GET /clusters/<workspace>/apis/radar.samples.railgrid.ai/v1alpha1/digest?sinceDays=7` — grouped counts by category and source plus newest items.

## MCP Tools

All MCP tools verify caller permissions via `call.Allowed` before acting:

- `search_radar` — queries cross-source items (`items` logic).
- `get_market_digest` — returns category/source summary counts and newest items (`digest` logic).
- `poll_source` — checks `watchsources` read + `watchsources/poll-now` create permission and invokes `poll-now`.

## Console Pages (`portal/`)

1. **Feed & Digest** (`digest`, default): KPI cards (`ResourceStatCards`), source breakdown tiles, category filter chips, keyword search, source and timeframe `<FormSelect>` filters, chronological feed, and **"Ask the assistant"**.
2. **Watch Sources** (`sources`): list/create/edit/delete `WatchSource`s, 1-click **Add Demo Sources** button for 4 `mock` feeds, per-row **Poll now** button, and poll status/error visibility.
3. **Create / Edit WatchSource** (`new`, `sources/{name}/edit`): `<FormSelect>` pickers for category and source type, validation, and URL optionality for `mock`.
4. **WatchSource Detail** (`sources/{name}`): configuration, poll status, stored items table, `ConditionsPanel`, **Poll now**, **Edit**, **Delete**, and **"Ask the assistant"**.

## Tests

- Go unit tests: RSS 2.0 parsing, Atom parsing, webpage `<title>` + meta description + text snippet + SHA-256 content-hash diff detection, `mock` source generation across all categories, fingerprint deduplication, HTTP body size limit, poll interval clamping, backend HTTP endpoint handlers (`items`, `digest`, method/validation/authz checks), and `TestTheAddonInstalls`.
- Database integration test (`TestRadarDatabase`): gracefully skips when `RAILGRID_TEST_POSTGRES_URL` is unset.
- Portal unit tests (Vitest): `addon.test.ts`, `api.test.ts`, `routes.test.ts`, `context.test.ts`.
