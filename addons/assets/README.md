# addon-assets

Wholesale standalone **hardware & SaaS license asset inventory** native Railgrid add-on (`assets.samples.railgrid.ai/v1alpha1`). Zero external SaaS credentials or integrations.

## Capabilities

- **Cluster-scoped CRDs** (exact integer math — zero floats):
  - `AssetCategory`: classification (`hardware`, `saas_license`, `cloud_device`, `peripheral`), straight-line depreciation life (`0..120` months), maintenance audit intervals, and rolled-up counts/values.
  - `Asset`: inventory tag, vendor, serial/contract ID, location, purchase & warranty/renewal dates, acquisition price & recurring monthly cost (exact integer cents), seat pool capacity, lifecycle state (`in_stock`, `assigned`, `maintenance`, `retired`), book value, and warranty flags.
- **Postgres ledger with forced Row-Level Security**:
  - `asset_assignments`: checkout/return & SaaS seat assignment ledger guarded by per-`(workspace, asset_uid)` Postgres advisory locks so concurrent checkouts cannot oversubscribe seats.
  - `asset_maintenance`: repair, inspection, firmware, renewal, and incident log.
- **Verbs** (all POST `{"input": ...}`): `checkout`, `checkin`, `log-maintenance`, `set-state`.
- **Endpoints**:
  - `GET .../overview` — KPIs, category breakdown, inventory summaries, and attention alerts.
  - `GET .../asset-detail/<name>[?format=csv]` — full metadata, assignments, maintenance history, and computed metrics.
  - `GET .../licenses[?alerts=true]` — SaaS seat utilization, cost per seat, upcoming renewals, and categories.
  - `GET .../export` — RFC-4180 CSV inventory export with formula-injection neutralization.
- **MCP tools**: `list_assets`, `get_asset_detail`, `checkout_asset`, `checkin_asset`, `log_asset_maintenance`, `get_license_utilization`, `get_warranty_alerts`.
- **Portal UI** (`<railgrid-addon-assets>`): Inventory overview with search/filters/Seed Demo/CSV export, rich Asset Detail view with verb modals, and Licenses & Warranties dashboard with category management.

## Verification

```sh
make generate
make verify-generate
RAILGRID_TEST_POSTGRES_URL='postgres://postgres:postgres@127.0.0.1:5439/addon_assets?sslmode=disable' go test -race ./...
cd portal && npm ci --no-audit --no-fund && npm test && npm run build
```
