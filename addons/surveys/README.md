# addon-surveys

![Railgrid](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)
![SaaS Killer](https://img.shields.io/badge/Category-SaaS%20Killer-067246)
![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-0ea5e9)
![License](https://img.shields.io/badge/License-Apache%202.0-blue)

Standalone NPS, CSAT, and CES surveys, campaigns, verbatim feedback tagging, and RFC-4180 CSV exports for Railgrid workspaces — replacing Delighted, Qualtrics, and CultureAmp with **zero external SaaS keys**.

## Features

- **Exact Scoring Math:** NPS (`0–10` → `-100..100`), CSAT (`1–5` → `0..100%`), and CES (`1–7` → `0..100%`) with rounded integer accuracy.
- **Workspace-Isolated PostgreSQL:** Forced Row-Level Security (`relrowsecurity` + `relforcerowsecurity` + `WITH CHECK`) with finalizer-based cleanup on survey deletion.
- **Full Console UI:** KPI overview, 1-click Demo Workspace seeding (3 surveys, 2 campaigns, 18 responses), score hero card, exact score distribution histogram, 14-day trend chart, segment breakdown table, clickable theme tags, interactive response recording, inline verbatim tagging, CSV export, and campaign manager.
- **MCP Ready:** 7 authorized MCP tools (`list_surveys`, `get_survey_score`, `create_survey`, `launch_survey`, `record_survey_response`, `list_verbatim_feedback`, `list_campaigns`).

## Development

```bash
make generate
make build
make vet
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_surveys?sslmode=disable" go test -race -count=1 -v ./...
cd portal && npm test && npm run build
```

See [SPEC.md](SPEC.md) for full CRD, database, verb, endpoint, and MCP specifications.

## Disclaimer

This community-maintained add-on is not affiliated with, endorsed by, or sponsored by Delighted, Qualtrics, CultureAmp, or Railgrid Inc. Licensed under the [Apache License 2.0](../../LICENSE).
