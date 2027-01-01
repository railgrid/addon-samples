-- Extend immutable audit event types to record Worksuite redline/summary publications.

ALTER TABLE contract_events
    DROP CONSTRAINT IF EXISTS contract_events_event_type_check;

ALTER TABLE contract_events
    ADD CONSTRAINT contract_events_event_type_check CHECK (
        event_type IN ('created', 'sent', 'signed', 'voided', 'renewed', 'chain_verified', 'redline_published')
    );
