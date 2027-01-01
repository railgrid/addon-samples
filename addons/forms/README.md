# addon-forms

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8?style=flat-square)](https://github.com/railgrid/railgrid)
[![SaaS Killer](https://img.shields.io/badge/SaaS%20Killer-Typeform%20%7C%20Tally%20%7C%20Jotform-067246?style=flat-square)](#)
[![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-14152a?style=flat-square)](#)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-565975?style=flat-square)](../../LICENSE)

Self-hosted interactive forms, conditional logic, submissions, analytics, and RFC-4180 CSV export for [Railgrid](https://github.com/railgrid/railgrid) workspaces — a wholesale replacement for Typeform, Tally, and Jotform with **zero external SaaS keys**.

## What It Includes

- **Custom Resource (`forms.samples.railgrid.ai/v1alpha1`):** Cluster-scoped `Form` objects with 7 field types (`text`, `textarea`, `email`, `number`, `select`, `boolean`, `rating`), conditional visibility (`showIfField` / `showIfEquals`), and rolled-up submission status.
- **PostgreSQL Storage + RLS:** `form_submissions` table scoped strictly by `database.Workspace` (`$1`), enforced with PostgreSQL Row-Level Security and cleaned up automatically by the `forms.samples.railgrid.ai/submissions` finalizer on form deletion.
- **Verbs (`addon.Input` envelopes):** `forms/submit`, `forms/publish`, `forms/close`, `forms/delete-submission`.
- **Backend Endpoints (`GET`):** `overview`, `submissions`, `analytics`, `export`.
- **MCP Tools:** `list_forms`, `get_form_schema`, `create_form`, `submit_form`, `get_form_analytics`, `list_submissions`, `export_submissions_csv`.
- **Console Micro-Frontend (`portal/`):** KPI dashboard, form builder modal, idempotent **Seed Demo Workspace** (Customer Onboarding Survey, Security Intake Request, Product NPS Pulse), interactive live form runner, searchable submissions table, visual analytics charts, CSV download, and schema editor.

See [SPEC.md](SPEC.md) for the full contract.

## Development

```sh
GOWORK=off make generate        # Regenerate deepcopy and CRDs from apis/
GOWORK=off make build           # Build portal/dist/main.js and bin/addon
GOWORK=off make test            # Run Vitest portal tests and Go unit tests
GOWORK=off go vet ./...         # Static checks
GOWORK=off make verify-generate # Ensure generated manifests match types
```

Run the real PostgreSQL integration & RLS tests:

```sh
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_forms?sslmode=disable" \
  GOWORK=off go test -race -count=1 -v ./...
```

## License & Disclaimer

Licensed under the **Apache License, Version 2.0**. See [LICENSE](../../LICENSE) for full terms.

This reference add-on is provided as-is under the Apache 2.0 license with no warranty. It is an independent Railgrid community add-on and is not affiliated with, endorsed by, or sponsored by Typeform, Tally, or Jotform.
