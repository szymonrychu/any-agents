-- +goose Up

CREATE TABLE turn_usage (
    id                  bigserial PRIMARY KEY,
    session_id          text NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    turn_id             text NOT NULL,
    model               text NOT NULL DEFAULT '',
    agent               text NOT NULL DEFAULT '',
    input_tokens        bigint NOT NULL DEFAULT 0,
    output_tokens       bigint NOT NULL DEFAULT 0,
    reasoning_tokens    bigint NOT NULL DEFAULT 0,
    cached_input_tokens bigint NOT NULL DEFAULT 0,
    at                  timestamptz NOT NULL,
    UNIQUE (session_id, turn_id, model)
);
COMMENT ON TABLE turn_usage IS 'writer: session watcher. The token usage kagent reports for a turn (a task), one row per model; a later reading of the same turn replaces the row, because kagent reports the usage of the whole task.';
CREATE INDEX turn_usage_at ON turn_usage (at);

-- +goose Down
DROP TABLE turn_usage;
