CREATE TABLE IF NOT EXISTS helpdesk_messages (
    workspace text NOT NULL,
    ticket_uid text NOT NULL,
    ticket_name text NOT NULL,
    id text NOT NULL,
    author text NOT NULL,
    visibility text NOT NULL CHECK (visibility IN ('public', 'internal')),
    body text NOT NULL,
    macro_ref text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX IF NOT EXISTS helpdesk_messages_ticket_idx
    ON helpdesk_messages (workspace, ticket_uid, created_at ASC);
