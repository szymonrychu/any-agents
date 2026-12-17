-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION purge_transcripts(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM session_items WHERE at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd
CREATE INDEX session_items_at ON session_items (at);
ALTER TABLE sessions ADD COLUMN history_fetched_at timestamptz NULL;
COMMENT ON COLUMN sessions.history_fetched_at IS 'When the turns kagent had of a session this service did not start were stored; null until then.';

-- +goose Down
ALTER TABLE sessions DROP COLUMN history_fetched_at;
DROP INDEX session_items_at;
DROP FUNCTION purge_transcripts;
