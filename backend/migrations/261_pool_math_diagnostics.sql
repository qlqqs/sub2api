-- Preserve old writers and history while exposing bounded probe diagnostics.
ALTER TABLE pool_math_history
    ADD COLUMN IF NOT EXISTS reason text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS http_status integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS model text NOT NULL DEFAULT '';
