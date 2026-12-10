-- ARVEDEPLOY source-based deployments
-- Adds build settings to projects and encrypted GitHub credentials.

ALTER TABLE projects ADD COLUMN IF NOT EXISTS output_dir TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN IF NOT EXISTS build_target TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS github_connections (
    id TEXT PRIMARY KEY,
    account TEXT NOT NULL,
    token_ciphertext BYTEA NOT NULL,
    key_version INT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO schema_migrations (version) VALUES (4) ON CONFLICT DO NOTHING;
