-- +goose Up
CREATE TABLE session_rooms (
    id                bigserial PRIMARY KEY,
    parent_session_id text NOT NULL,
    tenant            text NOT NULL DEFAULT '',
    name              text NOT NULL UNIQUE,
    seq               integer NOT NULL,
    state             text NOT NULL CHECK (state IN ('pending', 'open', 'archiving', 'archived', 'abandoned')),
    error             text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    archived_at       timestamptz NULL,
    UNIQUE (parent_session_id, seq)
);
COMMENT ON TABLE session_rooms IS 'writer: runs service (run_create allocates) and the rooms reconciler. The any-messages room of a session and the sessions it starts; no foreign key to sessions, so rows survive the delete of a session.';
CREATE UNIQUE INDEX session_rooms_live ON session_rooms (parent_session_id) WHERE state IN ('pending', 'open');

CREATE TABLE session_room_members (
    id         bigserial PRIMARY KEY,
    room_id    bigint NOT NULL REFERENCES session_rooms (id) ON DELETE CASCADE,
    run_id     bigint NULL,
    session_id text NULL,
    role       text NOT NULL CHECK (role IN ('parent', 'child')),
    state      text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'joined', 'removed', 'gone', 'refused', 'remove_failed')),
    error      text NOT NULL DEFAULT '',
    UNIQUE (room_id, session_id),
    UNIQUE (room_id, run_id)
);
COMMENT ON TABLE session_room_members IS 'writer: runs service (run_create allocates) and the rooms reconciler. A child is keyed by its run until the run has a session; no foreign keys.';
CREATE INDEX session_room_members_session ON session_room_members (session_id) WHERE session_id IS NOT NULL;
CREATE INDEX session_room_members_run ON session_room_members (run_id) WHERE run_id IS NOT NULL;

-- +goose Down
DROP TABLE session_room_members;
DROP TABLE session_rooms;
