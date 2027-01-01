-- Survey responses collected across every workspace that binds addon-surveys.
-- Every table carries a workspace column; sdk/database enforces FORCE ROW
-- LEVEL SECURITY on workspace = current_setting('railgrid.workspace', true).
CREATE TABLE survey_responses (
    workspace text NOT NULL,
    id text NOT NULL,
    survey_uid text NOT NULL,
    survey_name text NOT NULL,
    campaign_ref text NOT NULL DEFAULT '',
    respondent text NOT NULL DEFAULT '',
    segment text NOT NULL DEFAULT 'unknown',
    score int NOT NULL CHECK (score BETWEEN 0 AND 10),
    sentiment text NOT NULL CHECK (sentiment IN ('promoter', 'passive', 'detractor', 'positive', 'neutral', 'negative')),
    comment text NOT NULL DEFAULT '',
    tags text[] NOT NULL DEFAULT '{}',
    source text NOT NULL DEFAULT 'console' CHECK (source IN ('console', 'mcp', 'api')),
    responded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX survey_responses_by_survey ON survey_responses (workspace, survey_uid, responded_at DESC);
CREATE INDEX survey_responses_by_segment ON survey_responses (workspace, segment);
