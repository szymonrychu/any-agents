-- +goose Up

CREATE TABLE events (
    id           bigserial PRIMARY KEY,
    type         text NOT NULL,
    at           timestamptz NOT NULL DEFAULT now(),
    subject_kind text NOT NULL DEFAULT '',
    subject_id   text NOT NULL DEFAULT '',
    actor        jsonb NULL,
    data         jsonb NOT NULL DEFAULT '{}'
);
COMMENT ON TABLE events IS 'writer: every component, through store.AppendEvent, in the same transaction as the change the row describes. id is the SSE cursor. AppendEvent takes a lock until commit, so ids are in commit order and a reader never skips a row. NOTIFY is only a hint.';

CREATE TABLE audit (
    id      bigserial PRIMARY KEY,
    at      timestamptz NOT NULL DEFAULT now(),
    actor   jsonb NOT NULL,
    action  text NOT NULL,
    target  text NOT NULL DEFAULT '',
    result  text NOT NULL,
    detail  jsonb NOT NULL DEFAULT '{}'
);
COMMENT ON TABLE audit IS 'writer: operation wrapper (internal/ops), for every write and every refused call. Never holds secret values.';
CREATE INDEX audit_at ON audit (at);

CREATE TABLE visits (
    id      bigserial PRIMARY KEY,
    at      timestamptz NOT NULL DEFAULT now(),
    subject text NOT NULL,
    kind    text NOT NULL,
    target  text NOT NULL DEFAULT ''
);
COMMENT ON TABLE visits IS 'writer: api. What a person opened (session, change, run), for recent items.';
CREATE INDEX visits_subject ON visits (subject, at DESC);

-- Retention. Each function deletes and returns how many rows it removed.

-- +goose StatementBegin
CREATE FUNCTION purge_deliveries(now_at timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM deliveries WHERE retain_until < now_at;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION purge_events(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM events WHERE at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION purge_audit(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM audit WHERE at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION purge_idempotency_keys(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM idempotency_keys WHERE created_at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION purge_visits(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM visits WHERE at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION purge_quotas(older_than timestamptz) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
    DELETE FROM quotas WHERE started_at < older_than;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION purge_quotas, purge_visits, purge_idempotency_keys, purge_audit, purge_events, purge_deliveries;
DROP TABLE visits, audit, events;
