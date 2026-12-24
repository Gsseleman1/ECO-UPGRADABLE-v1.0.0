-- 019_real_auth.sql: Real user sign-up, passwords, email verification & password reset (Milestone 1)
-- Idempotent: safe to run repeatedly.

-- password_hash was introduced (nullable) in 011; normalize it to NOT NULL DEFAULT ''.
ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash TEXT;
UPDATE users SET password_hash = '' WHERE password_hash IS NULL;
ALTER TABLE users ALTER COLUMN password_hash SET DEFAULT '';
ALTER TABLE users ALTER COLUMN password_hash SET NOT NULL;

-- email_verified: accounts that already existed before this migration (seeded demo accounts
-- and every previously created user) are treated as verified so nothing changes for them.
-- The backfill only runs the first time the column is added, so re-running the migration
-- never verifies accounts that signed up afterwards.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'email_verified'
    ) THEN
        ALTER TABLE users ADD COLUMN email_verified BOOLEAN NOT NULL DEFAULT FALSE;
        ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ;
        UPDATE users SET email_verified = TRUE, email_verified_at = COALESCE(email_verified_at, NOW());
    END IF;
END $$;

ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ;

-- Seeded demo accounts are always verified (covers seeds applied after this migration on fresh databases).
UPDATE users SET email_verified = TRUE, email_verified_at = COALESCE(email_verified_at, NOW())
WHERE id IN ('usr_owner_01', 'usr_admin_02', 'usr_dev_03', 'usr_view_04') AND email_verified = FALSE;

-- JWT sessions issued before this instant are rejected (used to revoke sessions on password reset).
ALTER TABLE users ADD COLUMN IF NOT EXISTS sessions_valid_after TIMESTAMPTZ;

-- Single-use, hashed tokens for email verification and password reset.
CREATE TABLE IF NOT EXISTS auth_tokens (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    purpose TEXT NOT NULL CHECK (purpose IN ('email_verify', 'password_reset')),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_auth_tokens_token_hash ON auth_tokens(token_hash);
CREATE INDEX IF NOT EXISTS idx_auth_tokens_user_id ON auth_tokens(user_id, purpose, created_at DESC);
