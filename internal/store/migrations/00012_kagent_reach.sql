-- +goose Up
-- The one record of when kagent could be reached. Every limit of a run counts reachable time only:
-- the time between two moments minus what kagent_gaps holds of it, minus the end that nobody has
-- seen yet (after ok_at, while down_since is set or the last observation is too old).
CREATE TABLE kagent_reach (
    only_row   boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    ok_at      timestamptz NOT NULL,
    ok_db_at   timestamptz NOT NULL,
    down_since timestamptz NULL
);
COMMENT ON TABLE kagent_reach IS 'writer: internal/reach, the loop of the leader. One row: when kagent last answered (ok_at by the clock of the service, ok_db_at by the clock of the database) and since when it has not (down_since). No row: nobody has looked yet.';

CREATE TABLE kagent_gaps (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    from_at timestamptz NOT NULL,
    to_at   timestamptz NOT NULL,
    CHECK (from_at < to_at)
);
CREATE INDEX kagent_gaps_to ON kagent_gaps (to_at);
COMMENT ON TABLE kagent_gaps IS 'writer: internal/reach. The times in which kagent was not reachable or nobody looked (no leader). They never overlap.';

ALTER TABLE runs ADD COLUMN stop_failing_since timestamptz NULL;
COMMENT ON COLUMN runs.stop_failing_since IS 'writer: dispatcher. When a stop of the session of the run failed first; the limit StopGiveUp counts the reachable time from it.';

-- +goose Down
ALTER TABLE runs DROP COLUMN stop_failing_since;
DROP TABLE kagent_gaps;
DROP TABLE kagent_reach;
