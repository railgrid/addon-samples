# Onboarding (`addon-onboarding`)

Native Railgrid add-on for employee, customer, contractor, and partner onboarding — reusable playbooks, phased checklists (`Pre-Start → Day 1 → Week 1 → Day 30 → Day 90`), cohort analytics, health scoring (`On Track` / `At Risk` / `Blocked`), overdue tracking, required-task override guards, Worksuite 30-60-90 welcome packets, explicit Infrastructure sandbox provisioning, and Postgres storage with forced Row-Level Security.

## API (`onboarding.samples.railgrid.ai/v1alpha1`)

### Optional Platform Requirements (`Spec.Requires` with `Optional: true`) & `Uses`
Every cross-addon dependency is optional and degrades gracefully with `available: false` (never HTTP 500) when unbound, missing, or forbidden:

| Add-on | API Group | Claimed Resources |
| --- | --- | --- |
| `infrastructure` | `infrastructure.railgrid.ai` | `templates` (`get`,`list`), `instances` (`get`,`list`,`create`) |
| `code` | `code.railgrid.ai` | `repositories` (`get`,`list`), `pullrequests` (`get`,`list`) |
| `worksuite` | `worksuite.railgrid.ai` | `documents` (`get`,`list`,`create`), `documentlibraries` (`get`,`list`), `documentlibraries/list-documents` (`create`), `documentlibraries/create-document` (`create`) |
| `planner` | `planner.providers.railgrid.ai` | `boards` (`get`,`list`), `issues` (`get`,`list`) |
| `agents` | `agents.ai.railgrid.ai` | `agents` (`get`,`list`), `agents/run` (`create`), `runs` (`get`,`list`) |

Companion SaaS-killer add-ons (`addon-crm` `crm.samples.railgrid.ai` and `addon-scheduler` `scheduler.samples.railgrid.ai`) are probed dynamically from the portal via `ctx.fetch` without hardcoding tenant-specific add-on names in `Uses`.

### Cluster-Scoped CRDs
- `OnboardingPlan` (`onboardingplans`) — reusable playbook templates with ordered `tasks` (`dayOffset` `-14..180`, `phase`, `ownerRole`, `required`, optional `linkUrl`, optional `actionHint`) and roll-up completion status (`avgCompletionBps`).
- `OnboardingJourney` (`onboardingjourneys`) — active/planned/completed/paused/cancelled journeys referencing a plan, with optional integration links (`welcomeDocRef`, `sandboxInstanceRef`, `sandboxTemplateRef`, `repositoryRef`, `crmAccountRef`) and materialized task metrics (`progressBps`, `overdueTasks`, `requiredRemaining`, `health`).

### Verbs (POST `{"input": ...}`, all enforcing `call.Allowed`)
- `onboardingplans/<name>/start-journey` — creates an `OnboardingJourney` CR and atomically materializes all phased tasks under `pg_advisory_xact_lock` (never auto-provisions sandboxes).
- `onboardingjourneys/<name>/update-task` — transitions a task to `pending`, `in_progress`, `completed`, or `skipped` (required task skips require `overrideReason`).
- `onboardingjourneys/<name>/reassign-task` — reassigns `assigneeEmail` and/or shifts `dueDate` (`YYYY-MM-DD`).
- `onboardingjourneys/<name>/set-journey-state` — transitions journey state (completing with `requiredRemaining > 0` requires `overrideReason`).
- `onboardingjourneys/<name>/generate-welcome-doc` — generates a personalized **30-60-90 Day Plan / Welcome Packet** Markdown Document in Worksuite via `verbcall.Call` (`documentlibraries/<lib>/create-document`, defaulting to virtual `default` library). When the add-on backend cannot reach Worksuite (`403`/`404`/`NoMatchError`), returns HTTP 200 `{ available: false, previewMarkdown }` and the UI offers **Publish with your session** (via `ctx.fetch`) plus **Copy Markdown** / **Download `.md`**.
- `onboardingjourneys/<name>/provision-sandbox` — **explicit user action only**: validates the Infrastructure `Template` and creates an `Instance` with `generateName`, linking `sandboxInstanceRef` on the journey.

### Backend Endpoints (GET, all enforcing `call.Allowed`)
- `/overview` — workspace KPIs, `cohortCompletionRateBps`, `cohortBreakdown`, `phaseBreakdown`, `kindBreakdown`, health counts (`onTrackCount`, `atRiskCount`, `blockedCount`), active journeys list, overdue radar.
- `/journey-detail/<name>` — full journey, parent plan, derived `health`, tasks grouped by phase, progress/overdue metrics.
- `/tasks` — cross-journey filterable task queue (`status`, `phase`, `assignee`, `overdue`, `journey`, `search` with escaped `LIKE` wildcards).
- `/integrations` — live availability, counts, and lightweight resource lists for `infrastructure`, `code`, `worksuite`, `planner`, and `agents`.
- `/export` — RFC-4180 CSV export with CWE-1236 spreadsheet formula neutralization (`=`, `+`, `-`, `@`, `\t`, `\r`, `\n`, and leading-whitespace formulas).

### Health Scoring Rules
- **Blocked:** journey is `paused`/`cancelled`, has `>= 2` overdue tasks, or has any overdue `required` task.
- **At Risk:** journey has `1` overdue task, or `>= 3` tasks due within 7 days while below `50%` progress.
- **On Track:** all other active, planned, or completed journeys.

### MCP Tools (9, all enforcing `call.Allowed`)
- `list_onboarding_plans`
- `list_onboarding_journeys`
- `get_journey_detail`
- `start_onboarding_journey`
- `update_onboarding_task`
- `reassign_onboarding_task`
- `get_overdue_tasks`
- `generate_welcome_doc`
- `provision_sandbox`

### Bundled Skill
- `skills/onboarding-ops/SKILL.md` (embedded via `//go:embed all:skills`, tags: `[onboarding, people-ops, customer-launch]`).

### Portal UI (`railgrid-addon-onboarding`)
- `journeys` — Executive Onboarding Command Center with Connected Apps bar, 4-card KPI strip, Cohort Completion & Phase Progress SVG charts, Overdue Radar, Track & Health filter chips, and Start Journey wizard with live Playbook preview.
- `journeys/<name>` — 4x2 Journey Overview, 5 Railgrid Platform Action Cards (`30-60-90 Day Plan`, `Dev Sandbox`, `First PR Tracker`, `Kickoff Check-in`, linked `CRM Account`), numbered Phase Milestone Stepper, inline checkboxes, **Mark Phase Complete** bulk action, Markdown export/copy, Worksuite direct-session fallback, and slide-over `<AgentThread>` **Onboarding Buddy** drawer.
- `plans` (`plans/<name>`) — Visual Playbook Builder with 2-line reorderable task cards, `D-5`/`D0`/`D+7` offset badges, Railgrid Action Hints, sticky modal footer, and 1-click **Duplicate Playbook**.
- `tasks` — Cross-Journey Task Queue with quick filter chips and inline checkbox complete.

## Local Development & Verification

```bash
RAILGRID_TEST_POSTGRES_URL='postgres://postgres:postgres@127.0.0.1:5439/addon_onboarding?sslmode=disable' go test -race -count=1 ./...
go vet ./...
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```
