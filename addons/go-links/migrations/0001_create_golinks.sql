-- Click events for every ShortLink of every workspace that bound the add-on.
-- Every table carries a workspace column so sdk/database scopes every query
-- to $1 and enforces FORCE ROW LEVEL SECURITY on non-superuser connections.
-- Rows are keyed by (workspace, id) and deleted by the ShortLink reconciler
-- before releasing its finalizer on link deletion.
CREATE TABLE golink_clicks (
    workspace text NOT NULL,
    id text NOT NULL,
    link_uid text NOT NULL,
    link_name text NOT NULL,
    slug text NOT NULL,
    actor text NOT NULL DEFAULT '',
    referrer text NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT 'api' CHECK (source IN ('console', 'mcp', 'api', 'redirect')),
    user_agent_group text NOT NULL DEFAULT 'unknown' CHECK (user_agent_group IN ('desktop', 'mobile', 'cli', 'bot', 'unknown')),
    clicked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

-- Link detail click history and per-link rollups.
CREATE INDEX golink_clicks_by_link ON golink_clicks (workspace, link_uid, clicked_at DESC);

-- Workspace-wide click trends, leaderboards, and recent activity.
CREATE INDEX golink_clicks_by_time ON golink_clicks (workspace, clicked_at DESC);

-- Fast slug analytics lookups.
CREATE INDEX golink_clicks_by_slug ON golink_clicks (workspace, slug, clicked_at DESC);
