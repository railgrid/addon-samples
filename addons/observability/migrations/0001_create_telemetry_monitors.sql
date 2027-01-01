-- Workspace-scoped telemetry monitors synced from each TelemetrySource by the
-- reconciler. Every statement goes through database.Workspace so $1 is always
-- the workspace logical cluster.
CREATE TABLE telemetry_monitors (
    workspace TEXT NOT NULL,
    source_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    source_name TEXT NOT NULL,
    monitor_id TEXT NOT NULL,
    name TEXT NOT NULL,
    state TEXT NOT NULL,
    service TEXT NOT NULL,
    query TEXT NOT NULL,
    message TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX telemetry_monitors_by_source ON telemetry_monitors (workspace, source_uid);
CREATE INDEX telemetry_monitors_by_state ON telemetry_monitors (workspace, state, updated_at DESC);
