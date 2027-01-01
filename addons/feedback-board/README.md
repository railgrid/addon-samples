# addon-feedback-board

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on%20v0.4.35-6b48e8)](https://github.com/railgrid/railgrid)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-Canny%20%2F%20Productboard%20%2F%20Featurebase-067246)](./SPEC.md)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](./LICENSE)

A standalone, self-hosted **Railgrid add-on** that replaces Canny, Productboard, and Featurebase with **zero external SaaS keys**. Built with Kubernetes-native CRDs in kcp, Postgres with forced row-level security, watch-driven reconcilers, RBAC-checked verbs and endpoints, MCP tools, an embedded `feedback-triage` Agent Skill, deep Railgrid platform integrations, and a Violet Circuit Console UI.

## What's Included

- **CRDs (`feedback.samples.railgrid.ai/v1alpha1`):** `FeedbackBoard`, `FeatureRequest`, and `ChangelogEntry` (cluster-scoped).
- **Postgres + Forced RLS:** Deduplicated `feedback_votes` (with `arr_cents >= 0`) and threaded `feedback_comments` (with `is_official`), strictly workspace-isolated with `ENABLE` + `FORCE` + `WITH CHECK` RLS and finalizer cleanup.
- **ARR-Weighted Priority Scoring:** `votes * 10 + sqrt(impactARRCents / 100000) * 5`, live-enriched with **CRM Accounts** (`crm.samples.railgrid.ai`) when bound.
- **Optional Platform Integrations (`Spec.Requires` all `Optional: true`):**
  - **Worksuite (`worksuite.railgrid.ai`):** 1-click **Generate PRD → Worksuite** via virtual `documentlibraries/default/create-document` (with **Publish with your session**, **Copy Markdown**, and **Download `.md`** fallback).
  - **Factory (`factory.providers.railgrid.ai`):** 1-click **Promote to Factory (`Draft` only)** — strictly enforces `spec.state: "Draft"` (never `"Active"`) and returns copyable YAML/JSON manifests on schema lag or when unbound.
  - **Planner (`planner.providers.railgrid.ai`):** Surfaces linked engineering issues matching request slugs/tags.
  - **Code (`code.railgrid.ai`):** Surfaces linked pull requests matching request slugs/branches.
  - **Agents (`agents.ai.railgrid.ai`):** Powers the right slide-over `<AgentThread>` **Product Strategist Copilot** seeded with the embedded `feedback-triage` skill (`tags: [feedback, product, roadmap]`).
- **Companion Cross-Addon Enrichment (`ctx.fetch`):**
  - **CRM (`addon-crm`):** Matches voter emails/domains/account names to live CRM Accounts to compute live ARR-weighted priority and show `Enterprise` tier badges.
  - **Experiments (`addon-experiments`):** Surfaces active/shipped A/B tests matching feature request slugs and tags.
- **Verbs (`featurerequests/{name}/<verb>`):** `vote`, `unvote`, `comment`, `transition`, `create-prd-doc`, and `promote-to-factory`.
- **Read Endpoints:** `leaderboard` (with category & status impact breakdowns), `roadmap`, `comments`, `votes`, and RBAC-gated `integrations`.
- **MCP Tools:** `list_feature_requests`, `get_request_detail`, `submit_feature_request`, `cast_vote`, `add_comment`, `transition_request`, `get_roadmap_summary`, `get_integrations`, `create_prd_doc`, and `promote_to_factory`.
- **Console Pages (Violet Circuit):**
  - **Leaderboard:** Connected Apps bar, Executive KPI strip (`tabular-nums`), interactive **Impact & Category SVG Chart**, filter chips, ARR-weighted priority + Enterprise/Experiment badges, formula-safe **Export CSV**, and slide-over **Product Strategist**.
  - **Roadmap & Changelog:** 3-column Kanban (`Planned` / `In Progress` / `Shipped`) with column ARR totals and quick move controls, plus Changelog publisher.
  - **Request Detail:** Live CRM voter ARR breakdown, linked Experiments/Code PRs/Planner Issues, Worksuite PRD modal, Draft-only Factory promotion modal, discussion thread, and slide-over **Product Strategist**.
  - **Boards:** Product area management with rolled-up request, vote, and ARR totals.

## Development

```sh
GOWORK=off make generate        # regenerate deepcopy & CRDs
GOWORK=off make build           # build portal/dist/main.js + bin/addon
GOWORK=off make test            # run Vitest + Go unit tests
GOWORK=off make postgres        # start local Postgres for DB tests
GOWORK=off make test-database   # run Go tests with Postgres + RLS verification
GOWORK=off make verify-generate # ensure generated files are up to date
```

## Disclaimer & License

Licensed under the **Apache License 2.0** (see [LICENSE](./LICENSE)). This project is provided "as is", without warranty of any kind, express or implied. It is an independent Railgrid reference add-on and is not affiliated with or endorsed by Canny, Productboard, or Featurebase.
