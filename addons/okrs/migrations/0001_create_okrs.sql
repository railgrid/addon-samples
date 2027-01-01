-- Immutable check-in history for every Key Result across workspaces.
-- Every table carries a workspace column; the Railgrid database SDK
-- automatically enforces row-level security (FORCE ROW LEVEL SECURITY)
-- using the railgrid.workspace session setting.
CREATE TABLE okr_checkins (
    workspace text NOT NULL,
    id text NOT NULL,
    kr_uid text NOT NULL,
    kr_name text NOT NULL,
    objective_uid text NOT NULL,
    objective_name text NOT NULL,
    author text NOT NULL,
    previous_value bigint NOT NULL,
    new_value bigint NOT NULL,
    progress_pct integer NOT NULL CHECK (progress_pct BETWEEN 0 AND 100),
    confidence text NOT NULL CHECK (confidence IN ('high', 'medium', 'low')),
    note text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX okr_checkins_by_kr ON okr_checkins (workspace, kr_uid, created_at DESC);
CREATE INDEX okr_checkins_by_objective ON okr_checkins (workspace, objective_uid, created_at DESC);
CREATE INDEX okr_checkins_by_created ON okr_checkins (workspace, created_at DESC);
