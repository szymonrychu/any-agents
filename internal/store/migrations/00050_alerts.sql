-- +goose Up

CREATE TABLE alert_settings (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    settings   jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE alert_settings IS 'writer: alerts service (alert_settings_put). The one row of alert settings; no row means the defaults.';

CREATE TABLE alert_outbox (
    id         bigserial PRIMARY KEY,
    key        text NOT NULL UNIQUE,
    text       text NOT NULL,
    link       text NOT NULL,
    items      text[] NOT NULL,
    state      text NOT NULL CHECK (state IN ('pending', 'sent', 'refused', 'dropped')),
    next_try   timestamptz NOT NULL,
    attempts   int NOT NULL DEFAULT 0,
    reason     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    sent_at    timestamptz NULL
);
CREATE INDEX alert_outbox_open ON alert_outbox (state) WHERE state IN ('pending', 'refused');
COMMENT ON TABLE alert_outbox IS 'writer: alerts loop. One message to the owner with its idempotency key, kept until the connector says Sent; items are the keys of what it announced, so none is announced twice.';

-- +goose Down
DROP TABLE alert_outbox;
DROP TABLE alert_settings;
