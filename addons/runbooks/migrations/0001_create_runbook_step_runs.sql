-- Ordered step execution ledger for every RunbookExecution of every workspace
-- that bound the runbooks add-on. The leading `workspace` column enables
-- automatic forced row-level security (policy railgrid_workspace) via
-- sdk/database.
CREATE TABLE runbook_step_runs (
    workspace text NOT NULL,
    id text NOT NULL,
    execution_uid text NOT NULL,
    execution_name text NOT NULL,
    runbook_name text NOT NULL,
    step_order integer NOT NULL CHECK (step_order >= 1),
    step_id text NOT NULL,
    title text NOT NULL,
    description text NOT NULL DEFAULT '',
    command text NOT NULL DEFAULT '',
    owner_role text NOT NULL DEFAULT '',
    expected_minutes integer NOT NULL DEFAULT 5 CHECK (expected_minutes >= 0),
    requires_approval boolean NOT NULL DEFAULT false,
    rollback_note text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'in_progress', 'completed', 'skipped', 'failed')),
    operator text NOT NULL DEFAULT '',
    output_note text NOT NULL DEFAULT '',
    override_reason text NOT NULL DEFAULT '',
    started_at timestamptz,
    finished_at timestamptz,
    duration_seconds bigint NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    PRIMARY KEY (workspace, id),
    CONSTRAINT runbook_step_runs_time_order CHECK (finished_at IS NULL OR started_at IS NULL OR finished_at >= started_at)
);

CREATE UNIQUE INDEX runbook_step_runs_unique_order
    ON runbook_step_runs (workspace, execution_uid, step_order);

CREATE INDEX runbook_step_runs_by_execution
    ON runbook_step_runs (workspace, execution_name, step_order);

CREATE INDEX runbook_step_runs_by_runbook
    ON runbook_step_runs (workspace, runbook_name, status);

CREATE INDEX runbook_step_runs_by_uid
    ON runbook_step_runs (workspace, execution_uid, step_order);
