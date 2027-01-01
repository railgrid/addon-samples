-- Discovered market intelligence items across every WatchSource of every
-- workspace that bound the market-radar add-on. Every table has a workspace
-- column so the SDK scopes each statement and applies row-level security
-- (sdk/database).
CREATE TABLE radar_items (
    workspace TEXT NOT NULL,
    source_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    source_name TEXT NOT NULL,
    category TEXT NOT NULL,
    title TEXT NOT NULL,
    url TEXT NOT NULL,
    summary TEXT NOT NULL,
    published_at TIMESTAMPTZ NOT NULL,
    discovered_at TIMESTAMPTZ NOT NULL,
    fingerprint TEXT NOT NULL,
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, fingerprint)
);

-- Delete/count all items belonging to a WatchSource.
CREATE INDEX radar_items_by_source ON radar_items (workspace, source_uid);
-- Cross-source chronological feed and digest windows.
CREATE INDEX radar_items_by_discovered ON radar_items (workspace, discovered_at DESC);
