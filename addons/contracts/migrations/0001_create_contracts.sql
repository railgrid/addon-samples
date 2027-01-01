-- Tamper-evident signature hash chain and immutable audit event log for the
-- contracts add-on. Every table carries a workspace column so the SDK applies
-- row-level security (sdk/database) to isolate tenants inside a shared Postgres.

CREATE TABLE contract_signatures (
    workspace       text        NOT NULL,
    id              text        NOT NULL,
    agreement_uid   text        NOT NULL,
    agreement_name  text        NOT NULL,
    signer_name     text        NOT NULL,
    signer_email    text        NOT NULL,
    signer_role     text        NOT NULL,
    ip_hint         text        NOT NULL DEFAULT '',
    signature_text  text        NOT NULL,
    document_sha256 text        NOT NULL,
    prev_hash       text        NOT NULL,
    entry_hash      text        NOT NULL,
    signed_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, agreement_uid, signer_email)
);

CREATE INDEX contract_signatures_by_agreement
    ON contract_signatures (workspace, agreement_uid, signed_at ASC);

CREATE TABLE contract_events (
    workspace       text        NOT NULL,
    id              text        NOT NULL,
    agreement_uid   text        NOT NULL,
    agreement_name  text        NOT NULL,
    actor           text        NOT NULL,
    event_type      text        NOT NULL CHECK (
        event_type IN ('created', 'sent', 'signed', 'voided', 'renewed', 'chain_verified')
    ),
    detail          text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX contract_events_by_agreement
    ON contract_events (workspace, agreement_uid, created_at DESC);
