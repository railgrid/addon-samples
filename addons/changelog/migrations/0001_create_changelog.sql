-- Changelog add-on schema: subscribers, reactions, and views.
-- Every table carries a workspace column so sdk/database scopes every query
-- and enforces forced row-level security (railgrid_workspace) with both
-- USING and WITH CHECK predicates.

CREATE TABLE changelog_subscribers (
    workspace text NOT NULL,
    id text NOT NULL,
    email text NOT NULL,
    -- '*' represents a workspace-wide subscription across all product areas.
    product_area_ref text NOT NULL DEFAULT '*',
    active boolean NOT NULL DEFAULT true,
    subscribed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, email, product_area_ref)
);

CREATE INDEX changelog_subscribers_by_area
    ON changelog_subscribers (workspace, product_area_ref, active);

CREATE TABLE changelog_reactions (
    workspace text NOT NULL,
    id text NOT NULL,
    release_uid text NOT NULL,
    release_name text NOT NULL,
    actor text NOT NULL,
    emoji text NOT NULL CHECK (emoji IN ('rocket', 'heart', 'celebrate', 'eyes', 'thumbsup')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, release_uid, actor, emoji)
);

CREATE INDEX changelog_reactions_by_release
    ON changelog_reactions (workspace, release_uid);

CREATE TABLE changelog_views (
    workspace text NOT NULL,
    id text NOT NULL,
    release_uid text NOT NULL,
    release_name text NOT NULL,
    viewer text NOT NULL,
    source text NOT NULL CHECK (source IN ('console', 'feed', 'mcp', 'widget')),
    viewed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX changelog_views_by_release
    ON changelog_views (workspace, release_uid, viewed_at DESC);

CREATE INDEX changelog_views_by_time
    ON changelog_views (workspace, viewed_at DESC);
