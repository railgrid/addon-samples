# addon-timeoff

Standalone native Railgrid add-on for **PTO, leave balances, approval workflows, immutable balance ledger, and team OOO calendar** (`timeoff.samples.railgrid.ai/v1alpha1`). Zero external SaaS credentials or integrations.

## Resources & Architecture

- **Cluster-scoped CRDs** (exact integer hours only — zero floats):
  - `LeavePolicy` (`leavepolicies`): accrual allowance, carryover cap, max negative hours, approval workflow, min notice days, and excluded `YYYY-MM-DD` company holidays.
  - `EmployeeBalance` (`employeebalances`): employee metadata, department, policy binding, starting/accrued hours, and derived live status (`availableHours = starting + accrued + adjusted - used - pending`).
- **Postgres Schema with Forced RLS** (`migrations/0001_create_timeoff.sql`):
  - `leave_requests`: workflow requests with date-order and positive-hour constraints.
  - `leave_ledger`: immutable append-only audit ledger (`accrual`, `usage`, `refund`, `adjustment`, `carryover`).
- **Verbs** on `EmployeeBalance` (`POST {"input": ...}`, RBAC via `call.Allowed`):
  - `request-leave`, `decide-leave`, `cancel-leave`, `adjust-balance`
- **Endpoints** (`GET`, RBAC via `call.Allowed`):
  - `/overview`, `/employee-detail/<name>`, `/calendar`, `/export` (RFC-4180 CSV with CWE-1236 formula neutralization)
- **MCP Tools** (7 tools, all RBAC-checked):
  - `list_leave_policies`, `get_employee_balance`, `request_time_off`, `decide_leave_request`, `get_team_ooo_calendar`, `list_pending_approvals`, `adjust_leave_balance`
- **Portal Routes** (`<railgrid-addon-timeoff>`):
  - `timeoff` — Overview KPIs, pending approvals queue, employee balances ledger, Seed Demo, Export CSV, modals
  - `employees/<name>` — Employee balance breakdown, policy details, requests, immutable ledger
  - `calendar` — Multi-week horizontal team OOO timeline, department overlap conflict detection, policy cards

## Checks

```sh
make generate
make verify-generate
RAILGRID_TEST_POSTGRES_URL='postgres://postgres:postgres@127.0.0.1:5439/addon_timeoff?sslmode=disable' go test -race ./...
cd portal && npm ci && npm test && npm run build
```
