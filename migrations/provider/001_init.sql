CREATE TABLE payments (
    id uuid PRIMARY KEY,
    order_id uuid NOT NULL UNIQUE,
    amount_rub bigint NOT NULL CHECK (amount_rub BETWEEN 1 AND 1000000),
    status text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','SUCCEEDED')),
    created_at timestamptz NOT NULL DEFAULT now(),
    event_id uuid UNIQUE,
    event_created_at timestamptz,
    event_body bytea,
    CHECK (
        (status = 'PENDING' AND event_id IS NULL AND event_created_at IS NULL AND event_body IS NULL)
        OR (status = 'SUCCEEDED' AND event_id IS NOT NULL AND event_created_at IS NOT NULL AND event_body IS NOT NULL)
    )
);
