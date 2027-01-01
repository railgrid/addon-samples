-- Structured interview scorecards submitted for candidates across workspaces.
-- Leading column `workspace` ensures sdk/database automatically enables and
-- forces the `railgrid_workspace` row-level security policy.
CREATE TABLE interview_scorecards (
    workspace text NOT NULL,
    id text NOT NULL,
    candidate_uid text NOT NULL,
    candidate_name text NOT NULL,
    job_name text NOT NULL,
    stage text NOT NULL,
    interviewer_name text NOT NULL,
    interviewer_email text NOT NULL,
    recommendation text NOT NULL CHECK (recommendation IN ('strong_no', 'no', 'yes', 'strong_yes')),
    overall_score integer NOT NULL CHECK (overall_score BETWEEN 1 AND 4),
    criteria_scores_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    strengths text NOT NULL DEFAULT '',
    concerns text NOT NULL DEFAULT '',
    summary text NOT NULL DEFAULT '',
    submitted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

-- Prevent duplicate scorecards from the same reviewer at the same stage
-- (case-insensitive email comparison), guarded under pg_advisory_xact_lock.
CREATE UNIQUE INDEX interview_scorecards_unique_reviewer
    ON interview_scorecards (workspace, candidate_uid, stage, lower(interviewer_email));

CREATE INDEX interview_scorecards_by_candidate
    ON interview_scorecards (workspace, candidate_uid, submitted_at DESC);

CREATE INDEX interview_scorecards_by_job
    ON interview_scorecards (workspace, job_name, submitted_at DESC);
