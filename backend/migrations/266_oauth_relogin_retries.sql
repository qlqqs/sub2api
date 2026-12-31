-- Additive retry state. Existing blocked incidents remain blocked and are not
-- requeued by deployment. Old workers do not select retry_wait rows.
ALTER TABLE oauth_auto_relogin
    ADD COLUMN IF NOT EXISTS retry_count integer NOT NULL DEFAULT 0 CHECK (retry_count BETWEEN 0 AND 2),
    ADD COLUMN IF NOT EXISTS next_retry_at timestamptz,
    ADD COLUMN IF NOT EXISTS attempt_fingerprint text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS oauth_auto_relogin_pending_retry
    ON oauth_auto_relogin(next_retry_at,account_id) WHERE enabled AND state='retry_wait';
