-- Model settings are additive so older workers remain compatible during reload.
ALTER TABLE pool_settings
    ADD COLUMN IF NOT EXISTS math_model text NOT NULL DEFAULT 'gpt-6.3-astra',
    ADD COLUMN IF NOT EXISTS math_reasoning_effort text NOT NULL DEFAULT 'low';
ALTER TABLE pool_math_history
    ADD COLUMN IF NOT EXISTS reasoning_effort text NOT NULL DEFAULT '';
