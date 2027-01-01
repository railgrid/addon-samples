-- Async standup check-in entries for every workspace that bound the add-on.
-- The leading tenant column MUST be named `workspace` so sdk/database enables
-- and forces the `railgrid_workspace` row-level security policy automatically.
CREATE TABLE standup_entries (
    workspace text NOT NULL,
    id text NOT NULL,
    team_uid text NOT NULL,
    team_name text NOT NULL,
    prompt_uid text NOT NULL,
    prompt_name text NOT NULL,
    entry_date date NOT NULL,
    author_name text NOT NULL,
    author_email text NOT NULL,
    yesterday text NOT NULL DEFAULT '',
    today text NOT NULL DEFAULT '',
    answers_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    blocker_text text NOT NULL DEFAULT '',
    has_blocker boolean NOT NULL DEFAULT false,
    blocker_status text NOT NULL DEFAULT 'none' CHECK (blocker_status IN ('none', 'open', 'escalated', 'resolved')),
    blocker_owner text NOT NULL DEFAULT '',
    blocker_escalated_at timestamptz,
    blocker_resolved_at timestamptz,
    blocker_resolution text NOT NULL DEFAULT '',
    mood int NOT NULL CHECK (mood BETWEEN 1 AND 5),
    submitted_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id),
    CHECK ((NOT has_blocker AND blocker_status = 'none') OR (has_blocker AND blocker_status IN ('open', 'escalated', 'resolved')))
);

-- One entry per author per prompt per team per day: re-submissions upsert idempotently.
CREATE UNIQUE INDEX standup_entries_daily_uniq
    ON standup_entries (workspace, team_uid, prompt_uid, entry_date, author_email);

CREATE INDEX standup_entries_by_team_date
    ON standup_entries (workspace, team_name, entry_date DESC);

CREATE INDEX standup_entries_by_prompt_date
    ON standup_entries (workspace, prompt_uid, entry_date DESC);

CREATE INDEX standup_entries_by_blocker
    ON standup_entries (workspace, blocker_status, submitted_at DESC);

CREATE INDEX standup_entries_by_author
    ON standup_entries (workspace, author_email, entry_date DESC);
