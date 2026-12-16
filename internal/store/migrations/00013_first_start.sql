-- +goose Up
CREATE TABLE first_start (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    at       timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE first_start IS 'writer: internal/app, once. START_PAUSED counts only while there is no row. A database that was in use before this table came gets its row here.';
INSERT INTO first_start (at) SELECT now()
    WHERE EXISTS (SELECT 1 FROM runs) OR EXISTS (SELECT 1 FROM sessions) OR EXISTS (SELECT 1 FROM audit) OR EXISTS (SELECT 1 FROM queue_pauses);

ALTER TABLE schedule_fires ADD COLUMN reason text NOT NULL DEFAULT '';
COMMENT ON COLUMN schedule_fires.reason IS 'writer: internal/schedules. Why a fire time was skipped, or what is special about the run it made.';

-- +goose Down
ALTER TABLE schedule_fires DROP COLUMN reason;
DROP TABLE first_start;
