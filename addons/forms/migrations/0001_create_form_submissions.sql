-- Form submissions for every workspace that binds the forms add-on.
-- Every row belongs to a workspace and to a Form object (by form_uid); the
-- SDK enforces PostgreSQL row-level security on the workspace column and
-- the Form reconciler deletes a Form's rows before releasing its finalizer.
CREATE TABLE form_submissions (
    workspace text NOT NULL,
    id text NOT NULL,
    form_uid text NOT NULL,
    form_name text NOT NULL,
    submitted_by text NOT NULL,
    answers jsonb NOT NULL,
    source text NOT NULL DEFAULT 'console',
    duration_seconds int NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    submitted_at timestamptz NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX form_submissions_by_form ON form_submissions (workspace, form_uid, submitted_at DESC);
