-- Experiment exposure and conversion events, scoped per workspace.
-- sdk/database enforces forced row-level security on every table carrying a
-- workspace column, isolating each workspace's rows at the Postgres layer.
CREATE TABLE experiment_events (
    workspace text NOT NULL,
    id text NOT NULL,
    experiment_uid text NOT NULL,
    experiment_name text NOT NULL,
    subject_id text NOT NULL,
    variant_key text NOT NULL,
    event_type text NOT NULL CHECK (event_type IN ('exposure', 'conversion')),
    metric_name text NOT NULL DEFAULT '',
    value double precision NOT NULL DEFAULT 1,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX experiment_events_lookup_idx
    ON experiment_events (workspace, experiment_uid, variant_key, event_type);

CREATE INDEX experiment_events_name_time_idx
    ON experiment_events (workspace, experiment_name, occurred_at DESC);

-- Pre-aggregated daily rollups updated atomically in the same transaction as
-- event ingestion, powering fast results queries, overview KPIs, and trends.
CREATE TABLE experiment_daily_rollups (
    workspace text NOT NULL,
    experiment_uid text NOT NULL,
    day date NOT NULL,
    variant_key text NOT NULL,
    metric_name text NOT NULL DEFAULT '',
    exposures bigint NOT NULL DEFAULT 0,
    conversions bigint NOT NULL DEFAULT 0,
    value_sum double precision NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace, experiment_uid, day, variant_key, metric_name)
);

CREATE INDEX experiment_daily_rollups_day_idx
    ON experiment_daily_rollups (workspace, experiment_uid, day);
