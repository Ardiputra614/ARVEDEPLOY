-- ARVEDEPLOY 006: allow PHP presets (Laravel, WordPress). Idempotent: the
-- installer re-runs every migration.
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_preset_check;
ALTER TABLE projects ADD CONSTRAINT projects_preset_check CHECK (preset IN (
    'react-static', 'go-binary', 'go-container', 'nextjs-node', 'go-react-embedded',
    'laravel', 'wordpress'
));
