-- Bookings stored by the scheduler add-on across all bound workspaces.
-- Every table carries a workspace column; sdk/database scopes every query
-- to $1 and enforces FORCE ROW LEVEL SECURITY via railgrid.workspace.
CREATE TABLE scheduler_bookings (
    workspace text NOT NULL,
    id text NOT NULL,
    event_type_uid text NOT NULL,
    event_type_name text NOT NULL,
    host_email text NOT NULL,
    guest_name text NOT NULL,
    guest_email text NOT NULL,
    guest_timezone text NOT NULL DEFAULT 'UTC',
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    buffer_before_min int NOT NULL DEFAULT 0 CHECK (buffer_before_min >= 0),
    buffer_after_min int NOT NULL DEFAULT 0 CHECK (buffer_after_min >= 0),
    status text NOT NULL DEFAULT 'confirmed' CHECK (status IN ('confirmed', 'rescheduled', 'cancelled')),
    notes text NOT NULL DEFAULT '',
    cancel_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX scheduler_bookings_by_host_time
    ON scheduler_bookings (workspace, host_email, starts_at);

CREATE INDEX scheduler_bookings_by_event_type_time
    ON scheduler_bookings (workspace, event_type_uid, starts_at);
