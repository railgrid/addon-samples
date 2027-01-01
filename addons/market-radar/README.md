# addon-market-radar

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

> *Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

**Market Radar** is a Railgrid `addon-backend` reference add-on that monitors competitor, ecosystem, release, and industry feeds inside a workspace. It combines a cluster-scoped KRM kind (`WatchSource`), a watch-driven reconciler paced with `RequeueAfter`, a workspace-scoped Postgres table (`radar_items`), HTTP backend endpoints, MCP tools, and Console UI pages.

> **Demo mode out of the box:** Setting `sourceType: mock` (or clicking **Add Demo Sources** on the **Watch Sources** page) generates deterministic competitor, ecosystem, release, and industry updates immediately with **zero external feeds required**.

## Features

- **API Group:** `radar.samples.railgrid.ai/v1alpha1`
- **Kind:** `WatchSource` (`watchsources`, cluster-scoped) supporting:
  - `rss` — RSS 2.0 (`<rss><channel><item>`) and Atom (`<feed><entry>`) XML feeds over HTTP GET (15s timeout, 2 MiB body cap)
  - `webpage` — HTML `<title>`, meta description / text snippet extraction with SHA-256 `contentHash` change detection
  - `mock` — deterministic demo sources with zero external network calls
- **Database:** `migrations/0001_create_radar_items.sql` (workspace-scoped via `db.Workspace` with row-level security, `(workspace, fingerprint)` deduplication, and finalizer cleanup on delete)
- **Verb:** `POST .../watchsources/<name>/poll-now` — immediate poll returning `{newItems, totalItems, contentHash, lastPolledAt}`
- **Backend Endpoints:**
  - `GET .../items?category=&source=&q=&sinceDays=7` — filtered cross-source search
  - `GET .../digest?sinceDays=7` — grouped category/source counts and newest items
- **MCP Tools:** `search_radar`, `get_market_digest`, `poll_source` (all enforce `call.Allowed`)
- **Console UI:**
  - **Feed & Digest** (default) — 7-day digest KPI cards, category filter chips, search, source breakdown tiles, and **Ask the assistant**
  - **Watch Sources** — list/create/edit/delete sources, 1-click **Add Demo Sources**, **Poll now**, and poll status/errors

See [SPEC.md](SPEC.md) for the full design specification.

## Development & Verification

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Database integration tests in `radar/radar_test.go` automatically skip when `RAILGRID_TEST_POSTGRES_URL` is unset. Run them against a local Postgres container with:

```sh
make postgres
GOWORK=off make test-database
```

## License

Apache License 2.0
