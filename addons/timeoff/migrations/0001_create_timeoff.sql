-- Leave requests and immutable leave ledger for addon-timeoff.
-- Every table leads with workspace text NOT NULL so sdk/database enables and
-- forces row-level security policy railgrid_workspace automatically.

CREATE TABLE leave_requests (
    workspace text NOT NULL,
    id text NOT NULL,
    employee_uid text NOT NULL,
    employee_name text NOT NULL,
    employee_email text NOT NULL,
    department text NOT NULL,
    policy_name text NOT NULL,
    leave_type text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    hours integer NOT NULL CHECK (hours > 0),
    status text NOT NULL CHECK (status IN ('pending', 'approved', 'denied', 'cancelled')),
    reason text NOT NULL DEFAULT '',
    decision_note text NOT NULL DEFAULT '',
    decided_by text NOT NULL DEFAULT '',
    decided_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX leave_requests_by_employee ON leave_requests (workspace, employee_uid, start_date, end_date);
CREATE INDEX leave_requests_by_status ON leave_requests (workspace, status, start_date);
CREATE INDEX leave_requests_by_dates ON leave_requests (workspace, start_date, end_date);
CREATE INDEX leave_requests_by_policy ON leave_requests (workspace, policy_name, start_date);
CREATE INDEX leave_requests_by_department ON leave_requests (workspace, department, start_date, end_date);

CREATE TABLE leave_ledger (
    workspace text NOT NULL,
    id text NOT NULL,
    employee_uid text NOT NULL,
    employee_name text NOT NULL,
    request_id text,
    kind text NOT NULL CHECK (kind IN ('accrual', 'usage', 'refund', 'adjustment', 'carryover')),
    delta_hours integer NOT NULL,
    note text NOT NULL DEFAULT '',
    recorded_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX leave_ledger_by_employee ON leave_ledger (workspace, employee_uid, created_at DESC);
CREATE INDEX leave_ledger_by_request ON leave_ledger (workspace, request_id);
