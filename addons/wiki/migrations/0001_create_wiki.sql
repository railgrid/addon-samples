-- Immutable revision history and view analytics for the wiki add-on.
-- Every table includes a workspace column so sdk/database enforces both
-- query-level scoping ($1) and PostgreSQL forced row-level security.

CREATE TABLE wiki_revisions (
    workspace text NOT NULL,
    id text NOT NULL,
    page_uid text NOT NULL,
    page_name text NOT NULL,
    space_ref text NOT NULL DEFAULT '',
    version integer NOT NULL CHECK (version > 0),
    title text NOT NULL DEFAULT '',
    body_markdown text NOT NULL DEFAULT '',
    summary text NOT NULL DEFAULT '',
    change_note text NOT NULL DEFAULT '',
    editor text NOT NULL DEFAULT '',
    search_tsv tsvector GENERATED ALWAYS AS (
        to_tsvector('english', coalesce(title, '') || ' ' || coalesce(summary, '') || ' ' || coalesce(body_markdown, ''))
    ) STORED,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, page_uid, version)
);

CREATE INDEX wiki_revisions_search_idx ON wiki_revisions USING GIN (search_tsv);
CREATE INDEX wiki_revisions_page_version_idx ON wiki_revisions (workspace, page_uid, version DESC);
CREATE INDEX wiki_revisions_space_idx ON wiki_revisions (workspace, space_ref);

CREATE TABLE wiki_page_views (
    workspace text NOT NULL,
    id text NOT NULL,
    page_uid text NOT NULL,
    page_name text NOT NULL,
    viewer text NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT 'console' CHECK (source IN ('console', 'search', 'mcp')),
    viewed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX wiki_page_views_page_idx ON wiki_page_views (workspace, page_uid, viewed_at DESC);
