-- Tables for the statuspage add-on.
-- Every table includes a workspace column enforced by row-level security
-- policies applied automatically by github.com/railgrid/railgrid/pkg/addons/sdk/database.

CREATE TABLE statuspage_updates (
    workspace text NOT NULL,
    incident_uid text NOT NULL,
    incident_name text NOT NULL,
    id text NOT NULL,
    status text NOT NULL CHECK (status IN ('investigating', 'identified', 'monitoring', 'resolved')),
    message text NOT NULL,
    author text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX statuspage_updates_by_incident
    ON statuspage_updates (workspace, incident_uid, created_at ASC);

CREATE TABLE statuspage_daily_uptime (
    workspace text NOT NULL,
    component_uid text NOT NULL,
    component_name text NOT NULL,
    day date NOT NULL,
    uptime_pct numeric(6,3) NOT NULL CHECK (uptime_pct >= 0 AND uptime_pct <= 100),
    downtime_minutes int NOT NULL DEFAULT 0 CHECK (downtime_minutes >= 0),
    incidents_count int NOT NULL DEFAULT 0 CHECK (incidents_count >= 0),
    PRIMARY KEY (workspace, component_uid, day)
);

CREATE INDEX statuspage_daily_uptime_by_day
    ON statuspage_daily_uptime (workspace, day DESC);
