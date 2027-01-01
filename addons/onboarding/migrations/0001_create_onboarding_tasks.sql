-- Materialized onboarding checklist tasks across every OnboardingJourney of
-- every workspace that bound the add-on. Every table leads with workspace so
-- sdk/database automatically enables and forces the railgrid_workspace RLS policy.
CREATE TABLE onboarding_tasks (
    workspace text NOT NULL,
    id text NOT NULL,
    journey_uid text NOT NULL,
    journey_name text NOT NULL,
    plan_name text NOT NULL,
    sort_order integer NOT NULL CHECK (sort_order >= 0),
    task_key text NOT NULL,
    title text NOT NULL,
    description text NOT NULL DEFAULT '',
    phase text NOT NULL CHECK (phase IN ('pre_start', 'day_1', 'week_1', 'day_30', 'day_90')),
    owner_role text NOT NULL,
    assignee_email text NOT NULL DEFAULT '',
    due_date date NOT NULL,
    required boolean NOT NULL DEFAULT false,
    link_url text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'in_progress', 'completed', 'skipped')),
    completed_by text NOT NULL DEFAULT '',
    completed_at timestamptz,
    note text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, journey_uid, task_key)
);

-- Journey checklist ordering.
CREATE INDEX onboarding_tasks_by_journey ON onboarding_tasks (workspace, journey_uid, sort_order);
-- Lookup by journey object name.
CREATE INDEX onboarding_tasks_by_journey_name ON onboarding_tasks (workspace, journey_name, sort_order);
-- Cross-journey queue & overdue radar.
CREATE INDEX onboarding_tasks_by_status_due ON onboarding_tasks (workspace, status, due_date);
-- Assignee inbox queue.
CREATE INDEX onboarding_tasks_by_assignee ON onboarding_tasks (workspace, assignee_email, status, due_date);
