CREATE TABLE orders (
    id uuid PRIMARY KEY,
    create_request_id uuid NOT NULL UNIQUE,
    amount_rub bigint NOT NULL CHECK (amount_rub BETWEEN 1 AND 1000000),
    status text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','PAID')),
    created_at timestamptz NOT NULL DEFAULT now(),
    paid_at timestamptz,
    CHECK ((status = 'PAID') = (paid_at IS NOT NULL))
);
CREATE TABLE payment_attempts (
    id uuid PRIMARY KEY,
    order_id uuid NOT NULL UNIQUE REFERENCES orders(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    registered_at timestamptz
);
CREATE TABLE processed_webhook_events (
    event_id uuid PRIMARY KEY,
    payment_id uuid NOT NULL UNIQUE REFERENCES payment_attempts(id),
    body_sha256 bytea NOT NULL CHECK (octet_length(body_sha256) = 32),
    event_created_at timestamptz NOT NULL,
    processed_at timestamptz NOT NULL
);
CREATE TABLE webhook_audit (
    id uuid PRIMARY KEY,
    request_id uuid NOT NULL UNIQUE,
    received_at timestamptz NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('processed','duplicate','rejected')),
    reason_code text NOT NULL,
    event_id uuid,
    order_id uuid,
    payment_id uuid
);
CREATE INDEX webhook_audit_recent ON webhook_audit (received_at DESC, id DESC);
