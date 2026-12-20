-- +goose Up
CREATE TABLE project_agents (
    agent      text PRIMARY KEY,
    project_id text NOT NULL REFERENCES projects (id)
);
COMMENT ON TABLE project_agents IS 'writer: projects service (project_update). The project an unpinned agent (listed in no project of the configuration) is assigned to; an agent without a row is in default.';

-- +goose Down
DROP TABLE project_agents;
