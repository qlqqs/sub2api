CREATE TABLE IF NOT EXISTS pool_settings (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    math_enabled boolean NOT NULL DEFAULT false,
    poll_minutes integer NOT NULL DEFAULT 5 CHECK (poll_minutes BETWEEN 1 AND 1440),
    questions jsonb NOT NULL DEFAULT '[{"question":"计算 48 ÷ (6 + 2) × 3 的结果。","expected_answer":"18"}]'::jsonb,
    math_revision bigint NOT NULL DEFAULT 1,
    auto_relogin_enabled boolean NOT NULL DEFAULT false
);
-- Keep existing opt-ins running after an upgrade.
INSERT INTO pool_settings (id, auto_relogin_enabled)
SELECT true, EXISTS (SELECT 1 FROM oauth_auto_relogin WHERE enabled) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS pool_math_accounts (
    account_id bigint PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    last_status text NOT NULL DEFAULT 'pending' CHECK (last_status IN ('pending','normal','degraded')),
    revision bigint NOT NULL,
    lease bigint NOT NULL DEFAULT 1,
    lease_until timestamptz,
    last_checked_at timestamptz,
    question_index integer NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS pool_math_history (
    id bigserial PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    status text NOT NULL CHECK (status IN ('normal','degraded','inconclusive')),
    question text NOT NULL,
    expected_answer text NOT NULL,
    actual_answer text NOT NULL
);
CREATE INDEX IF NOT EXISTS pool_math_history_account_idx ON pool_math_history(account_id, id DESC);

-- Extra is also edited and imported by administrators. Derive this one key from
-- the verified result on every replacement, including newly created shadows.
CREATE OR REPLACE FUNCTION pool_math_account_extra() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE result text;
BEGIN
    IF NEW.platform = 'openai' AND NEW.type = 'oauth' THEN
        SELECT last_status INTO result FROM pool_math_accounts
            WHERE account_id = COALESCE(NEW.parent_account_id, NEW.id);
    END IF;
    IF result IN ('normal','degraded') THEN
        NEW.extra := jsonb_set(COALESCE(NEW.extra, '{}'::jsonb), '{pool_math_status}', to_jsonb(result));
    ELSIF NEW.extra ? 'pool_math_status' THEN
        NEW.extra := NEW.extra - 'pool_math_status';
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS pool_math_account_extra_sync ON accounts;
CREATE TRIGGER pool_math_account_extra_sync BEFORE INSERT OR UPDATE OF extra, parent_account_id, platform, type ON accounts
    FOR EACH ROW EXECUTE FUNCTION pool_math_account_extra();
