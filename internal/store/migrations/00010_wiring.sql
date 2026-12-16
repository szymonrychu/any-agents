-- +goose Up

ALTER TABLE runs ADD COLUMN project text NOT NULL DEFAULT '';
COMMENT ON COLUMN runs.project IS 'writer: queue service (Enqueue). Free text that groups the session tree.';

ALTER TABLE sessions ADD COLUMN archived boolean NOT NULL DEFAULT false;
ALTER TABLE sessions ADD COLUMN next_seq bigint NOT NULL DEFAULT 1;
ALTER TABLE sessions ADD COLUMN turn_id text NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN origin text NOT NULL DEFAULT 'console' CHECK (origin IN ('console', 'unknown'));
COMMENT ON COLUMN sessions.next_seq IS 'writer: session watcher. The seq the next item of the session gets; items are written under the lock of the row.';
COMMENT ON COLUMN sessions.origin IS 'writer: session watcher. console: started through this service; unknown: found in kagent, a root of the session tree.';
CREATE INDEX sessions_activity ON sessions (last_activity_at DESC, id);

-- The highest event id that retention removed, so that a stream cursor below it is too old. A gap in
-- the ids alone says nothing: a rolled back transaction leaves one too.
CREATE TABLE event_floor (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    through  bigint NOT NULL DEFAULT 0
);
INSERT INTO event_floor DEFAULT VALUES;
COMMENT ON TABLE event_floor IS 'writer: purge_events. One row: the highest event id that was purged.';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION purge_events(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint; top bigint;
BEGIN
    SELECT max(id) INTO top FROM events WHERE at < older_than;
    DELETE FROM events WHERE at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    IF top IS NOT NULL THEN
        UPDATE event_floor SET through = greatest(through, top);
    END IF;
    RETURN n;
END $$;
-- +goose StatementEnd

CREATE TABLE loop_beats (
    name  text PRIMARY KEY,
    owner text NOT NULL,
    at    timestamptz NOT NULL
);
COMMENT ON TABLE loop_beats IS 'writer: the background loops of the leader. The time of the last round of each loop, for the health of the dispatcher and the watcher.';

-- +goose Down
DROP TABLE loop_beats;
DROP TABLE event_floor;
ALTER TABLE sessions DROP COLUMN origin, DROP COLUMN turn_id, DROP COLUMN next_seq, DROP COLUMN archived;
ALTER TABLE runs DROP COLUMN project;
