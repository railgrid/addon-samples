# `addon-forms` — Specification

Self-hosted, workspace-native interactive forms, conditional logic, submissions, analytics, and CSV export add-on for Railgrid. Replaces Typeform, Tally, and Jotform with **zero external SaaS keys**.

## 1. Identity

| Attribute | Value |
| --- | --- |
| Add-on Name | `forms` |
| Go Module | `github.com/railgrid/addon-samples/addons/forms` |
| API Group / Version | `forms.samples.railgrid.ai/v1alpha1` |
| Scope | Cluster-scoped kinds in kcp workspaces (`+kubebuilder:resource:scope=Cluster`) |
| Finalizer | `forms.samples.railgrid.ai/submissions` |
| Storage | Workspace CRDs (kcp) + PostgreSQL (`form_submissions` with RLS) |

## 2. Custom Resource Definition (`Form`, plural `forms`)

Cluster-scoped resource storing form definitions and rolled-up status.

### `spec`

| Field | Type | Constraints / Notes |
| --- | --- | --- |
| `title` | `string` | Required, 1..200 chars |
| `description` | `string` | Optional, max 1000 chars |
| `status` | `string` | `draft` \| `published` \| `closed` (default `draft`) |
| `category` | `string` | Optional, max 64 chars (e.g. `Onboarding`, `Security`, `Product`) |
| `fields` | `[]FormField` | Ordered field definitions (max 100) |
| `allowAnonymous` | `bool` | Whether anonymous submissions are accepted |
| `confirmationMessage` | `string` | Message displayed after successful submission |
| `tags` | `[]string` | Optional filter/classification tags (max 20) |

### `FormField`

| Field | Type | Notes |
| --- | --- | --- |
| `key` | `string` | Unique identifier matching `^[a-zA-Z][a-zA-Z0-9_]{0,63}$` |
| `label` | `string` | Prompt displayed to respondents |
| `type` | `string` | `text` \| `textarea` \| `email` \| `number` \| `select` \| `boolean` \| `rating` |
| `required` | `bool` | Enforced only when field is visible |
| `options` | `[]string` | Allowed choices (required for `select`) |
| `placeholder` | `string` | Optional input hint |
| `showIfField` | `string` | Conditional parent field `key` |
| `showIfEquals` | `string` | Stringified parent value required to display this field |

### `status`

| Field | Type | Notes |
| --- | --- | --- |
| `submissionCount` | `int32` | Total rows in `form_submissions` for this `form_uid` |
| `lastSubmissionAt` | `*metav1.Time` | Timestamp of most recent submission |
| `completionRate` | `string` | Formatted percentage of expected visible fields answered (e.g. `94%`) |
| `observedGeneration` | `int64` | Last reconciled metadata generation |
| `conditions` | `[]metav1.Condition` | Standard `Ready` condition |

## 3. Database Schema (`migrations/0001_create_form_submissions.sql`)

```sql
CREATE TABLE form_submissions (
    workspace text NOT NULL,
    id text NOT NULL,
    form_uid text NOT NULL,
    form_name text NOT NULL,
    submitted_by text NOT NULL,
    answers jsonb NOT NULL,
    source text NOT NULL DEFAULT 'console',
    duration_seconds int NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    submitted_at timestamptz NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX form_submissions_by_form ON form_submissions (workspace, form_uid, submitted_at DESC);
```

Every statement runs via `db.Workspace(cluster)` with `$1` bound to `workspace`. Railgrid's database SDK enforces PostgreSQL Row-Level Security (`relrowsecurity = true`, `relforcerowsecurity = true`, `USING` + `WITH CHECK` policy on `railgrid.workspace`). Deleting a `Form` triggers the `forms.samples.railgrid.ai/submissions` finalizer, deleting all rows for that `(workspace, form_uid)` before releasing the object.

## 4. Verbs (`verbs.go`)

All verbs enforce `call.Allowed` and parse JSON payloads through `addon.Input` (`{"input": ...}` envelope).

| Verb | Path | Purpose |
| --- | --- | --- |
| `forms/submit` | `POST .../forms/{name}/submit` | Validates answers against schema + conditional visibility, inserts submission row, refreshes status |
| `forms/publish` | `POST .../forms/{name}/publish` | Validates spec and transitions `spec.status` to `published` |
| `forms/close` | `POST .../forms/{name}/close` | Transitions `spec.status` to `closed` |
| `forms/delete-submission` | `POST .../forms/{name}/delete-submission` | Deletes a submission row by `id` for that form and refreshes status |

## 5. Backend Endpoints (`backend.go`)

All endpoints are read-only (`GET`) and enforce `call.Allowed`.

| Endpoint | Query Params | Response (`{"result": ...}`) |
| --- | --- | --- |
| `GET /overview` | — | Workspace KPIs + per-form summaries with submission counts |
| `GET /submissions` | `formUID`, `form`, `limit` (default 100) | Filtered submission rows newest-first |
| `GET /analytics` | `formUID`, `form` | Completion rate, avg duration, per-field distribution / rating avg / min-avg-max |
| `GET /export` | `formUID`, `form` | `{ filename, csv, count }` RFC-4180 CSV export |

## 6. MCP Tools (`tools.go`)

All tools enforce `call.Allowed` before reading or mutating workspace objects or rows:

1. `list_forms` — list forms with optional status filter and submission counts
2. `get_form_schema` — fetch full field schema, conditional rules, and metadata for one form
3. `create_form` — validate and create a new `Form` object in the workspace
4. `submit_form` — validate conditional answers and record a submission on a published form
5. `get_form_analytics` — compute completion rate, distributions, and rating averages
6. `list_submissions` — list recent submissions filtered by form or form UID
7. `export_submissions_csv` — export a form's submissions as RFC-4180 CSV

## 7. Console UI (`portal/`)

Built with Railgrid's Violet Circuit light-default design tokens (`k-*` recipes, `<FormSelect>`, `ctx.fetch` only, `padding-bottom: 72px`):

- **`FormsListView.vue`** (`forms`): 4 KPI cards, search & status filter, form cards with submission counts and status badges, New Form builder modal with conditional logic, and an idempotent 1-click **Seed Demo Workspace** action (3 realistic forms + sample submissions).
- **`FormDetailView.vue`** (`forms/{name}`): 4 tabs:
  - **Fill / Preview** — live interactive runner honoring `showIfField` / `showIfEquals` across all 7 field types
  - **Submissions** — searchable table with formatted/JSON inspection and confirmed deletion
  - **Analytics** — CSS/SVG distribution bars, rating averages, numeric summaries, and RFC-4180 CSV download
  - **Schema** — live schema editor with field reordering, conditional rules, and Publish / Close controls
