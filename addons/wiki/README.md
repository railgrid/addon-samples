# addon-wiki

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://github.com/railgrid/addon-samples/tree/main/addons/wiki)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-Notion%20%7C%20Confluence%20%7C%20GitBook-067246)](SPEC.md)
[![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-0ea5e9)](SPEC.md)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](../../LICENSE)

A standalone, self-contained team wiki and knowledge base add-on for Railgrid — replacing Notion, Confluence, and GitBook with **zero external SaaS keys**.

## Highlights

- **Spaces & Hierarchical Docs:** Cluster-scoped `Space` and `DocPage` CRDs with cycle-safe parent-child page trees, pinning, tags, visibility modes, and lifecycle states (`draft` / `published` / `archived`).
- **2-Pane Reader / Editor Workbench:** Notion & Confluence inspired workspace with a sticky Space Tree, live Markdown preview & inline revision editor, interactive **Table of Contents (TOC)**, outgoing `[[wiki-link]]` & **Backlinks** panels, and a toggleable Directory Table.
- **Immutable PostgreSQL Revisions:** Every edit appends a versioned snapshot serialized by a per-`(workspace, page_uid)` advisory lock. Restoring an earlier version creates a **new** revision — history is never destroyed.
- **Full-Text Search & Diff:** Stored `tsvector` GIN index with `plainto_tsquery`, `ts_rank` ordering, `ts_headline` `<mark>` snippet highlighting, and LCS line-level revision diffs.
- **Optional Platform Integrations (`GET /integrations`):** Gracefully degrades when unbound or forbidden (`available: false`, never HTTP 500) across:
  - **Worksuite** (`worksuite.railgrid.ai`) — direct export via virtual `documentlibraries/default/create-document` with HTTP `200` `previewMarkdown` + **Publish with your session**, **Copy Markdown**, and **Download `.md`** fallbacks.
  - **Code** (`code.railgrid.ai`) — repository & pull request counts.
  - **Planner** (`planner.providers.railgrid.ai`) — board & issue counts.
  - **Agents** (`agents.ai.railgrid.ai`) — powers the slide-over **Knowledge Copilot** (`<AgentThread>`).
  - **Companion `ctx.fetch` (`runbooks.samples.railgrid.ai`)** — correlates operational runbooks directly alongside wiki pages.
- **Embedded Skill & MCP Tools:** Bundles `skills/wiki-knowledge/SKILL.md` (`tags: [wiki, docs, knowledge, handbook]`) via `Addon.Skills`, publishes `viewState.skillTags` (`['wiki', 'docs']`, gated by `ctx.viewStateSkillTags`), and exposes 9 RBAC-checked MCP tools (`get_integrations`, `search_wiki`, `get_wiki_page`, `list_spaces`, `create_wiki_page`, `save_wiki_revision`, `publish_wiki_page`, `get_page_revisions`, `export_page_to_worksuite`).
- **Formula-Safe Exports:** RFC 4180 CSV export neutralizing leading `=`, `+`, `-`, `@`, `\t`, `\r`, `\n`, and whitespace-prefixed formulas, plus Markdown `.md` export.
- **Multi-Tenant Isolation:** Workspace-scoped queries plus PostgreSQL **forced Row-Level Security** (`USING` + `WITH CHECK`) and finalizer cleanup (`wiki.samples.railgrid.ai/revisions`).

## Quick Verification

```bash
# Vet and run Go race tests against PostgreSQL 16 (including forced non-superuser RLS)
GOWORK=off go vet ./...
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_wiki?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...

# Run portal unit tests, TypeScript check, and production bundle
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```

See [SPEC.md](SPEC.md) for the full API, schema, verb, endpoint, and MCP tool specification.

## Disclaimer

This is a community-maintained add-on under `railgrid/addon-samples` and is not affiliated with, endorsed by, or sponsored by Notion, Atlassian (Confluence), GitBook, or Railgrid Inc.
