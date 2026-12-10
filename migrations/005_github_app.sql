-- ARVEDEPLOY 005: GitHub sign-in, GitHub App installations, and short-lived
-- auth flow state. Idempotent: the installer re-runs every migration.

-- Users who sign in with GitHub are matched by the immutable numeric GitHub
-- id, never by login (logins can be renamed and reused).
ALTER TABLE users ADD COLUMN IF NOT EXISTS github_id BIGINT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS github_login TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_github_id ON users(github_id) WHERE github_id IS NOT NULL;

-- One row per GitHub App installation linked to this ARVEDEPLOY instance.
CREATE TABLE IF NOT EXISTS github_installations (
    id BIGINT PRIMARY KEY,
    account_login TEXT NOT NULL,
    account_type TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Projects remember which installation grants access to their repository so
-- builds use a short-lived installation token scoped to that installation.
ALTER TABLE projects ADD COLUMN IF NOT EXISTS github_installation_id BIGINT NOT NULL DEFAULT 0;

-- Single-use state for OAuth web login, device login, and app installation.
-- id_hash is SHA-256 of the random id handed to the browser; payload is
-- encrypted with the master key when it carries a secret (device code).
CREATE TABLE IF NOT EXISTS auth_flows (
    id_hash TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('web_login', 'device_login', 'app_install')),
    user_id TEXT NOT NULL DEFAULT '',
    payload BYTEA NOT NULL DEFAULT '\x'::bytea,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_auth_flows_expires_at ON auth_flows(expires_at);

INSERT INTO schema_migrations (version) VALUES (5) ON CONFLICT DO NOTHING;
