-- +migrate Up
CREATE TABLE IF NOT EXISTS users (
    id              BIGSERIAL PRIMARY KEY,
    github_id       BIGINT UNIQUE NOT NULL,
    github_login    TEXT NOT NULL,
    avatar_url      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS api_keys (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    key_prefix      TEXT NOT NULL,
    key_last4       TEXT NOT NULL,
    key_hash        TEXT NOT NULL,
    prefix_hash     TEXT NOT NULL,
    revoked_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS api_keys_prefix_hash_active_idx
    ON api_keys (prefix_hash) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS api_keys_user_id_idx ON api_keys (user_id);

CREATE TABLE IF NOT EXISTS quota_assignments (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rule_name       TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, rule_name)
);

CREATE TABLE IF NOT EXISTS usage_log (
    id              BIGSERIAL PRIMARY KEY,
    api_key_id      BIGINT NOT NULL REFERENCES api_keys(id),
    user_id         BIGINT NOT NULL REFERENCES users(id),
    model           TEXT NOT NULL,
    input_tokens    INTEGER NOT NULL,
    output_tokens   INTEGER NOT NULL,
    cost_usd        NUMERIC(12, 8) NOT NULL,
    status          TEXT NOT NULL,
    latency_ms      INTEGER NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS usage_log_user_created_idx ON usage_log (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS usage_log_apikey_created_idx ON usage_log (api_key_id, created_at DESC);

CREATE OR REPLACE FUNCTION notify_api_key_change() RETURNS TRIGGER AS $$
BEGIN
    PERFORM pg_notify('api_keys_changed', NEW.prefix_hash);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS api_keys_changed_trg ON api_keys;
CREATE TRIGGER api_keys_changed_trg
    AFTER UPDATE OF revoked_at ON api_keys
    FOR EACH ROW EXECUTE FUNCTION notify_api_key_change();
