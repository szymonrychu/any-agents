-- +goose Up

CREATE TABLE agent_tool_settings (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    enabled    jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE agent_tool_settings IS 'writer: agenttools service (agent_tools_put). The one row holding the names of the operations kagent agents may call; no row means the default set.';

-- +goose Down
DROP TABLE agent_tool_settings;
