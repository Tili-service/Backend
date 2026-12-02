ALTER TABLE store
    ADD COLUMN IF NOT EXISTS sumup_refresh_token VARCHAR(255);