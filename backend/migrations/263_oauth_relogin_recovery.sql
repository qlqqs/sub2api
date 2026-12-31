-- Additive state used by the fork. Existing binaries can continue to read/write
-- their original columns during graceful reload. Unknown old scheduling intent
-- is preserved conservatively, rather than enabling paused accounts.
ALTER TABLE oauth_auto_relogin
    ADD COLUMN IF NOT EXISTS restore_schedulable boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS proxy_fingerprint text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS stage text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS progress jsonb NOT NULL DEFAULT '[]',
    ADD COLUMN IF NOT EXISTS http_status integer NOT NULL DEFAULT 0;
UPDATE oauth_auto_relogin c SET restore_schedulable=a.schedulable FROM accounts a WHERE a.id=c.account_id;

CREATE OR REPLACE FUNCTION oauth_relogin_capture_schedule() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status IS DISTINCT FROM 'error' AND NEW.status='error' THEN
        UPDATE oauth_auto_relogin SET restore_schedulable=OLD.schedulable WHERE account_id=NEW.id;
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS oauth_relogin_capture_schedule ON accounts;
CREATE TRIGGER oauth_relogin_capture_schedule AFTER UPDATE OF status ON accounts
    FOR EACH ROW EXECUTE FUNCTION oauth_relogin_capture_schedule();
