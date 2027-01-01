# addon-experiments Specification

- **Add-on name:** `experiments`
- **API group / version:** `experiments.samples.railgrid.ai/v1alpha1`
- **Purpose:** Standalone A/B testing and experimentation platform replacing Statsig / Optimizely / Eppo with zero external SaaS keys.

## Custom Resource Definitions (cluster-scoped)

1. **`MetricDefinition` (`metricdefinitions`)**
   - `spec`: `displayName`, `eventName`, `description`, `direction` (`higher_is_better` | `lower_is_better`), `unit` (`percent` | `count` | `ms` | `usd`), `minimumDetectableEffectPct`, `tags`.
   - `status`: `experimentCount`, `observedGeneration`, `conditions`.
2. **`Experiment` (`experiments`)**
   - `spec`: `displayName`, `hypothesis`, `owner`, `primaryMetricRef`, `secondaryMetricRefs`, `state` (`draft` | `running` | `paused` | `concluded`), `hashSalt`, `trafficAllocationPct` (`1..100`), `variants` (`key`, `name`, `weight`, `isControl`), `targetSampleSize`, `confidenceLevel` (default `0.95`), `startedAt`, `concludedAt`, `winningVariant`, `conclusionNotes`.
   - `status`: `totalExposures`, `totalConversions`, `bestLiftPct`, `pValue`, `significant`, `observedGeneration`, `conditions`.

## PostgreSQL Schema (`migrations/0001_create_experiments.sql`)

Both tables carry `workspace text NOT NULL` so `sdk/database` automatically enforces forced PostgreSQL Row-Level Security (`relrowsecurity=true`, `relforcerowsecurity=true`, `USING` + `WITH CHECK` on `railgrid.workspace`).

1. **`experiment_events`**: `(workspace, id)` PK, `experiment_uid`, `experiment_name`, `subject_id`, `variant_key`, `event_type` (`exposure` | `conversion`), `metric_name`, `value`, `occurred_at`.
2. **`experiment_daily_rollups`**: `(workspace, experiment_uid, day, variant_key, metric_name)` PK, `exposures`, `conversions`, `value_sum`.

## Statistical Engine (`experiments/`)

- **Deterministic bucketing:** `AssignVariant` uses SHA-256 with separate domain prefixes for allocation (`0..9999` basis points) and variant selection so traffic ramp-ups preserve existing variant assignments.
- **Two-proportion z-test:** `ComputeVariantStats` computes pooled z-score, two-sided p-value (`math.Erfc(|z|/sqrt(2))`), absolute lift, relative lift %, and unpooled Wald confidence intervals (Acklam rational probit approximation).
- **Sample Ratio Mismatch (SRM):** `CheckSRM` runs a Pearson chi-squared goodness-of-fit test (incomplete gamma survival function) comparing observed exposures to configured weights; flags SRM when `n >= 100` and `p < 0.001`.
- **State machine:** `draft -> running -> paused -> running -> concluded` (plus `paused -> concluded`).

## Verbs (`POST`, `{"input": ...}` envelope, `call.Allowed` enforced)

- `experiments/<name>/start`
- `experiments/<name>/pause`
- `experiments/<name>/conclude`
- `experiments/<name>/record-event` (single or batch up to 500 events, atomic rollup upsert)

## Backend Read Endpoints (`GET`, `call.Allowed` enforced)

- `/overview`
- `/results?experiment=<name>` (or `/results/<name>`)
- `/assign?experiment=<name>&subjectId=<id>`

## MCP Tools (`call.Allowed` enforced)

- `list_experiments`
- `get_experiment_results`
- `create_experiment`
- `assign_variant`
- `record_experiment_event`
- `update_experiment_state`
- `list_metrics`
