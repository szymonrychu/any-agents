-- +goose Up

ALTER TABLE changes ADD COLUMN lost jsonb NOT NULL DEFAULT '{"count": 0, "foreign": 0, "commits": []}';
COMMENT ON COLUMN changes.lost IS 'writer: gitgate. For a force push the commits of the old head (upstream_sha) that the new head does not have; force is true then.';

-- +goose Down
ALTER TABLE changes DROP COLUMN lost;
