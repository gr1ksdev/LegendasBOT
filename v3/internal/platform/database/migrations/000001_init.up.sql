-- Identidade
CREATE TABLE users (
    user_id        BIGINT PRIMARY KEY,
    first_name     TEXT NOT NULL,
    last_name      TEXT,
    username       TEXT,
    language_code  TEXT,
    is_admin       BOOLEAN NOT NULL DEFAULT FALSE,
    is_blacklisted BOOLEAN NOT NULL DEFAULT FALSE,
    is_contributor BOOLEAN NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_users_username ON users (username);

CREATE TABLE user_features (
    user_id     BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    feature_key TEXT NOT NULL,
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    granted_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ,
    PRIMARY KEY (user_id, feature_key)
);

CREATE TABLE server_settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE channels (
    id            BIGINT PRIMARY KEY,
    title         TEXT NOT NULL,
    username      TEXT,
    invite_url    TEXT,
    owner_id      BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    token_version BIGINT NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_channels_owner ON channels (owner_id);

CREATE TABLE channel_settings (
    channel_id               BIGINT PRIMARY KEY REFERENCES channels (id) ON DELETE CASCADE,
    new_pack_caption         TEXT,
    new_pack_buttons         BOOLEAN NOT NULL DEFAULT TRUE,
    new_pack_sticker_buttons BOOLEAN NOT NULL DEFAULT TRUE,
    new_pack_position        TEXT NOT NULL DEFAULT 'above',
    new_pack_reply_sticker   BOOLEAN NOT NULL DEFAULT FALSE,
    reactions_mode           TEXT NOT NULL DEFAULT 'bot',
    reaction_position        INT NOT NULL DEFAULT 0,
    dynamic_links            BOOLEAN NOT NULL DEFAULT FALSE,
    dl_bot_buttons           BOOLEAN NOT NULL DEFAULT TRUE,
    dl_bot_captions          BOOLEAN NOT NULL DEFAULT TRUE,
    dl_bot_reactions         BOOLEAN NOT NULL DEFAULT TRUE,
    native_reactions_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    native_reactions         JSONB NOT NULL DEFAULT '[]',
    native_reaction_mode     TEXT NOT NULL DEFAULT 'random',
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE separators (
    channel_id     BIGINT PRIMARY KEY REFERENCES channels (id) ON DELETE CASCADE,
    type           TEXT NOT NULL DEFAULT 'sticker',
    sticker_file_id TEXT,
    sticker_url    TEXT,
    emoji_text     TEXT,
    emoji_id       TEXT,
    emoji_entities JSONB,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Conteúdo do canal
CREATE TABLE captions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id   BIGINT NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('default', 'custom')),
    code         TEXT,
    text         TEXT NOT NULL,
    entities     JSONB,
    use_entities BOOLEAN NOT NULL DEFAULT FALSE,
    link_preview BOOLEAN NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_captions_channel ON captions (channel_id);
CREATE UNIQUE INDEX uq_captions_default ON captions (channel_id) WHERE kind = 'default';
CREATE UNIQUE INDEX uq_captions_custom ON captions (channel_id, code) WHERE kind = 'custom';

CREATE TABLE caption_buttons (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    caption_id UUID NOT NULL REFERENCES captions (id) ON DELETE CASCADE,
    label      TEXT NOT NULL,
    url        TEXT NOT NULL,
    style      TEXT,
    row        INT NOT NULL DEFAULT 0,
    col        INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_caption_buttons_caption ON caption_buttons (caption_id);

CREATE TABLE message_permissions (
    caption_id   UUID PRIMARY KEY REFERENCES captions (id) ON DELETE CASCADE,
    link_preview BOOLEAN NOT NULL DEFAULT TRUE,
    message      BOOLEAN NOT NULL DEFAULT TRUE,
    audio        BOOLEAN NOT NULL DEFAULT TRUE,
    video        BOOLEAN NOT NULL DEFAULT TRUE,
    photo        BOOLEAN NOT NULL DEFAULT TRUE,
    document     BOOLEAN NOT NULL DEFAULT TRUE,
    sticker      BOOLEAN NOT NULL DEFAULT TRUE,
    gif          BOOLEAN NOT NULL DEFAULT TRUE,
    reactions    BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE button_permissions (
    caption_id UUID PRIMARY KEY REFERENCES captions (id) ON DELETE CASCADE,
    message    BOOLEAN NOT NULL DEFAULT TRUE,
    audio      BOOLEAN NOT NULL DEFAULT TRUE,
    video      BOOLEAN NOT NULL DEFAULT TRUE,
    photo      BOOLEAN NOT NULL DEFAULT TRUE,
    document   BOOLEAN NOT NULL DEFAULT TRUE,
    sticker    BOOLEAN NOT NULL DEFAULT TRUE,
    gif        BOOLEAN NOT NULL DEFAULT TRUE
);

-- Templates
CREATE TABLE caption_templates (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id BIGINT NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    payload    JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE post_templates (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    payload    JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Operação
CREATE TABLE scheduled_posts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id      BIGINT NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    owner_id        BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    payload         JSONB NOT NULL,
    schedule_type   TEXT NOT NULL,
    scheduled_at    TIMESTAMPTZ,
    next_run_at     TIMESTAMPTZ,
    repeat_days     JSONB,
    repeat_until    TIMESTAMPTZ,
    queue_group_id  UUID,
    queue_position  INT NOT NULL DEFAULT 0,
    loop_queue      BOOLEAN NOT NULL DEFAULT FALSE,
    pin_message     BOOLEAN NOT NULL DEFAULT FALSE,
    auto_delete_min INT NOT NULL DEFAULT 0,
    interval_min    INT,
    window_start    TEXT,
    window_end      TEXT,
    status          TEXT NOT NULL DEFAULT 'pending',
    claimed_at      TIMESTAMPTZ,
    last_error      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_scheduled_next_run ON scheduled_posts (next_run_at) WHERE status = 'pending';
CREATE INDEX idx_scheduled_channel_status ON scheduled_posts (channel_id, status);

CREATE TABLE auto_delete_posts (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id          BIGINT NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    telegram_message_id INT NOT NULL,
    delete_at           TIMESTAMPTZ NOT NULL,
    status              TEXT NOT NULL DEFAULT 'pending',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_auto_delete_at ON auto_delete_posts (delete_at) WHERE status = 'pending';

CREATE TABLE channel_events (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id          BIGINT NOT NULL,
    channel_title       TEXT,
    owner_id            BIGINT,
    actor_id            BIGINT,
    source              TEXT NOT NULL,
    event_type          TEXT NOT NULL,
    status              TEXT NOT NULL,
    message_type        TEXT,
    telegram_message_id INT,
    session_id          UUID,
    error_message       TEXT,
    metadata            JSONB,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_channel_events_channel_created ON channel_events (channel_id, created_at DESC);
CREATE INDEX idx_channel_events_owner_created ON channel_events (owner_id, created_at DESC);
CREATE INDEX idx_channel_events_created ON channel_events (created_at);

-- Monetização
CREATE TABLE subscriptions (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    BIGINT NOT NULL UNIQUE REFERENCES users (user_id) ON DELETE CASCADE,
    plan       TEXT NOT NULL,
    status     TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ,
    auto_renew BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE payment_intents (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    provider    TEXT NOT NULL CHECK (provider IN ('stars', 'livepix')),
    amount      INT NOT NULL,
    currency    TEXT NOT NULL,
    status      TEXT NOT NULL,
    external_id TEXT,
    payload     JSONB,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    paid_at     TIMESTAMPTZ
);
CREATE INDEX idx_payment_intents_user ON payment_intents (user_id);
CREATE INDEX idx_payment_intents_external ON payment_intents (external_id);

CREATE TABLE refunds (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_intent_id UUID NOT NULL REFERENCES payment_intents (id) ON DELETE CASCADE,
    amount            INT NOT NULL,
    reason            TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE premium_features (
    key         TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT,
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    price       INT NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Contas Telegram (MTProto)
CREATE TABLE connected_accounts (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    telegram_user_id BIGINT NOT NULL,
    username         TEXT,
    first_name       TEXT,
    session          BYTEA NOT NULL,
    status           TEXT NOT NULL DEFAULT 'active',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_connected_accounts_user ON connected_accounts (user_id);

CREATE TABLE connected_account_channels (
    account_id UUID NOT NULL REFERENCES connected_accounts (id) ON DELETE CASCADE,
    channel_id BIGINT NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    PRIMARY KEY (account_id, channel_id)
);

CREATE TABLE admin_mtproto_accounts (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    telegram_user_id BIGINT NOT NULL,
    username         TEXT,
    phone            TEXT,
    session          BYTEA NOT NULL,
    enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Mídia / emoji / votos
CREATE TABLE emojis (
    emoji_id   TEXT PRIMARY KEY,
    file_type  TEXT NOT NULL DEFAULT '.webp',
    size_bytes INT,
    storage    TEXT NOT NULL DEFAULT 'db',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_emoji_access (
    user_id    BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    emoji_id   TEXT NOT NULL REFERENCES emojis (emoji_id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, emoji_id)
);

CREATE TABLE votes (
    id                BIGSERIAL PRIMARY KEY,
    chat_id           BIGINT NOT NULL,
    message_id        INT,
    inline_message_id TEXT,
    user_id           BIGINT NOT NULL,
    emoji             TEXT NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_votes_target_user ON votes (chat_id, message_id, coalesce(inline_message_id, ''), user_id);
CREATE INDEX idx_votes_count ON votes (chat_id, message_id, emoji);
