-- Upgrade 10: TOTP 2FA challenge support & branded PopDeploy Personal Access Tokens (popd_*)
-- Idempotent enhancement on top of user_mfa (015) and api_tokens (011).

ALTER TABLE user_mfa
    ADD COLUMN IF NOT EXISTS last_verified_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

CREATE INDEX IF NOT EXISTS idx_user_mfa_enabled
    ON user_mfa(user_id)
    WHERE enabled = TRUE;

CREATE INDEX IF NOT EXISTS idx_api_tokens_user_created
    ON api_tokens(user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_api_tokens_prefix
    ON api_tokens(token_prefix);
