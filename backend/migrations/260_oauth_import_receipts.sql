-- Durable outcomes contain no passwords, TOTP seeds, mailbox links or tokens.
CREATE TABLE IF NOT EXISTS oauth_import_receipts (
 owner_id BIGINT NOT NULL REFERENCES users(id),
 job_id UUID NOT NULL,
 line INTEGER NOT NULL CHECK(line > 0),
 total_rows INTEGER NOT NULL CHECK(total_rows BETWEEN 1 AND 100),
 account_id BIGINT REFERENCES accounts(id) ON DELETE SET NULL,
 email TEXT NOT NULL,
 workspace_id TEXT NOT NULL,
 workspace_kind TEXT NOT NULL DEFAULT '',
 proxy_id BIGINT NOT NULL,
 group_ids JSONB NOT NULL DEFAULT '[]',
 action TEXT NOT NULL CHECK(action IN ('created','updated','skipped')),
 token_fingerprint TEXT NOT NULL,
 cache_synced BOOLEAN NOT NULL DEFAULT FALSE,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY(owner_id,job_id,line)
);
