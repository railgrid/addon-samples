-- Expense line items belonging to ExpenseReports in a workspace.
-- Every table carries a workspace column scoped by sdk/database ($1) and
-- protected by forced row-level security for non-superuser database roles.
CREATE TABLE expense_items (
    workspace text NOT NULL,
    id text NOT NULL,
    report_uid text NOT NULL,
    report_name text NOT NULL,
    merchant text NOT NULL,
    category text NOT NULL,
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    currency text NOT NULL DEFAULT 'USD',
    incurred_on date NOT NULL,
    receipt_ref text NOT NULL DEFAULT '',
    memo text NOT NULL DEFAULT '',
    reimbursable boolean NOT NULL DEFAULT true,
    policy_violation text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX expense_items_by_report
    ON expense_items (workspace, report_uid, incurred_on DESC);

-- Immutable audit trail of actions performed on ExpenseReports.
CREATE TABLE expense_audit_log (
    workspace text NOT NULL,
    id text NOT NULL,
    report_uid text NOT NULL,
    report_name text NOT NULL,
    actor text NOT NULL,
    action text NOT NULL,
    detail text NOT NULL DEFAULT '',
    amount_cents bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX expense_audit_log_by_report
    ON expense_audit_log (workspace, report_uid, created_at DESC);
