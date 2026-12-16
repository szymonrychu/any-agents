-- +goose Up

ALTER TABLE changes
    ADD COLUMN repo_url       text NOT NULL DEFAULT '',
    ADD COLUMN agent          text NOT NULL DEFAULT '',
    ADD COLUMN thread_id      bigint NULL,
    ADD COLUMN warnings       jsonb NOT NULL DEFAULT '[]',
    ADD COLUMN warning_totals jsonb NOT NULL DEFAULT '[]',
    ADD COLUMN hidden         jsonb NOT NULL DEFAULT '{"count": 0, "places": []}',
    ADD COLUMN updated_at     timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN content_gone   boolean NOT NULL DEFAULT false,
    ADD COLUMN push_attempts  int NOT NULL DEFAULT 0,
    ADD COLUMN push_after     timestamptz NULL,
    ADD COLUMN push_started_at timestamptz NULL,
    ADD COLUMN notice         text NOT NULL DEFAULT '',
    ADD COLUMN notice_tries   int NOT NULL DEFAULT 0,
    ADD COLUMN notice_after   timestamptz NULL;
COMMENT ON COLUMN changes.upstream_sha IS 'The ref on the forge when the agent pushed (empty: it did not exist). The push after approval has a lease on it. A stale change holds the value that was found instead.';
COMMENT ON COLUMN changes.thread_id IS 'The first change of a chain in which each newer push replaced a waiting one; their review comments are shown together.';
COMMENT ON COLUMN changes.content_gone IS 'The retention removed refs/held/<id> from the mirror: the diff can no longer be read.';
COMMENT ON COLUMN changes.push_after IS 'When the next try of the push to the forge is due.';
COMMENT ON COLUMN changes.push_started_at IS 'Set before git pushes to the forge, cleared when the outcome is known. Found set again, the result of that push is unknown.';
COMMENT ON COLUMN changes.notice IS 'The message to the session that is still to be sent; notice_after is when, NULL when none is due.';
ALTER TABLE change_files ADD COLUMN position int NOT NULL DEFAULT 0;

-- At most one change of a ref waits for a decision.
CREATE UNIQUE INDEX changes_one_pending ON changes (repo_url, ref) WHERE state = 'pending';
CREATE INDEX changes_push ON changes (push_after) WHERE state IN ('approved', 'pushing');
CREATE INDEX changes_notice ON changes (notice_after) WHERE notice_after IS NOT NULL;
CREATE INDEX changes_thread ON changes (thread_id);

-- +goose Down
DROP INDEX changes_thread, changes_notice, changes_push, changes_one_pending;
ALTER TABLE change_files DROP COLUMN position;
COMMENT ON COLUMN changes.upstream_sha IS NULL;
ALTER TABLE changes DROP COLUMN notice_after, DROP COLUMN notice_tries, DROP COLUMN notice, DROP COLUMN push_started_at, DROP COLUMN push_after,
    DROP COLUMN push_attempts, DROP COLUMN content_gone, DROP COLUMN updated_at, DROP COLUMN warnings, DROP COLUMN warning_totals, DROP COLUMN hidden,
    DROP COLUMN thread_id, DROP COLUMN agent, DROP COLUMN repo_url;
