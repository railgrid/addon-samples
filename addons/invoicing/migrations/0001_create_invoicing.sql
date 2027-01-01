-- Wholesale invoicing ledger tables. Every table includes a workspace column
-- enforced by row-level security (sdk/database). Rows belong to an Invoice
-- object (invoice_uid) and are removed by the Invoice finalizer on deletion.

CREATE TABLE invoice_line_items (
    workspace text NOT NULL,
    id text NOT NULL,
    invoice_uid text NOT NULL,
    invoice_name text NOT NULL,
    description text NOT NULL,
    quantity integer NOT NULL CHECK (quantity > 0),
    unit_price_cents bigint NOT NULL CHECK (unit_price_cents >= 0),
    amount_cents bigint NOT NULL CHECK (amount_cents >= 0),
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX invoice_line_items_by_invoice
    ON invoice_line_items (workspace, invoice_uid, sort_order ASC);

CREATE TABLE invoice_payments (
    workspace text NOT NULL,
    id text NOT NULL,
    invoice_uid text NOT NULL,
    invoice_name text NOT NULL,
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    method text NOT NULL CHECK (method IN ('ach', 'wire', 'card', 'check', 'credit')),
    reference text NOT NULL DEFAULT '',
    note text NOT NULL DEFAULT '',
    recorded_by text NOT NULL DEFAULT '',
    paid_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX invoice_payments_by_invoice
    ON invoice_payments (workspace, invoice_uid, paid_at DESC);
