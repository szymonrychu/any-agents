-- +goose Up

ALTER TABLE changes ADD COLUMN forwarded boolean NOT NULL DEFAULT false;
COMMENT ON COLUMN changes.forwarded IS 'writer: gitgate. The gate itself pushed this head to the forge; a change that was found already pushed by somebody else is not.';

-- +goose Down
ALTER TABLE changes DROP COLUMN forwarded;
