-- Workspace-scoped incident timeline events. Every table has a workspace
-- column first in its primary key and indexes so sdk/database enforces
-- per-workspace isolation and row-level security.
CREATE TABLE incident_timeline (
    workspace text NOT NULL,
    incident_uid text NOT NULL,
    id text NOT NULL,
    event_type text NOT NULL,
    actor text NOT NULL,
    message text NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX incident_timeline_by_incident ON incident_timeline (workspace, incident_uid, created_at);
