# addon-scheduler

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://github.com/railgrid/addon-samples/tree/main/addons/scheduler)
[![SaaS Killer](https://img.shields.io/badge/Category-SaaS%20Killer-067246)](#features)
[![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-2563eb)](#features)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](../../LICENSE)

Standalone **Calendly / Cal.com replacement** built natively on the Railgrid add-on SDK with workspace-isolated PostgreSQL row-level security, optional Railgrid platform integrations, and zero external SaaS keys.

## Features

- **Cal.com 3-Column Booking Studio (`EventDetailView`)**: Host/event summary with copyable link, interactive month calendar grid highlighting bookable days, live IANA timezone selector, `12h/24h` toggle, instant guest booking form with live CRM match, and confirmation card with `.ics` invite download and Meeting Notes creation.
- **Visual Weekly Availability Builder (`SchedulesView`)**: Mon–Sun toggle switches, split multi-window ranges, visual 24-hour coverage bars, `Copy Mon → Fri`, schedule timezone selector, and holiday/OOO Date Overrides.
- **Event Types Catalog (`EventsView`)**: Connected Railgrid Integrations bar, KPI strip (`tabular-nums`), active toggle switches, utilization mini-bars, copy link, **Share & Embed Snippet** modal (Direct URL, HTML `<iframe>`, Markdown link), and 1-click Preview Booking Page.
- **Bookings & Utilization Operations (`BookingsView`)**: `Upcoming` / `Past` / `Cancelled` tabs, stacked weekly utilization SVG chart + Top Event Types breakdown, CRM guest badges, formula-safe **CSV export**, RFC 5545 **`.ics` calendar invite** downloads, inline Move/Cancel (gated to upcoming non-cancelled bookings), and collapsible slide-over **Pre-Meeting Prep Agent Drawer** (`<AgentThread>`).
- **Double-Booking Prevention**: Per-`(workspace, host_email)` PostgreSQL transaction advisory locks (`pg_advisory_xact_lock`), buffer exclusion, `maxPerDay` enforcement, DST-aware IANA slot generation, and forced non-superuser RLS.

## Optional Railgrid Platform Integrations

Declared via `Spec.Requires` (`Optional: true`) and matching `Uses` in `main.go` (every absent/forbidden API degrades gracefully with zero HTTP 500s):

| Add-on | API Group | Capabilities |
| --- | --- | --- |
| `worksuite` | `worksuite.railgrid.ai` | `documents`, `documentlibraries`, `list-documents`, `create-document` for Meeting Notes generation (with **Publish with your session** fallback & Markdown copy when the add-on `verbcall` returns 403/404) |
| `agents` | `agents.ai.railgrid.ai` | `agents`, `agents/run`, `runs` for the slide-over Pre-Meeting Prep Agent Drawer |
| `addon-crm` *(companion probe via `ctx.fetch`, not in `Uses`)* | `crm.samples.railgrid.ai` | Matches `guestEmail` against CRM `Contact`s/`Account`s (Company, Tier, ARR badge) and logs meetings via `accounts/log-activity` |

> **Live `railgrid-dev` note:** If Worksuite has no `DocumentLibrary/default` CR or rejects cross-addon `verbcall.Call` with HTTP 404/403, `POST eventtypes/{name}/create-meeting-doc` returns HTTP 200 `{available: false, previewMarkdown, reason}`. The Meeting Notes modal then offers **Publish with your session** (direct `ctx.fetch`) and **Copy Markdown**.

## API Endpoints, Verbs, MCP Tools & Skills

- **Read Endpoints**: `GET /overview` (incl. `utilization`), `GET /slots?eventType=&date=&days=&timezone=`, `GET /bookings`, `GET /integrations`.
- **Verbs** (`POST`, RBAC-enforced via `call.Allowed`): `book`, `reschedule`, `reschedule-booking`, `cancel`, `toggle-active`, `create-meeting-doc`.
- **MCP Tools**: `list_event_types`, `list_schedules`, `get_available_slots`, `book_meeting`, `reschedule_meeting`, `reschedule_booking`, `cancel_meeting`, `list_bookings`, `get_integrations`, `create_meeting_doc` (plus auto-generated CRD read tools).
- **Bundled Skill**: `skills/scheduling-concierge/SKILL.md` embedded via `//go:embed all:skills` (`railgrid+skill://scheduler/scheduling-concierge/SKILL.md`).

## Development

```bash
GOWORK=off make generate
GOWORK=off make build
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_scheduler?sslmode=disable" GOWORK=off go test -race -count=1 -v ./...
GOWORK=off make verify-generate
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```

See [SPEC.md](SPEC.md) for the full architecture and API reference.

## Non-Affiliation Disclaimer

This project is an independent community-maintained add-on under `railgrid/addon-samples` and is not affiliated with, endorsed by, or sponsored by Calendly, Cal.com, or Railgrid's commercial entities.
