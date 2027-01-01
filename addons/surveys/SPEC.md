# addon-surveys Specification

## Overview

`addon-surveys` is a standalone, workspace-scoped NPS, CSAT, and CES survey platform for Railgrid. It replaces external feedback SaaS tools (Delighted, Qualtrics, CultureAmp) with zero external API keys, using kcp Custom Resources as the system of record and workspace-isolated PostgreSQL (with forced Row-Level Security) for response history.

- **Add-on name:** `surveys`
- **API Group / Version:** `surveys.samples.railgrid.ai/v1alpha1`
- **Scope:** Cluster-scoped CRDs per workspace

## Custom Resources

### `Survey` (`surveys`)
- **Spec:** `title`, `prompt`, `type` (`nps` | `csat` | `ces`), `state` (`draft` | `live` | `closed`), `segmentLabel`, `owner`, `followUpPrompt`, `allowAnonymous`, `tags`, `launchedAt`, `closedAt`.
- **Status:** `responseCount` (`int64`), `score` (`int`), `promotersCount` (`int64`), `passivesCount` (`int64`), `detractorsCount` (`int64`), `lastResponseAt`, `observedGeneration`, `conditions`.

### `Campaign` (`campaigns`)
- **Spec:** `displayName`, `description`, `surveyRef`, `channel` (`console` | `in-app` | `email-digest` | `mcp`), `audience`, `state` (`draft` | `active` | `paused` | `completed`), `targetResponses` (`int`).
- **Status:** `responseCount` (`int64`), `completionPct` (`int`, `0..100`), `score` (`int`), `observedGeneration`, `conditions`.

## Relational Schema (`migrations/0001_create_surveys.sql`)

Table `survey_responses`:
- Primary key: `(workspace, id)`
- Columns: `survey_uid`, `survey_name`, `campaign_ref`, `respondent`, `segment`, `score` (`CHECK (score BETWEEN 0 AND 10)`), `sentiment`, `comment`, `tags` (`text[]`), `source` (`console` | `mcp` | `api`), `responded_at` (`timestamptz`)
- Indexes: `(workspace, survey_uid, responded_at DESC)` and `(workspace, segment)`
- Isolation: Enforced by `sdk/database` via `ENABLE ROW LEVEL SECURITY`, `FORCE ROW LEVEL SECURITY`, and policy `USING / WITH CHECK (workspace = current_setting('railgrid.workspace', true))`.

## Exact Scoring Methodology

All scoring uses exact integer rounding via `math.Round`:
- **NPS (`0..10`):** Promoter `9..10`, Passive `7..8`, Detractor `0..6`. `NPS = round(((promoters - detractors) / total) * 100)` (`-100..100`).
- **CSAT (`1..5`):** Positive `4..5`, Neutral `3`, Negative `1..2`. `CSAT% = round((positive / total) * 100)` (`0..100`).
- **CES (`1..7`):** Positive `5..7`, Neutral `4`, Negative `1..3`. `CES% = round((positive / total) * 100)` (`0..100`).

## Reconcilers

- `SurveyReconciler`: manages finalizer `surveys.samples.railgrid.ai/responses`, deletes `survey_responses` rows before releasing deleted surveys, and keeps `Survey.status` synchronized.
- `CampaignReconciler`: watches `Campaign` and `Survey` objects (cluster-aware mapping) to compute `responseCount`, `completionPct`, and `score` from attributed responses.

## Verbs (`POST`, `{"input": ...}` envelope, `call.Allowed` enforced)

- `surveys/<name>/launch`: transitions `draft -> live` and stamps `launchedAt`.
- `surveys/<name>/close`: transitions `live -> closed` and stamps `closedAt`.
- `surveys/<name>/record-response`: verifies `live` state, validates exact score range for survey type, classifies sentiment, inserts row, refreshes live status.
- `surveys/<name>/tag-response`: updates verbatim theme tags on a response row belonging to the survey.

## Read Endpoints (`GET`, `call.Allowed` enforced)

- `/overview`: workspace KPIs (live surveys, total responses, headline NPS, avg CSAT%, sentiment totals, survey and campaign summaries).
- `/nps?survey=<name>`: exact score breakdown, score distribution histogram, segment breakdown table, theme tag counts, 14-day UTC trend.
- `/responses?survey=<name>&sentiment=<>&segment=<>&tag=<>&q=<>&limit=100[&format=csv]`: filterable verbatim responses or RFC-4180 CSV download.

## MCP Tools (`call.Allowed` enforced)

- `list_surveys`
- `get_survey_score`
- `create_survey`
- `launch_survey`
- `record_survey_response`
- `list_verbatim_feedback`
- `list_campaigns`

## Console Micro-Frontend (`portal/`)

Built with Vue 3 + Vite as `RailgridAddonSurveys` (`railgrid-addon-surveys`) using light-default Violet Circuit tokens under `.sv-app`. All API requests flow through `ctx.fetch`.
