# addon-changelog

![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)
![SaaS Killer](https://img.shields.io/badge/SaaS_Killer-LaunchNotes_%2F_Headway_%2F_Beamer-067246)
![Zero External Keys](https://img.shields.io/badge/External_Keys-Zero-1d4ed8)
![License](https://img.shields.io/badge/License-Apache_2.0-565975)

Standalone product changelog and release notes add-on for [Railgrid](https://github.com/railgrid/railgrid) — replacing LaunchNotes, Headway, and Beamer with workspace-isolated CRDs, PostgreSQL forced RLS, Code PR → Release Note drafting, Worksuite Launch Announcements, adoption SVG charts, formula-safe CSV/Markdown export, native RSS/Atom feeds, emoji reactions, subscribers, MCP tools, and an embedded `release-comms` AI skill.

> **Disclaimer:** `addon-changelog` is an independent community-maintained Railgrid add-on and is not affiliated with, endorsed by, or sponsored by LaunchNotes, Headway, or Beamer.

## Features

- **CRDs (`changelog.samples.railgrid.ai/v1alpha1`):** Cluster-scoped `ProductArea` and `ReleaseNote` resources with reconciler-maintained status counters and finalizer cleanup.
- **Engagement Database (Postgres + Forced RLS):** `changelog_subscribers`, `changelog_reactions`, and `changelog_views` strictly isolated per workspace with `FORCE ROW LEVEL SECURITY` and `WITH CHECK` policies.
- **Optional Platform Integrations (`Uses` + `Spec.Requires` optional):**
  - **Code (`code.railgrid.ai`):** Lists repositories and pull requests to auto-draft categorized `ReleaseNote` entries from merged PRs.
  - **Factory (`factory.providers.railgrid.ai`):** Probes connected pipelines and work items.
  - **Worksuite (`worksuite.railgrid.ai`):** Calls virtual `documentlibraries/default/create-document` directly to publish Launch Announcement Documents; degrades cleanly with HTTP `200` `previewMarkdown` + **"Publish with your session"** fallback, Copy, and `.md` download.
  - **Agents (`agents.ai.railgrid.ai`):** Powers the slide-over **Release Comms Copilot** (`<AgentThread>`) pre-seeded with the embedded `skills/release-comms/SKILL.md` playbook (`tags: [changelog, releases, product, comms]`).
- **Companion Cross-Addon Signals (`ctx.fetch`):** Correlates `feedback-board` (`feedback.samples.railgrid.ai`) requests and `experiments` (`experiments.samples.railgrid.ai`) tests directly on feed cards and release detail sidebars.
- **Console UI (`portal/`):**
  - **Connected Apps bar:** Live status and singular/plural counts across Code, Factory, Worksuite, Agents, Feedback, and Experiments.
  - **Feed:** Month-grouped LaunchNotes-style release feed, 4 KPI cards, **Draft from PRs** picker modal, formula-safe RFC 4180 CSV & Markdown digest export, search & category/area/state filters, sanitized Markdown (`marked` + `DOMPurify`), interactive reaction pills, RSS/Atom copy, and correlated platform badges.
  - **Release Detail:** Full article view, **Publish Announcement → Worksuite**, **Pull PRs** (append PR highlights), **Ask AI** slide-over copilot, Markdown export, connected context sidebar, Publish/Unpublish/Pin/Edit/Delete actions, automatic view recording, and reaction bar.
  - **Engagement:** 14-day views & reactions SVG trend chart, Release Category Mix bars, Reader Sentiment breakdown, Subscriber Adoption by Product Area bars, formula-safe CSV export, Top Releases leaderboard, Subscribers table + quick subscribe form, and Product Areas management.
- **API & MCP:**
  - **6 POST-only verbs:** `publish`, `unpublish`, `react`, `record-view`, `publish-announcement-doc`, `subscribe`.
  - **4 GET-only endpoints:** `/integrations`, `/overview`, `/feed` (JSON/RSS/Atom), `/engagement`.
  - **11 MCP tools:** `list_release_notes`, `get_release_note`, `create_release_note`, `publish_release_note`, `react_to_release`, `list_product_areas`, `get_changelog_engagement`, `get_integrations`, `list_workspace_prs`, `draft_release_from_prs`, `publish_announcement_doc`.

See [SPEC.md](SPEC.md) for the full contract.

## Development

```sh
GOWORK=off make generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Run database and forced-RLS tests against Postgres:

```sh
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_changelog?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...
```

Portal checks:

```sh
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```
