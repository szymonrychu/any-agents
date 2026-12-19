-- +goose Up

CREATE TABLE plugins (
    id          bigserial PRIMARY KEY,
    repo        text NOT NULL,
    ref         text NOT NULL,
    commit      text NOT NULL,
    path        text NOT NULL DEFAULT '',
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    skills      text[] NOT NULL DEFAULT '{}',
    added_by    text NOT NULL,
    added_at    timestamptz NOT NULL,
    UNIQUE (repo, commit, path)
);
COMMENT ON TABLE plugins IS 'writer: plugins service (plugin_add, plugin_delete). The catalogue of scanned plugins: a public GitHub repo at a ref pinned to its resolved commit, with the names of its skills.';

-- +goose Down
DROP TABLE plugins;
