CREATE TABLE broadcasts (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id    BIGINT NOT NULL,
    audience    TEXT NOT NULL CHECK (audience IN ('users', 'channels', 'single')),
    target_id   BIGINT,
    payload     JSONB NOT NULL,
    send_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    status      TEXT NOT NULL DEFAULT 'queued',
    total       INT NOT NULL DEFAULT 0,
    sent        INT NOT NULL DEFAULT 0,
    failed      INT NOT NULL DEFAULT 0,
    skipped     INT NOT NULL DEFAULT 0,
    last_error  TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_broadcasts_due ON broadcasts (send_at) WHERE status = 'queued';
CREATE INDEX idx_broadcasts_status_created ON broadcasts (status, created_at DESC);

CREATE TABLE broadcast_deliveries (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    broadcast_id UUID NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
    target_type  TEXT NOT NULL CHECK (target_type IN ('user', 'channel')),
    target_id    BIGINT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'pending',
    attempts     INT NOT NULL DEFAULT 0,
    error        TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (broadcast_id, target_type, target_id)
);
CREATE INDEX idx_broadcast_deliveries_job_status ON broadcast_deliveries (broadcast_id, status);
