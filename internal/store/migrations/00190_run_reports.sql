-- +goose Up
CREATE TABLE run_reports (
    run_id     bigint PRIMARY KEY REFERENCES runs (id) ON DELETE CASCADE,
    state      text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sent', 'skipped')),
    target     text NOT NULL DEFAULT '',
    attempts   integer NOT NULL DEFAULT 0,
    error      text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz NULL
);
COMMENT ON TABLE run_reports IS 'writer: queue (finish inserts a pending row for each run that ends) and the report loop. The notice of the end of a run to the session that started it; error holds the reason of a skip or the last error of a send.';
CREATE INDEX run_reports_pending ON run_reports (run_id) WHERE state = 'pending';

-- +goose Down
DROP TABLE run_reports;
