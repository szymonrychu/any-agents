-- +goose Up
ALTER TABLE runs ADD COLUMN project_id text NULL;
COMMENT ON COLUMN runs.project_id IS 'writer: queue service (enqueue, retry); the leader backfills NULL rows. The project of the run agent; the free text project column is separate.';
ALTER TABLE sessions ADD COLUMN project_id text NULL;
COMMENT ON COLUMN sessions.project_id IS 'writer: sessions service (adopt, watcher ensure); the leader backfills NULL rows. The project the session is bound to.';

-- +goose Down
ALTER TABLE sessions DROP COLUMN project_id;
ALTER TABLE runs DROP COLUMN project_id;
