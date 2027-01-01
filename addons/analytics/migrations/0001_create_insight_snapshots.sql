-- Workspace-scoped snapshots of SavedInsight computations.
-- Every row belongs to a workspace and to the SavedInsight identified by insight_uid.
CREATE TABLE insight_snapshots (
    workspace TEXT NOT NULL,
    insight_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    insight_name TEXT NOT NULL,
    insight_type TEXT NOT NULL,
    headline_value TEXT NOT NULL,
    delta_percent TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    captured_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX insight_snapshots_by_insight ON insight_snapshots (workspace, insight_uid, captured_at DESC);
