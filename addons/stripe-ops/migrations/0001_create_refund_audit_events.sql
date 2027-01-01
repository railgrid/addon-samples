-- Workspace-scoped audit timeline for RefundRequest objects.
-- Every statement runs through sdk/database Workspace so $1 is always the workspace.
CREATE TABLE refund_audit_events (
    workspace TEXT NOT NULL,
    object_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    actor TEXT NOT NULL,
    detail TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX refund_audit_events_by_object
    ON refund_audit_events (workspace, object_uid, created_at);
