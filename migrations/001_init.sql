CREATE TABLE IF NOT EXISTS orders (
    id TEXT PRIMARY KEY,
    store_id TEXT NOT NULL,
    status TEXT NOT NULL,
    ordered_at TIMESTAMPTZ NOT NULL,
    paid_at TIMESTAMPTZ,
    total_amount BIGINT NOT NULL,
    currency TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS orders_store_paid_at_idx ON orders (store_id, paid_at);
CREATE INDEX IF NOT EXISTS orders_store_ordered_at_idx ON orders (store_id, ordered_at);

CREATE TABLE IF NOT EXISTS jobs (
    id UUID PRIMARY KEY,
    store_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    params JSONB NOT NULL,
    status TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    attempt_no INT NOT NULL,
    lease_token UUID,
    lease_until TIMESTAMPTZ,
    last_error_code TEXT,
    last_error_message TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    UNIQUE (store_id, idempotency_key)
);

CREATE TABLE IF NOT EXISTS job_attempts (
    job_id UUID NOT NULL REFERENCES jobs(id),
    attempt_no INT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    outcome TEXT,
    error_code TEXT,
    PRIMARY KEY (job_id, attempt_no)
);

CREATE TABLE IF NOT EXISTS job_results (
    job_id UUID PRIMARY KEY REFERENCES jobs(id),
    csv TEXT NOT NULL,
    byte_size INT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS outbox (
    event_id UUID PRIMARY KEY,
    job_id UUID NOT NULL REFERENCES jobs(id),
    attempt_no INT NOT NULL,
    available_at TIMESTAMPTZ NOT NULL,
    published_at TIMESTAMPTZ,
    lease_until TIMESTAMPTZ,
    UNIQUE (job_id, attempt_no)
);
