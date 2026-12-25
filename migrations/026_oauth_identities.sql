-- 026_oauth_identities.sql: OAuth 2.0 sign-in identities (GitHub & Google) and oauth_exchange auth tokens
-- Idempotent: safe to run repeatedly.

CREATE TABLE IF NOT EXISTS user_oauth_identities (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider TEXT NOT NULL CHECK (provider IN ('github', 'google')),
    provider_user_id TEXT NOT NULL,
    email TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (provider, provider_user_id)
);

CREATE INDEX IF NOT EXISTS idx_user_oauth_identities_user_id ON user_oauth_identities(user_id);

-- Expand auth_tokens.purpose CHECK constraint to also allow 'oauth_exchange' (idempotent).
DO $$
DECLARE
    cname TEXT;
BEGIN
    FOR cname IN
        SELECT con.conname
        FROM pg_constraint con
        JOIN pg_class rel ON rel.oid = con.conrelid
        JOIN pg_namespace nsp ON nsp.oid = rel.relnamespace
        WHERE nsp.nspname = current_schema()
          AND rel.relname = 'auth_tokens'
          AND con.contype = 'c'
          AND pg_get_constraintdef(con.oid) LIKE '%purpose%'
    LOOP
        EXECUTE format('ALTER TABLE auth_tokens DROP CONSTRAINT IF EXISTS %I', cname);
    END LOOP;

    ALTER TABLE auth_tokens
        ADD CONSTRAINT auth_tokens_purpose_check
        CHECK (purpose IN ('email_verify', 'password_reset', 'oauth_exchange'));
END $$;
