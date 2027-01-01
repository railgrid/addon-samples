-- Add optional segment/dimension attribution to experiment_events for cohort
-- and dimension breakdowns (e.g. web, mobile, enterprise).
-- sdk/database maintains forced row-level security on experiment_events.
ALTER TABLE experiment_events
    ADD COLUMN IF NOT EXISTS segment text NOT NULL DEFAULT 'all';

CREATE INDEX IF NOT EXISTS experiment_events_segment_idx
    ON experiment_events (workspace, experiment_uid, segment, variant_key, event_type);
