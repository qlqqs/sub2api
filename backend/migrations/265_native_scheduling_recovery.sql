-- The controller now writes the native scheduling switch. Authentication
-- recovery must remember the administrator baseline, not a temporary tier pause.
CREATE OR REPLACE FUNCTION oauth_relogin_capture_schedule() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status IS DISTINCT FROM 'error' AND NEW.status='error' THEN
        UPDATE oauth_auto_relogin SET restore_schedulable=COALESCE((
            SELECT (s.original->>'schedulable')::boolean
            FROM scheduling_control_accounts s JOIN sub2api_plugin_installations p ON p.id=s.plugin_id
            WHERE s.account_id=NEW.id AND NOT s.group_scoped AND p.state='enabled'
              AND OLD.schedulable IS NOT DISTINCT FROM (s.applied->>'schedulable')::boolean
        ),OLD.schedulable) WHERE account_id=NEW.id;
    END IF;
    RETURN NEW;
END;
$$;
