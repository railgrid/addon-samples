-- CRM activity timeline: workspace-scoped events attached to Accounts and Deals.
-- Every table includes workspace first in the primary key and indexes so
-- sdk/database scopes every query with $1 = workspace and applies row-level
-- security policies automatically.
CREATE TABLE crm_activities (
    workspace text NOT NULL,
    entity_kind text NOT NULL CHECK (entity_kind IN ('Account', 'Deal')),
    entity_uid text NOT NULL,
    entity_name text NOT NULL,
    id text NOT NULL,
    activity_type text NOT NULL CHECK (activity_type IN ('note', 'call', 'email', 'meeting', 'stage_change')),
    subject text NOT NULL,
    body text NOT NULL DEFAULT '',
    actor text NOT NULL DEFAULT '',
    occurred_at timestamptz NOT NULL,
    PRIMARY KEY (workspace, id)
);

-- Entity timeline queries (Account 360 and Deal Detail).
CREATE INDEX crm_activities_by_entity ON crm_activities (workspace, entity_kind, entity_uid, occurred_at DESC);
-- Workspace-wide chronological feed and search.
CREATE INDEX crm_activities_by_time ON crm_activities (workspace, occurred_at DESC);
