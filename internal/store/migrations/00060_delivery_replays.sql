-- +goose Up

-- A replay is a delivery row of its own, so the original keeps what became of it.
ALTER TABLE deliveries ADD COLUMN replay_of bigint NULL REFERENCES deliveries (id) ON DELETE SET NULL;
ALTER TABLE deliveries ADD COLUMN replayed_by jsonb NULL;
COMMENT ON COLUMN deliveries.replay_of IS 'writer: hooks. The delivery this one is a replay of; null for what a sender delivered.';
COMMENT ON COLUMN deliveries.replayed_by IS 'writer: hooks. The actor who asked for the replay.';

-- +goose Down
ALTER TABLE deliveries DROP COLUMN replayed_by, DROP COLUMN replay_of;
