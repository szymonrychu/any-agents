-- +goose Up
ALTER TABLE runs ADD COLUMN not_after timestamptz NULL;
COMMENT ON COLUMN runs.not_after IS 'writer: queue service (enqueue). A run still queued after this time is cancelled as stale instead of started.';

-- +goose Down
ALTER TABLE runs DROP COLUMN not_after;
