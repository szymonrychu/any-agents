-- +goose Up

ALTER TABLE runs ADD COLUMN stop_failures int NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN stop_retry_until timestamptz NULL;
ALTER TABLE runs ADD COLUMN last_stop_error text NOT NULL DEFAULT '';
COMMENT ON COLUMN runs.stop_failures IS 'writer: dispatcher. Stops of the session of a cancelled run that failed; the run and its slot stay held until one works.';

-- 'sending' marks an attempt whose message may have been sent; a 'pending' one never was.
ALTER TABLE run_attempts DROP CONSTRAINT run_attempts_state_check;
ALTER TABLE run_attempts ADD CONSTRAINT run_attempts_state_check CHECK (state IN ('pending', 'sending', 'verifying', 'started', 'ended'));

-- +goose Down
ALTER TABLE run_attempts DROP CONSTRAINT run_attempts_state_check;
ALTER TABLE run_attempts ADD CONSTRAINT run_attempts_state_check CHECK (state IN ('pending', 'verifying', 'started', 'ended'));
ALTER TABLE runs DROP COLUMN last_stop_error, DROP COLUMN stop_retry_until, DROP COLUMN stop_failures;
