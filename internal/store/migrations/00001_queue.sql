-- Queue tables. Every table says in its comment which component writes it. Status columns change only
-- through updates that check the status (and for leases, the owner) they expect.

-- +goose Up

CREATE TABLE deliveries (
    id          bigserial PRIMARY KEY,
    provider    text NOT NULL,
    delivery_id text NOT NULL,
    webhook     text NOT NULL DEFAULT '',
    event       text NOT NULL DEFAULT '',
    outcome     text NOT NULL CHECK (outcome IN ('accepted', 'ignored', 'rejected', 'duplicate')),
    reason      text NOT NULL DEFAULT '',
    payload     text NOT NULL DEFAULT '' CHECK (length(payload) <= 4096),
    received_at timestamptz NOT NULL DEFAULT now(),
    retain_until timestamptz NOT NULL,
    UNIQUE (provider, delivery_id)
);
COMMENT ON TABLE deliveries IS 'writer: webhook receiver. One row per webhook delivery, stored before the 202. payload is cut to 4096 bytes. Rows go after retain_until (purge_deliveries).';

CREATE TABLE runs (
    id                  bigserial PRIMARY KEY,
    title               text NOT NULL DEFAULT '',
    agent               text NOT NULL,
    source              text NOT NULL CHECK (source IN ('manual', 'webhook', 'schedule', 'session', 'matrix')),
    source_ref          text NOT NULL DEFAULT '',
    state               text NOT NULL CHECK (state IN ('held', 'queued', 'starting', 'running', 'waiting_approval',
                            'waiting_input', 'recovering', 'succeeded', 'failed', 'cancelled')),
    priority            int NOT NULL DEFAULT 0,
    group_key           text NOT NULL DEFAULT '',
    prompt              text NOT NULL DEFAULT '',
    wait_reason         jsonb NULL,
    session_id          text NOT NULL DEFAULT '',
    parent_run_id       bigint NULL REFERENCES runs (id),
    parent_session_id   text NOT NULL DEFAULT '',
    continue_session_id text NOT NULL DEFAULT '',
    continue_message    text NOT NULL DEFAULT '',
    attempt             int NOT NULL DEFAULT 0,
    max_attempts        int NOT NULL,
    created_by          text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL,
    queued_at           timestamptz NOT NULL,
    started_at          timestamptz NULL,
    finished_at         timestamptz NULL,
    outcome             jsonb NULL,
    event_count         int NOT NULL DEFAULT 0,
    hold_until          timestamptz NULL,
    hold_max_until      timestamptz NULL,
    not_before          timestamptz NULL,
    retry_until         timestamptz NULL,
    retry_code          text NOT NULL DEFAULT '',
    pool                text NOT NULL DEFAULT '',
    slot_until          timestamptz NULL,
    lease_owner         text NOT NULL DEFAULT '',
    lease_until         timestamptz NULL,
    recovery            jsonb NULL,
    updated_at          timestamptz NOT NULL
);
COMMENT ON TABLE runs IS 'writer: queue service and dispatcher (state, lease, wait_reason); the run watcher moves a running run on through queue.Service.Transition. One row is one piece of agent work.';
CREATE INDEX runs_candidates ON runs (priority DESC, queued_at, id) WHERE state = 'queued';
CREATE INDEX runs_held ON runs (hold_until) WHERE state = 'held';
CREATE INDEX runs_starting ON runs (lease_until) WHERE state = 'starting';
CREATE INDEX runs_group ON runs (group_key, agent) WHERE group_key <> '';
CREATE INDEX runs_list ON runs (id DESC);
CREATE INDEX runs_agent_state ON runs (agent, state);

CREATE TABLE run_attempts (
    id         bigserial PRIMARY KEY,
    run_id     bigint NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number     int NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('start', 'continue', 'recover')),
    message_id text NOT NULL,
    state      text NOT NULL CHECK (state IN ('pending', 'verifying', 'started', 'ended')),
    session_id text NOT NULL DEFAULT '',
    turn_id    text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    started_at timestamptz NULL,
    ended_at   timestamptz NULL,
    end_reason text NOT NULL DEFAULT '',
    cause      text NOT NULL DEFAULT '' CHECK (cause IN ('', 'memory_limit', 'crashed', 'silent', 'worker_lost', 'timeout', 'unknown')),
    detail     text NOT NULL DEFAULT '',
    UNIQUE (run_id, number),
    UNIQUE (message_id)
);
COMMENT ON TABLE run_attempts IS 'writer: dispatcher and recovery. message_id (run/<id>/<attempt>) is fixed when the row is inserted, so a restart resends the same id.';

CREATE TABLE run_events (
    id          bigserial PRIMARY KEY,
    run_id      bigint NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    kind        text NOT NULL,
    ref         text NOT NULL DEFAULT '',
    summary     text NOT NULL DEFAULT '',
    prompt      text NOT NULL DEFAULT '',
    delivery_id bigint NULL REFERENCES deliveries (id) ON DELETE SET NULL,
    at          timestamptz NOT NULL
);
COMMENT ON TABLE run_events IS 'writer: queue service (Enqueue). What joined a run: the first event and every later one of the same group.';
CREATE INDEX run_events_run ON run_events (run_id, id);

CREATE TABLE quotas (
    id         bigserial PRIMARY KEY,
    run_id     bigint NOT NULL UNIQUE REFERENCES runs (id) ON DELETE CASCADE,
    agent      text NOT NULL,
    group_key  text NOT NULL,
    started_at timestamptz NOT NULL,
    cleared_at timestamptz NULL
);
COMMENT ON TABLE quotas IS 'writer: dispatcher (one row when a run really started, unique per run) and queue service (reset sets cleared_at). The counters of the quota check.';
CREATE INDEX quotas_count ON quotas (agent, group_key, started_at) WHERE cleared_at IS NULL;

CREATE TABLE queue_pauses (
    agent     text PRIMARY KEY,
    paused_at timestamptz NOT NULL,
    paused_by text NOT NULL DEFAULT '',
    reason    text NOT NULL DEFAULT ''
);
COMMENT ON TABLE queue_pauses IS 'writer: queue service (Pause, Resume). The empty agent pauses every agent.';

CREATE TABLE idempotency_keys (
    key        text PRIMARY KEY,
    run_id     bigint NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL
);
COMMENT ON TABLE idempotency_keys IS 'writer: queue service (Enqueue). A repeated key returns the run it made the first time. Rows go by age (purge_idempotency_keys).';

CREATE TABLE schedule_fires (
    id        bigserial PRIMARY KEY,
    schedule  text NOT NULL,
    fire_time timestamptz NOT NULL,
    run_id    bigint NULL REFERENCES runs (id) ON DELETE SET NULL,
    outcome   text NOT NULL CHECK (outcome IN ('fired', 'skipped', 'caught_up')),
    at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (schedule, fire_time)
);
COMMENT ON TABLE schedule_fires IS 'writer: scheduler. One row per fire of a schedule, unique per fire time, so a restart never fires twice.';

-- +goose Down
DROP TABLE schedule_fires, idempotency_keys, queue_pauses, quotas, run_events, run_attempts, runs, deliveries;
