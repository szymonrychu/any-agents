-- +goose Up
ALTER TABLE approvals ADD COLUMN turn_id text NOT NULL DEFAULT '', ADD COLUMN ask text NOT NULL DEFAULT '';
COMMENT ON COLUMN approvals.ask IS 'writer: internal/asks. A digest of what the turn turn_id asks, arguments included: a decision counts only for exactly what the person saw.';
CREATE UNIQUE INDEX approvals_ask ON approvals (session_id, turn_id, ask) WHERE ask <> '';

-- +goose Down
DROP INDEX approvals_ask;
ALTER TABLE approvals DROP COLUMN ask, DROP COLUMN turn_id;
