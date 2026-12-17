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

-- +goose Down
DROP FUNCTION purge_transcripts;
