-- Public progress only. Passwords, seeds, mailbox URLs and OAuth grants never
-- enter this table. Plaintext work remains owned by the original process.
CREATE TABLE IF NOT EXISTS oauth_import_jobs (
    job_id uuid PRIMARY KEY,
    owner_id bigint NOT NULL,
    run_id uuid NOT NULL,
    snapshot jsonb NOT NULL,
    done boolean NOT NULL DEFAULT false,
    cancelled boolean NOT NULL DEFAULT false,
    lease_until timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS oauth_import_jobs_live ON oauth_import_jobs(lease_until) WHERE NOT done;
