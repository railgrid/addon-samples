-- Immutable decision audit trail for ApprovalRequest objects across every
-- workspace that binds the approvals add-on. Every table carries a workspace
-- column so sdk/database enforces forced row-level security scoped to each
-- workspace automatically.
CREATE TABLE approval_decisions (
    workspace text NOT NULL,
    id text NOT NULL,
    request_uid text NOT NULL,
    request_name text NOT NULL,
    stage_key text NOT NULL,
    stage_label text NOT NULL,
    actor text NOT NULL,
    decision text NOT NULL CHECK (decision IN ('approved', 'rejected', 'escalated', 'cancelled', 'commented')),
    comment text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

-- Chronological decision history for a single request (used by quorum evaluation and detail views).
CREATE INDEX approval_decisions_by_request ON approval_decisions (workspace, request_uid, created_at ASC);

-- Workspace-wide audit feed, newest decisions first.
CREATE INDEX approval_decisions_by_time ON approval_decisions (workspace, created_at DESC);
