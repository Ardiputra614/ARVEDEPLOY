-- ARVEDEPLOY 003: persist repository full name on projects.
-- Webhook repo/branch lookup previously depended on a repositories row that the
-- API never created, so GitHub auto-deploy silently ignored projects created
-- through the API.

ALTER TABLE projects ADD COLUMN IF NOT EXISTS repo_full_name TEXT NOT NULL DEFAULT '';

UPDATE projects p
SET repo_full_name = r.owner || '/' || r.name
FROM repositories r
WHERE p.repository_id = r.id AND p.repo_full_name = '';

CREATE INDEX IF NOT EXISTS idx_projects_repo_full_name ON projects(repo_full_name);

INSERT INTO schema_migrations (version) VALUES (3) ON CONFLICT DO NOTHING;
