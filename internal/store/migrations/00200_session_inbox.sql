-- +goose Up
CREATE TABLE session_inbox (
    id         text PRIMARY KEY,
    session_id text NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    text       text NOT NULL,
    lane       text NOT NULL DEFAULT 'regular' CHECK (lane IN ('regular', 'interrupt')),
    state      text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'claimed', 'delivered', 'refused', 'expired')),
    reason     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    claimed_at timestamptz NULL,
    ended_at   timestamptz NULL
);
COMMENT ON TABLE session_inbox IS 'writer: sessions service (session_send inserts and expires a pending row, session_inbox_poll claims, session_inbox_ack ends). Messages for the live turn of a session that a PTY harness pulls with session_inbox_poll; a poll moves the rows it returns from pending to claimed in one statement, so no message is handed out twice; the id of a send with an idempotency key is derived from the key.';
CREATE INDEX session_inbox_pending ON session_inbox (session_id, state, created_at);

CREATE TABLE session_inbox_pollers (
    session_id text PRIMARY KEY REFERENCES sessions (id) ON DELETE CASCADE,
    polled_at  timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE session_inbox_pollers IS 'writer: sessions service (session_inbox_poll). When a harness last polled the inbox of a session; session_send tries the inbox only for a session that polled lately, so other agents are never held up.';

-- +goose StatementBegin
CREATE FUNCTION purge_session_inbox(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM session_inbox_pollers WHERE polled_at < older_than;
    DELETE FROM session_inbox WHERE created_at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION purge_session_inbox;
DROP TABLE session_inbox_pollers;
DROP TABLE session_inbox;
