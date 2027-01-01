-- Webhook delivery history for every WebhookEndpoint of every workspace
-- that bound the add-on. Every table carries workspace first in its primary
-- key and indexes: the SDK scopes each statement to the workspace it is made
-- for (sdk/database). Rows are keyed by endpoint_uid and deleted by the
-- WebhookEndpoint reconciler before its finalizer is released.
CREATE TABLE webhook_deliveries (
    workspace TEXT NOT NULL,
    endpoint_uid TEXT NOT NULL,
    id TEXT NOT NULL,
    endpoint_name TEXT NOT NULL,
    source TEXT NOT NULL,
    event_type TEXT NOT NULL,
    verified BOOLEAN NOT NULL,
    status TEXT NOT NULL,
    headers_json TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    error_message TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL,
    replayed_count INT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace, id)
);

CREATE INDEX webhook_deliveries_by_endpoint
    ON webhook_deliveries (workspace, endpoint_uid, received_at DESC);
