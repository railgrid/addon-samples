# addon-analytics

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

Product analytics reference add-on for Railgrid (`analytics.samples.railgrid.ai/v1alpha1`) supporting mock, PostHog, and Mixpanel sources, recurring trend/funnel/retention insights, workspace-scoped Postgres snapshots, an interactive Console Query Builder, and MCP tools for workspace assistants.

> *Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

## Capabilities

- **Cluster-scoped CRDs:** `AnalyticsSource` (`analyticssources`) and `SavedInsight` (`savedinsights`).
- **Providers:** deterministic `mock` SaaS analytics plus real `posthog` and `mixpanel` REST API clients with injectable base URLs and secret-backed API tokens (`default/<secretRef>`, labeled `railgrid.ai/owner=analytics`).
- **Workspace-scoped Postgres snapshots:** `migrations/0001_create_insight_snapshots.sql` accessed through `db.Workspace`, cleaned up automatically by finalizer on `SavedInsight` deletion.
- **Verbs:**
  - `POST analyticssources/<name>/run-query` (`ReadOnly: true`)
  - `POST savedinsights/<name>/refresh`
- **Backend Endpoints:**
  - `GET /snapshots?insight=<uid>&limit=30`
  - `GET /summary`
- **MCP Tools:** `run_analytics_query`, `list_insights_summary`, `refresh_insight` (all RBAC-checked via `call.Allowed`).
- **Console UI (`portal/`):** **Insights** overview (KPI cards, interactive Query Builder, 1-click Demo seeding, Ask the assistant) and **Sources** management with `SavedInsight` snapshot history.

See [SPEC.md](SPEC.md) for the full specification.

## Development

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

Database integration tests run when `RAILGRID_TEST_POSTGRES_URL` is set (`make postgres && make test-database`) and skip cleanly otherwise.
