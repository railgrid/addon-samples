# addon-go-links Specification

## Identity
- **Add-on name:** `go-links`
- **API group / version:** `golinks.samples.railgrid.ai/v1alpha1`
- **Element tag:** `railgrid-addon-go-links` (Vite lib `RailgridAddonGoLinks`)
- **External SaaS keys:** None

## CRDs (Cluster-Scoped)
1. **`LinkCollection` (`linkcollections`)**
   - `spec`: `displayName`, `description`, `owner`, `icon`, `tags`
   - `status`: `linkCount`, `activeCount`, `totalClicks`, `observedGeneration`, `conditions`
2. **`ShortLink` (`shortlinks`)**
   - `spec`: `slug`, `targetURL`, `title`, `description`, `collectionRef`, `owner`, `tags`, `archived`, `expiresAt`, `pinned`
   - `status`: `clickCount`, `uniqueActors`, `lastClickedAt`, `expired`, `observedGeneration`, `conditions`

## PostgreSQL Schema (`migrations/0001_create_golinks.sql`)
- **`golink_clicks`**: `(workspace, id)` PK, `link_uid`, `link_name`, `slug`, `actor`, `referrer`, `source` (`console` | `mcp` | `api` | `redirect`), `user_agent_group` (`desktop` | `mobile` | `cli` | `bot` | `unknown`), `clicked_at`.
- Indexes: `(workspace, link_uid, clicked_at DESC)`, `(workspace, clicked_at DESC)`, `(workspace, slug, clicked_at DESC)`.
- Row-level security (`ENABLE` + `FORCE` + `WITH CHECK`) is automatically applied by Railgrid's `sdk/database` to every table containing a `workspace` column.

## Reconcilers
- **`ShortLinkReconciler`**: holds finalizer `golinks.samples.railgrid.ai/clicks` to delete `golink_clicks` rows before releasing deleted links; validates slug & target URL safety; syncs `clickCount`, `uniqueActors`, `lastClickedAt`, `expired`, `observedGeneration`, and `Ready`.
- **`LinkCollectionReconciler`**: watches `LinkCollection` and `ShortLink` to aggregate `linkCount`, `activeCount`, and `totalClicks`.

## Verbs (POST-only, `call.Allowed`, `{"input": ...}`)
- `POST /apis/golinks.samples.railgrid.ai/v1alpha1/shortlinks/<name>/record-click` (returns `409` on archived/expired)
- `POST /apis/golinks.samples.railgrid.ai/v1alpha1/shortlinks/<name>/archive`
- `POST /apis/golinks.samples.railgrid.ai/v1alpha1/shortlinks/<name>/pin`

## Read Endpoints (GET-only, `call.Allowed`)
- `GET /apis/golinks.samples.railgrid.ai/v1alpha1/overview`
- `GET /apis/golinks.samples.railgrid.ai/v1alpha1/resolve?slug=<slug>` (`404` missing, `410` archived/expired)
- `GET /apis/golinks.samples.railgrid.ai/v1alpha1/analytics?link=<name>&days=14`

## MCP Tools (`call.Allowed`)
- `list_go_links`
- `resolve_go_link`
- `create_go_link`
- `record_go_link_click`
- `archive_go_link`
- `get_link_analytics`
- `list_collections`

## URL & Slug Safety
- Slugs are normalized lowercase (`^[a-z0-9][a-z0-9-]*$`, max 64 chars) with optional leading `go/` stripped.
- Target URLs must parse to `http://` or `https://` with a non-empty host; `javascript:`, `data:`, `vbscript:`, `file:`, relative paths, and control characters are rejected.
