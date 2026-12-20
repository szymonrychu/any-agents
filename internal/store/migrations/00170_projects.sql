-- +goose Up
CREATE TABLE projects (
    id         text PRIMARY KEY,
    title      text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL DEFAULT ''
);
COMMENT ON TABLE projects IS 'writer: projects service (project_create, project_update, project_delete). Console projects, created in the web UI; the declared projects come from configuration and are not stored.';

CREATE TABLE project_repositories (
    forge      text NOT NULL CHECK (forge IN ('github', 'gitlab')),
    path       text NOT NULL,
    project_id text NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    PRIMARY KEY (forge, path)
);
COMMENT ON TABLE project_repositories IS 'writer: projects service. Exact repository paths of a console project, stored lower-cased; the primary key makes a repository belong to one console project.';

-- +goose Down
DROP TABLE project_repositories;
DROP TABLE projects;
