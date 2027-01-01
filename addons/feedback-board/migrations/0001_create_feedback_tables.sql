-- Deduplicated ARR-weighted votes and threaded comments for every FeatureRequest
-- across all workspaces bound to the feedback-board add-on.
--
-- Every table carries a workspace column; sdk/database enforces $1 workspace
-- scoping and configures Postgres row-level security (ENABLE + FORCE + WITH CHECK).

CREATE TABLE feedback_votes (
    workspace text NOT NULL,
    request_uid text NOT NULL,
    request_name text NOT NULL,
    voter_id text NOT NULL,
    voter_email text NOT NULL DEFAULT '',
    account_name text NOT NULL DEFAULT '',
    arr_cents bigint NOT NULL DEFAULT 0 CHECK (arr_cents >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, request_uid, voter_id)
);

CREATE INDEX feedback_votes_by_request_name ON feedback_votes (workspace, request_name, created_at DESC);

CREATE TABLE feedback_comments (
    workspace text NOT NULL,
    request_uid text NOT NULL,
    request_name text NOT NULL,
    id text NOT NULL,
    author text NOT NULL,
    is_official boolean NOT NULL DEFAULT false,
    body text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX feedback_comments_by_request ON feedback_comments (workspace, request_uid, created_at ASC);
CREATE INDEX feedback_comments_by_request_name ON feedback_comments (workspace, request_name, created_at ASC);
