# `addon-wiki` Technical Specification

## Identity
- **Add-on name:** `wiki`
- **Module:** `github.com/railgrid/addon-samples/addons/wiki`
- **API Group / Version:** `wiki.samples.railgrid.ai/v1alpha1`
- **Custom Element:** `<railgrid-addon-wiki>` (Vite lib `RailgridAddonWiki`)
- **Finalizer:** `wiki.samples.railgrid.ai/revisions`

## Custom Resource Definitions (Cluster-Scoped)

### `Space` (`spaces`)
| Field | Type | Notes |
| --- | --- | --- |
| `spec.displayName` | `string` | Required, 1–120 chars |
| `spec.description` | `string` | Optional, max 500 chars |
| `spec.owner` | `string` | Optional, max 128 chars |
| `spec.visibility` | `workspace \| public \| restricted` | Default `workspace` |
| `spec.tags` | `[]string` | Optional, max 20 items |
| `status.pageCount` | `int32` | Aggregated by `SpaceReconciler` |
| `status.publishedCount` | `int32` | Published pages in this space |
| `status.totalViews` | `int64` | Cumulative view count across pages |
| `status.observedGeneration` | `int64` | Reconciled generation |
| `status.conditions` | `[]metav1.Condition` | `Ready` condition |

### `DocPage` (`docpages`)
| Field | Type | Notes |
| --- | --- | --- |
| `spec.title` | `string` | Required, 1–200 chars |
| `spec.spaceRef` | `string` | Required `Space.metadata.name` |
| `spec.parentPageRef` | `string` | Optional parent `DocPage` for tree hierarchy |
| `spec.summary` | `string` | Optional, max 500 chars |
| `spec.bodyMarkdown` | `string` | Latest Markdown body |
| `spec.author` | `string` | Optional original author |
| `spec.state` | `draft \| published \| archived` | Default `draft` |
| `spec.tags` | `[]string` | Optional, max 20 items |
| `spec.pinned` | `bool` | Highlights page in overview |
| `spec.lastPublishedAt` | `*metav1.Time` | Set by `publish` verb |
| `status.revisionCount` | `int32` | Total immutable revisions |
| `status.currentVersion` | `int32` | Latest version number |
| `status.viewCount` | `int64` | Total recorded views |
| `status.lastEditedBy` | `string` | Editor of latest revision |
| `status.lastEditedAt` | `*metav1.Time` | Timestamp of latest revision |
| `status.observedGeneration` | `int64` | Reconciled generation |
| `status.conditions` | `[]metav1.Condition` | `Ready` condition |

## PostgreSQL Schema (`migrations/0001_create_wiki.sql`)

Both tables include `workspace text NOT NULL`. `github.com/railgrid/railgrid/pkg/addons/sdk/database` automatically enables `ROW LEVEL SECURITY`, `FORCE ROW LEVEL SECURITY`, and enforces `USING`/`WITH CHECK` policies comparing `workspace = current_setting('railgrid.workspace', true)`.

- **`wiki_revisions`**: `(workspace, id)` PK, `page_uid`, `page_name`, `space_ref`, `version` (unique per `(workspace, page_uid)`), `title`, `body_markdown`, `summary`, `change_note`, `editor`, `search_tsv` (stored generated English `tsvector` with GIN index), `created_at`.
- **`wiki_page_views`**: `(workspace, id)` PK, `page_uid`, `page_name`, `viewer`, `source` (`console | search | mcp`), `viewed_at`.

## Verbs (POST-only, `{"input": ...}` envelope, RBAC via `call.Allowed`)
- `docpages/<name>/save-revision`: Appends an immutable revision under a `(workspace, page_uid)` advisory lock and updates `DocPage` spec.
- `docpages/<name>/publish`: Sets `state=published`, stamps `lastPublishedAt`, and seeds v1 if none exists.
- `docpages/<name>/revert-revision`: Appends a **new** revision copying an earlier version's title/summary/body without destroying history.
- `docpages/<name>/archive`: Sets or toggles `archived` state.
- `docpages/<name>/record-view`: Records a view event (`console | search | mcp`).

## Read Endpoints (GET-only, RBAC via `call.Allowed`)
- `GET /overview`: Workspace KPIs, space summaries, recent edits, and pinned pages.
- `GET /search?q=<query>&space=<ref>&limit=25`: PostgreSQL `tsvector` full-text search over latest revisions with `ts_rank` ordering and `ts_headline` `<mark>` snippets.
- `GET /revisions?page=<name>&versionA=<v1>&versionB=<v2>&limit=50`: Ordered immutable revision history plus optional line-level LCS diff.

## MCP Tools (RBAC via `call.Allowed`)
- `search_wiki`
- `get_wiki_page`
- `list_spaces`
- `create_wiki_page`
- `save_wiki_revision`
- `publish_wiki_page`
- `get_page_revisions`

## Security & Isolation
- Every SQL statement runs through `db.Workspace(call.Cluster)` binding `$1` to the workspace logical cluster.
- All user-generated Markdown and search snippets are sanitized via `DOMPurify` before rendering.
- `DocPageReconciler` holds finalizer `wiki.samples.railgrid.ai/revisions` and deletes all `wiki_revisions` and `wiki_page_views` rows before allowing deleted pages to finalize.
