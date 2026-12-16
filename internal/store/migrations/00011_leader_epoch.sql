-- +goose Up
-- The fencing epoch of the leader. Taking the lead adds one; every transaction of a leader-only
-- loop reads it with FOR SHARE, so a replica that lost the lead can no longer commit, and a new
-- leader waits for the transactions of the old one that are still open.
CREATE TABLE leader_epoch (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    epoch    bigint NOT NULL DEFAULT 0,
    holder   text NOT NULL DEFAULT '',
    at       timestamptz NOT NULL DEFAULT now()
);
INSERT INTO leader_epoch DEFAULT VALUES;
COMMENT ON TABLE leader_epoch IS 'writer: the leader election (internal/app), once per term. One row: the epoch of the current leader; transactions of leader-only loops check it.';

-- +goose Down
DROP TABLE leader_epoch;
