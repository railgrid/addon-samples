-- Asset inventory ledger tables for addon-assets.
-- Every table carries a `workspace` column so sdk/database enforces forced
-- row-level security (policy railgrid_workspace) isolating every workspace's
-- rows even under a non-superuser role.

CREATE TABLE asset_assignments (
    workspace text NOT NULL,
    id text NOT NULL,
    asset_uid text NOT NULL,
    asset_name text NOT NULL,
    assignee_name text NOT NULL,
    assignee_email text NOT NULL DEFAULT '',
    department text NOT NULL DEFAULT '',
    seat_count integer NOT NULL DEFAULT 1 CHECK (seat_count > 0),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'returned')),
    checked_out_at timestamptz NOT NULL DEFAULT now(),
    due_return_at timestamptz,
    returned_at timestamptz,
    note text NOT NULL DEFAULT '',
    recorded_by text NOT NULL DEFAULT '',
    PRIMARY KEY (workspace, id),
    CHECK (returned_at IS NULL OR returned_at >= checked_out_at),
    CHECK ((status = 'returned' AND returned_at IS NOT NULL) OR (status = 'active' AND returned_at IS NULL))
);

CREATE INDEX asset_assignments_by_asset ON asset_assignments (workspace, asset_uid, status, checked_out_at DESC);
CREATE INDEX asset_assignments_by_assignee ON asset_assignments (workspace, assignee_email, status);

CREATE TABLE asset_maintenance (
    workspace text NOT NULL,
    id text NOT NULL,
    asset_uid text NOT NULL,
    asset_name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('repair', 'inspection', 'firmware', 'renewal', 'incident')),
    summary text NOT NULL CHECK (length(btrim(summary)) > 0),
    cost_cents bigint NOT NULL DEFAULT 0 CHECK (cost_cents >= 0),
    performed_by text NOT NULL DEFAULT '',
    performed_at timestamptz NOT NULL DEFAULT now(),
    next_due_at timestamptz,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX asset_maintenance_by_asset ON asset_maintenance (workspace, asset_uid, performed_at DESC);
CREATE INDEX asset_maintenance_by_due ON asset_maintenance (workspace, next_due_at) WHERE next_due_at IS NOT NULL;
