-- Workspace-scoped triage audit log for ErrorIssue objects.
-- Every row belongs to a workspace and to an ErrorIssue identified by its uid;
-- the ErrorIssue reconciler holds a finalizer and deletes rows on object removal.
CREATE TABLE error_triage_log (
    workspace TEXT NOT NULL,
    issue_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    action TEXT NOT NULL,
    actor TEXT NOT NULL,
    detail TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX error_triage_log_by_issue ON error_triage_log (workspace, issue_uid, created_at);
