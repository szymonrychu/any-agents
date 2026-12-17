-- +goose Up
CREATE TABLE gate_messages (
    key        text PRIMARY KEY,
    session_id text NOT NULL,
    text       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    tries      int NOT NULL DEFAULT 0,
    after      timestamptz NOT NULL DEFAULT now(),
    ended_at   timestamptz NULL,
    error      text NOT NULL DEFAULT ''
);
COMMENT ON TABLE gate_messages IS 'writer: internal/gatelink. The gate process adds a message for a session, the leader of the server sends it and notes the end. The key makes it one message.';
CREATE INDEX gate_messages_due ON gate_messages (after) WHERE ended_at IS NULL;

-- +goose Down
DROP TABLE gate_messages;
