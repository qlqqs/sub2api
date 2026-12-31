-- Plugin-owned settings and recovery state survive process restarts.
CREATE SEQUENCE IF NOT EXISTS scheduling_control_generation_seq;
CREATE TABLE IF NOT EXISTS scheduling_control_accounts (
 account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 plugin_id BIGINT NOT NULL REFERENCES sub2api_plugin_installations(id) ON DELETE RESTRICT,
 original JSONB NOT NULL,
 applied JSONB NOT NULL,
 generation BIGINT NOT NULL DEFAULT nextval('scheduling_control_generation_seq'),
 fault BOOLEAN NOT NULL DEFAULT FALSE,
 fault_code INTEGER NOT NULL DEFAULT 0,
 ttft_ms DOUBLE PRECISION,
 ttft_at TIMESTAMPTZ,
 next_probe_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 probe_until TIMESTAMPTZ,
 probe_config TEXT,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS scheduling_control_plugin_idx ON scheduling_control_accounts(plugin_id);
