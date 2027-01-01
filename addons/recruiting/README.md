# addon-recruiting

Ashby / Greenhouse-grade **applicant tracking, pipeline analytics, and structured interview scorecards** native Railgrid add-on (`recruiting.samples.railgrid.ai/v1alpha1`).

## Resources & Architecture

- **Cluster-scoped CRDs** (exact integer fields only — zero `float64` / `allowDangerousTypes`):
  - `JobOpening` (`jobopenings`): requisition metadata, department, salary band in cents, headcount target, lifecycle state (`draft | open | paused | closed`), rubric criteria, and reconciled hiring metrics status.
  - `Candidate` (`candidates`): applicant metadata, `jobRef`, source channel, pipeline stage (`applied | screen | interview | onsite | offer | hired | rejected | withdrawn`), cross-addon reference fields (`interviewPacketDocRef`, `onboardingJourneyRef`, `scheduledBookingRef`, `repositoryRef`, `pullRequestRef`), and reconciled scorecard metrics status.
- **Postgres Storage (forced RLS)**:
  - `interview_scorecards`: leading `workspace text NOT NULL` column so `sdk/database` automatically enables and forces the `railgrid_workspace` RLS policy.
  - Case-insensitive unique reviewer index `(workspace, candidate_uid, stage, lower(interviewer_email))` protected under `pg_advisory_xact_lock`.
  - Parameterized SQL with escaped `LIKE`/`ILIKE` wildcards (`ESCAPE '\'`).
  - Finalizers on `JobOpening` and `Candidate` clean up Postgres scorecard rows on deletion.
- **Optional Platform Integrations (`Spec.Requires` all `Optional: true`)**:
  - `worksuite` (`worksuite.railgrid.ai`): publish structured **Interview Packet / Offer Brief `Document`** via virtual `documentlibraries/default/create-document` directly, with graceful HTTP 200 `{available: false, reason, previewMarkdown}` degradation and user-session `ctx.fetch` fallback (+ Copy Markdown / Download `.md`).
  - `code` (`code.railgrid.ai`): surface linked take-home repositories and pull requests on candidate profiles.
  - `agents` (`agents.ai.railgrid.ai`): slide-over **Recruiting Copilot** (`<AgentThread>`) wired with embedded `skills/recruiting-ops/SKILL.md` (`tags: [recruiting, hiring, ats, interviews]`).
- **Companion Cross-Addon `ctx.fetch` Integrations (`portal/src/lib/railgridIntegrations.ts`)**:
  - `addon-scheduler` (`scheduler.samples.railgrid.ai`): 1-click **Schedule Interview** modal picking live `EventType`s & `slots?date=` and calling `book`.
  - `addon-onboarding` (`onboarding.samples.railgrid.ai`): 1-click **Hand Off to Employee Onboarding** on `offer`/`hired` candidates picking a live employee `OnboardingPlan` and calling `start-journey`.
- **Verbs** (`POST {"input": ...}` envelopes, enforcing `call.Allowed`):
  - `candidates/<name>/advance-stage` (advisory-locked terminal stage & headcount guards)
  - `candidates/<name>/submit-scorecard` (advisory-locked duplicate-reviewer guard + job RBAC check)
  - `candidates/<name>/publish-packet` (Worksuite Interview Packet / Offer Brief with graceful `previewMarkdown` fallback)
  - `jobopenings/<name>/update-job-state`
- **Read Endpoints** (`GET`, enforcing `call.Allowed`):
  - `/overview` (includes KPIs, stage conversion funnel with avg/max days in stage, source breakdown, and per-job `stageCounts`)
  - `/candidate-detail/<name>` (includes `consensus` verdict: `Strong Hire` / `Hire` / `Mixed` / `No Hire` / `Pending`)
  - `/pipeline[?job=<name>]`
  - `/integrations` (RBAC-gated optional platform availability probe)
  - `/export[?job=<name>&stage=<stage>]` (RFC-4180 CSV with CWE-1236 formula neutralization including leading whitespace & `\t`/`\r`/`\n`)
- **MCP Tools** (9 tools, all enforcing `call.Allowed`):
  - `list_job_openings`, `list_candidates`, `get_candidate_detail`, `advance_candidate_stage`, `submit_interview_scorecard`, `get_pipeline_funnel`, `search_scorecards`, `get_integrations`, `publish_interview_packet`
- **Embedded Skill**: `skills/recruiting-ops/SKILL.md` (`tags: [recruiting, hiring, ats, interviews]`) wired via `//go:embed all:skills`.
- **Portal Element**: `railgrid-addon-recruiting` (routes: `pipeline`, `candidates/<name>`, `jobs`, `jobs/<name>`).

## Development & Verification

```sh
make generate
go vet ./...
RAILGRID_TEST_POSTGRES_URL='postgres://postgres:postgres@127.0.0.1:5439/addon_recruiting?sslmode=disable' go test -race -count=1 ./...
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```
