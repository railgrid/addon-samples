# SPEC: `addon-feedback-board`

`addon-feedback-board` is a standalone, self-hosted, open-source Railgrid add-on that replaces Canny, Productboard, and Featurebase with **zero external SaaS keys**. Everything runs inside a single Go binary backed by kcp workspace CRDs, Postgres with row-level security (RLS), watch-driven multicluster reconcilers, HTTP verbs, read endpoints, MCP tools, and an embedded Violet Circuit Console UI.

## Identity

- **Module:** `github.com/railgrid/addon-samples/addons/feedback-board`
- **Add-on name:** `feedback-board`
- **API group:** `feedback.samples.railgrid.ai/v1alpha1`
- **Finalizer:** `feedback.samples.railgrid.ai/data`

## Custom Resource Definitions (cluster-scoped)

### `FeedbackBoard` (`feedbackboards`)
- **Spec:** `displayName`, `slug`, `description`, `category`, `defaultStatus` (`under-review|planned|in-progress|shipped|closed`)
- **Status:** `requestCount`, `totalVotes`, `totalImpactCents`, `observedGeneration`, `conditions`

### `FeatureRequest` (`featurerequests`)
- **Spec:** `boardRef`, `title`, `description`, `status` (`under-review|planned|in-progress|shipped|closed`), `category`, `targetQuarter`, `authorEmail`, `authorName`, `tags`
- **Status:** `voteCount`, `commentCount`, `impactARRCents`, `priorityScore`, `observedGeneration`, `conditions`

### `ChangelogEntry` (`changelogentries`)
- **Spec:** `title`, `summary`, `category` (`feature|improvement|fix`), `publishedAt`, `linkedRequests`
- **Status:** `observedGeneration`, `conditions`

## Database Schema (Postgres + RLS)

Every table carries a `workspace` column scoped via `database.Workspace` (`$1`) and protected by Postgres row-level security (`ENABLE ROW LEVEL SECURITY`, `FORCE ROW LEVEL SECURITY`, and `WITH CHECK` policies managed by `sdk/database`).

- `feedback_votes`: `(workspace, request_uid, request_name, voter_id, voter_email, account_name, arr_cents CHECK (arr_cents >= 0), created_at)` — `PRIMARY KEY (workspace, request_uid, voter_id)` for strict deduplicated voting.
- `feedback_comments`: `(workspace, request_uid, request_name, id, author, is_official DEFAULT false, body, created_at)` — `PRIMARY KEY (workspace, id)`, indexed on `(workspace, request_uid, created_at ASC)`.

When a `FeatureRequest` is deleted, the `feedback.samples.railgrid.ai/data` finalizer removes all of its votes and comments atomically before releasing the object.

## Priority Scoring Formula

```text
priorityScore = votes * 10 + sqrt(impactARRCents / 100000) * 5
```

Formatted to one decimal place (e.g., `142.4`). Balances customer vote breadth with ARR dollar impact without letting a single whale account drown out broad demand.

## Reconcilers (`controllers/`)

Watch-driven multicluster reconcilers (no goroutine loops or tickers):
- `FeatureRequestReconciler`: manages finalizer lifecycle, computes `voteCount`, `commentCount`, `impactARRCents`, and `priorityScore`, updates `status` + `Ready` condition.
- `FeedbackBoardReconciler`: watches `FeedbackBoard` and `FeatureRequest` (via `mchandler.ForCluster` preserving `clusterName`), aggregates `requestCount`, `totalVotes`, and `totalImpactCents`.
- `ChangelogEntryReconciler`: validates category/title and maintains `observedGeneration` and `Ready` condition.

## Verbs (`verbs.go`, all enforce `call.Allowed` & `addon.Input`)

- `POST .../featurerequests/<name>/vote` — idempotent upsert of a voter's ARR-weighted vote
- `POST .../featurerequests/<name>/unvote` — removes the caller's (or specified `voterId`'s) vote
- `POST .../featurerequests/<name>/comment` — adds a threaded comment (`isOfficial` flag for team replies)
- `POST .../featurerequests/<name>/transition` — transitions status (`under-review|planned|in-progress|shipped|closed`) and optional `targetQuarter`

## Backend Endpoints (`backend.go`, all enforce `call.Allowed`)

- `GET .../leaderboard?board=&status=&sort=priority|votes|impact|newest&q=`
- `GET .../roadmap`
- `GET .../comments?requestUID=&request=`
- `GET .../votes?requestUID=&request=`

## MCP Tools (`tools.go`, all enforce `call.Allowed`)

- `list_feature_requests`
- `get_request_detail`
- `submit_feature_request`
- `cast_vote`
- `add_comment`
- `transition_request`
- `get_roadmap_summary`

## Console UI (`portal/`)

Built on Railgrid's Violet Circuit light-default design system (`ui-guide.md`):
- `LeaderboardView.vue` — KPI cards, filter/sort bar, ARR-weighted priority leaderboard with 1-click upvote buttons, New Request modal, and idempotent 1-click **Seed Demo Workspace**.
- `RoadmapView.vue` — 3-column `Planned` / `In Progress` / `Shipped` Kanban plus `Changelog` tab with create modal.
- `RequestDetailView.vue` — voter ARR breakdown, upvote toggle, threaded comments with Official Team badge, and status/quarter transition controls.
- `BoardsView.vue` — create, inspect, and delete `FeedbackBoard` resources.
