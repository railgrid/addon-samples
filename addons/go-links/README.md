# addon-go-links

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://railgrid.ai)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-GoLinks%20%2F%20Bitly%20%2F%20Dub-067246)](#features)
[![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-0ea5e9)](#architecture)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](../../LICENSE)

Standalone, self-hosted short link manager (`go/<slug>`), instant slug resolver, collection organizer, and click analytics add-on for Railgrid — replacing GoLinks, Bitly, and Dub with **zero external SaaS keys**.

## Features
- **Instant `go/` Slug Omnibox**: Resolve slugs in real time via `/resolve` (`404` missing, `410` archived/expired) with one-click copy and safe redirect tracking.
- **Strict URL Safety**: Accepts only `http://` and `https://` URLs with a non-empty host; rejects `javascript:`, `data:`, `vbscript:`, `file:`, and malformed URLs.
- **Collections & Shortcuts**: Organize `ShortLink` resources into `LinkCollection` groups, pin frequently used links, archive/restore without losing history, and set optional expiration dates.
- **Postgres Click Analytics (RLS-Isolated)**: Track daily click trends (14d / 30d), unique actors, top links leaderboard, referrer attribution, traffic sources, and recent clicks — isolated per workspace with forced row-level security.
- **MCP-Ready**: Ships 7 RBAC-checked MCP tools (`list_go_links`, `resolve_go_link`, `create_go_link`, `record_go_link_click`, `archive_go_link`, `get_link_analytics`, `list_collections`).
- **1-Click Demo Workspace**: Seed 3 collections, 6 internal links, and realistic click history directly from the console UI.

## Architecture
- **API Group:** `golinks.samples.railgrid.ai/v1alpha1` (`LinkCollection`, `ShortLink`)
- **Database:** PostgreSQL (`golink_clicks`) with workspace-scoped queries and forced RLS
- **Verbs:** `shortlinks/record-click`, `shortlinks/archive`, `shortlinks/pin` (all POST-only, `{"input": ...}`)
- **Endpoints:** `overview`, `resolve`, `analytics` (all GET-only)
- **Console UI:** Vue 3 micro-frontend (`railgrid-addon-go-links`) built on Violet Circuit light-default tokens

## Development & Verification
```bash
make generate
make build
make test
make vet
make verify-generate
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_go_links?sslmode=disable" go test -race -count=1 -v ./...
```

See [SPEC.md](SPEC.md) for full API and schema details.

## Non-Affiliation Disclaimer
`addon-go-links` is a community-contributed open-source Railgrid add-on (`railgrid/addon-samples`) and is not affiliated with, endorsed by, or sponsored by GoLinks, Bitly, or Dub.
