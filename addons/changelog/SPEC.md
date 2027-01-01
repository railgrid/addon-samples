# addon-changelog Specification

**Add-on name:** `changelog`  
**API Group / Version:** `changelog.samples.railgrid.ai/v1alpha1`  
**Purpose:** Standalone product changelog, release notes feed, reactions, subscribers, RSS/Atom syndication, and engagement analytics — replacing LaunchNotes, Headway, and Beamer with zero external SaaS keys.

## Custom Resources (Cluster-scoped)

### `ProductArea` (`productareas`)
- **Spec:** `displayName`, `description`, `owner`, `colorToken` (`accent` | `success` | `warning` | `danger` | `info`), `tags` (`[]string`).
- **Status:** `releaseCount`, `publishedCount`, `subscriberCount` (direct active + wildcard `*`), `observedGeneration`, `conditions`.

### `ReleaseNote` (`releasenotes`)
- **Spec:** `title`, `summary`, `bodyMarkdown`, `category` (`new` | `improvement` | `fix` | `security` | `breaking`), `version`, `productAreaRef`, `author`, `state` (`draft` | `published` | `archived`), `publishedAt`, `pinned`, `audience` (`public` | `internal` | `beta`), `tags` (`[]string`).
- **Status:** `viewCount`, `reactionCount`, `observedGeneration`, `conditions`.

## PostgreSQL Schema (`migrations/0001_create_changelog.sql`)

All three tables include `workspace text NOT NULL` and are automatically protected with `ENABLE ROW LEVEL SECURITY`, `FORCE ROW LEVEL SECURITY`, and the `railgrid_workspace` policy (`USING` and `WITH CHECK` on `current_setting('railgrid.workspace', true)`):

- `changelog_subscribers` — PK `(workspace, id)`, `UNIQUE (workspace, email, product_area_ref)` (`'*'` = all areas).
- `changelog_reactions` — PK `(workspace, id)`, `UNIQUE (workspace, release_uid, actor, emoji)`, CHECK on `emoji IN ('rocket','heart','celebrate','eyes','thumbsup')`.
- `changelog_views` — PK `(workspace, id)`, CHECK on `source IN ('console','feed','mcp','widget')`, indexed by `(workspace, release_uid, viewed_at DESC)`.

## Reconcilers

- `ReleaseNoteReconciler` — holds finalizer `changelog.samples.railgrid.ai/engagement`, purges `changelog_reactions` and `changelog_views` before release, reconciles `viewCount`, `reactionCount`, `observedGeneration`, and `Ready`.
- `ProductAreaReconciler` — watches `ProductArea` and `ReleaseNote` (mapped by `spec.productAreaRef`), reconciles `releaseCount`, `publishedCount`, `subscriberCount`, `observedGeneration`, and `Ready`.

## Verbs (POST-only, `call.Allowed`, `{"input": ...}`)

- `releasenotes/{name}/publish`
- `releasenotes/{name}/unpublish`
- `releasenotes/{name}/react`
- `releasenotes/{name}/record-view`
- `productareas/{name}/subscribe`

## Read Endpoints (GET-only, `call.Allowed`)

- `/overview` — workspace KPIs, category & reaction totals, area summaries.
- `/feed` — filtered chronological feed (`json` default, `rss`, or `atom`).
- `/engagement` — 14-day view/reaction trend series, top releases leaderboard, subscriber list.

## MCP Tools (`call.Allowed`)

- `list_release_notes`
- `get_release_note`
- `create_release_note`
- `publish_release_note`
- `react_to_release`
- `list_product_areas`
- `get_changelog_engagement`
