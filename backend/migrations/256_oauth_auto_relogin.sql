CREATE TABLE IF NOT EXISTS oauth_auto_relogin (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    encrypted_login TEXT NOT NULL DEFAULT '',
    proxy_id BIGINT,
    revision BIGINT NOT NULL DEFAULT 1,
    state TEXT NOT NULL DEFAULT 'disabled',
    reason TEXT NOT NULL DEFAULT '',
    source_error TEXT NOT NULL DEFAULT '',
    committed_version BIGINT NOT NULL DEFAULT 0,
    lease_until TIMESTAMPTZ,
    last_attempt TIMESTAMPTZ,
    last_success TIMESTAMPTZ
);
