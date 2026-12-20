-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION purge_runs(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    UPDATE runs SET parent_run_id = NULL
        WHERE parent_run_id IN (SELECT id FROM runs WHERE state IN ('succeeded', 'failed', 'cancelled') AND COALESCE(finished_at, updated_at) < older_than);
    DELETE FROM runs WHERE state IN ('succeeded', 'failed', 'cancelled') AND COALESCE(finished_at, updated_at) < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION purge_runs;
