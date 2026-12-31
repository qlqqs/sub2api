-- Group-scoped records own only telemetry. Legacy records retain their original
-- values until the host restores each owned field on conversion or disable.
ALTER TABLE scheduling_control_accounts
    ADD COLUMN IF NOT EXISTS group_scoped BOOLEAN NOT NULL DEFAULT FALSE;
