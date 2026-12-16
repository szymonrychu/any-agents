-- +goose Up

CREATE TABLE sessions (
    id                 text PRIMARY KEY,
    name               text NOT NULL DEFAULT '',
    agent              text NOT NULL DEFAULT '',
    state              text NOT NULL CHECK (state IN ('idle', 'working', 'waiting_input', 'waiting_approval',
                           'stalled', 'crashed', 'failed', 'deleted')),
    run_id             bigint NULL REFERENCES runs (id) ON DELETE SET NULL,
    parent_session_id  text NULL REFERENCES sessions (id) ON DELETE SET NULL,
    root_session_id    text NOT NULL,
    project            text NOT NULL DEFAULT '',
    creator            text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL,
    last_activity_at   timestamptz NOT NULL,
    current_activity   jsonb NULL,
    cause              text NOT NULL DEFAULT '',
    updated_at         timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE sessions IS 'writer: session watcher. A mirror of the kagent sessions, with the parent and root of the session tree that kagent does not keep.';
CREATE INDEX sessions_root ON sessions (root_session_id);
CREATE INDEX sessions_parent ON sessions (parent_session_id) WHERE parent_session_id IS NOT NULL;
CREATE INDEX sessions_run ON sessions (run_id) WHERE run_id IS NOT NULL;

CREATE TABLE session_items (
    id             bigserial PRIMARY KEY,
    session_id     text NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    item_id        text NOT NULL,
    seq            bigint NOT NULL,
    turn_id        text NOT NULL DEFAULT '',
    at             timestamptz NOT NULL,
    role           text NOT NULL CHECK (role IN ('user', 'agent', 'system')),
    kind           text NOT NULL CHECK (kind IN ('text', 'thought', 'tool_call', 'tool_result', 'status', 'error')),
    text           text NULL,
    tool           jsonb NULL,
    parent_item_id text NOT NULL DEFAULT '',
    subagent_id    text NOT NULL DEFAULT '',
    truncated      boolean NOT NULL DEFAULT false,
    UNIQUE (session_id, item_id),
    UNIQUE (session_id, seq)
);
COMMENT ON TABLE session_items IS 'writer: session watcher. The transcript. seq is the cursor of one session and never changes; a re-read of the same item id is a no-op.';

CREATE TABLE approvals (
    id         bigserial PRIMARY KEY,
    kind       text NOT NULL CHECK (kind IN ('push', 'tool', 'question')),
    state      text NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'expired', 'superseded')),
    session_id text NOT NULL DEFAULT '',
    run_id     bigint NULL REFERENCES runs (id) ON DELETE SET NULL,
    title      text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    decided_at timestamptz NULL,
    decided_by text NOT NULL DEFAULT '',
    comment    text NOT NULL DEFAULT '',
    change_id  bigint NULL,
    tools      jsonb NULL,
    questions  jsonb NULL
);
COMMENT ON TABLE approvals IS 'writer: approval service (git gate and session watcher create; the decision call decides). A person decides; an agent identity never does.';
CREATE INDEX approvals_pending ON approvals (created_at) WHERE state = 'pending';

CREATE TABLE changes (
    id            bigserial PRIMARY KEY,
    approval_id   bigint NULL REFERENCES approvals (id) ON DELETE SET NULL,
    session_id    text NOT NULL DEFAULT '',
    run_id        bigint NULL REFERENCES runs (id) ON DELETE SET NULL,
    repository    text NOT NULL,
    ref           text NOT NULL,
    base_sha      text NOT NULL DEFAULT '',
    head_sha      text NOT NULL,
    upstream_sha  text NOT NULL DEFAULT '',
    force         boolean NOT NULL DEFAULT false,
    state         text NOT NULL CHECK (state IN ('pending', 'approved', 'pushing', 'pushed', 'rejected',
                      'superseded', 'stale', 'failed')),
    title         text NOT NULL DEFAULT '',
    commits       jsonb NOT NULL DEFAULT '[]',
    additions     int NOT NULL DEFAULT 0,
    deletions     int NOT NULL DEFAULT 0,
    version       int NOT NULL DEFAULT 1,
    target_branch text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL,
    pushed_at     timestamptz NULL,
    push_error    text NOT NULL DEFAULT ''
);
COMMENT ON TABLE changes IS 'writer: git gate. A push held for approval; version grows with every new push to the same ref while it waits.';
CREATE INDEX changes_state ON changes (state, created_at);
CREATE INDEX changes_session ON changes (session_id);

CREATE TABLE change_files (
    change_id  bigint NOT NULL REFERENCES changes (id) ON DELETE CASCADE,
    path       text NOT NULL,
    old_path   text NOT NULL DEFAULT '',
    status     text NOT NULL,
    additions  int NOT NULL DEFAULT 0,
    deletions  int NOT NULL DEFAULT 0,
    "binary"   boolean NOT NULL DEFAULT false,
    generated  boolean NOT NULL DEFAULT false,
    too_large  boolean NOT NULL DEFAULT false,
    PRIMARY KEY (change_id, path)
);
COMMENT ON TABLE change_files IS 'writer: git gate. The files of a change with their stats.';

CREATE TABLE change_comments (
    id         bigserial PRIMARY KEY,
    change_id  bigint NOT NULL REFERENCES changes (id) ON DELETE CASCADE,
    path       text NOT NULL,
    side       text NOT NULL CHECK (side IN ('old', 'new')),
    line       int NOT NULL,
    body       text NOT NULL,
    head_sha   text NOT NULL,
    author     text NOT NULL,
    created_at timestamptz NOT NULL,
    deleted_at timestamptz NULL
);
COMMENT ON TABLE change_comments IS 'writer: api (change_comment_add, change_comment_delete). Review comments on a change; a reject sends the open ones to the agent.';
CREATE INDEX change_comments_change ON change_comments (change_id, id);

CREATE TABLE change_views (
    change_id bigint NOT NULL REFERENCES changes (id) ON DELETE CASCADE,
    viewer    text NOT NULL,
    path      text NOT NULL,
    head_sha  text NOT NULL,
    viewed_at timestamptz NOT NULL,
    PRIMARY KEY (change_id, viewer, path)
);
COMMENT ON TABLE change_views IS 'writer: api (change_viewed_set). Which files of which head a person marked as viewed; a new head invalidates the mark.';

-- +goose Down
DROP TABLE change_views, change_comments, change_files, changes, approvals, session_items, sessions;
