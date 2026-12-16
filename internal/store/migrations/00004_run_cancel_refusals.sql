-- +goose Up

ALTER TABLE runs ADD COLUMN cancel_requested_at timestamptz NULL;
ALTER TABLE runs ADD COLUMN refusals int NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN last_refusal text NOT NULL DEFAULT '';
COMMENT ON COLUMN runs.cancel_requested_at IS 'writer: queue service (Cancel of a starting run); the dispatcher settles it: it stops the session if one was started, then cancels the run.';
COMMENT ON COLUMN runs.refusals IS 'writer: dispatcher. Starts the agent platform did not accept, in a row; reset when the run starts.';

-- +goose Down
ALTER TABLE runs DROP COLUMN last_refusal, DROP COLUMN refusals, DROP COLUMN cancel_requested_at;
