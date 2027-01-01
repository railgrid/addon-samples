-- Check run history for every UptimeMonitor of every workspace that binds
-- the uptime add-on. Every table has a workspace column so sdk/database
-- enforces $1 scoping and row-level security isolation across workspaces.
CREATE TABLE uptime_checks (
    workspace text NOT NULL,
    id text NOT NULL,
    monitor_uid text NOT NULL,
    monitor_name text NOT NULL,
    region text NOT NULL DEFAULT 'global',
    status text NOT NULL CHECK (status IN ('up', 'degraded', 'down')),
    status_code int NOT NULL DEFAULT 0,
    latency_ms int NOT NULL CHECK (latency_ms >= 0),
    ssl_days_remaining int,
    error_message text NOT NULL DEFAULT '',
    checked_at timestamptz NOT NULL,
    PRIMARY KEY (workspace, id)
);

-- Rolling percentiles, 24h/30d uptime windows, and recent check-bar strips.
CREATE INDEX uptime_checks_by_monitor_time
    ON uptime_checks (workspace, monitor_uid, checked_at DESC);

-- Workspace-wide SLA and overview window scans.
CREATE INDEX uptime_checks_by_workspace_time
    ON uptime_checks (workspace, checked_at DESC);
