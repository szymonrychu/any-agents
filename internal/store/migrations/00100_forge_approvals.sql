-- +goose Up
ALTER TABLE approvals DROP CONSTRAINT approvals_kind_check;
ALTER TABLE approvals ADD CONSTRAINT approvals_kind_check CHECK (kind IN ('push', 'tool', 'question', 'forge'));
ALTER TABLE approvals ADD COLUMN forge jsonb NULL, ADD COLUMN forge_digest text NOT NULL DEFAULT '', ADD COLUMN forge_key text NOT NULL DEFAULT '',
    ADD COLUMN forge_until timestamptz NULL, ADD COLUMN forge_used_at timestamptz NULL;
COMMENT ON COLUMN approvals.forge IS 'writer: internal/forgecalls. The call of a forge approval, texts masked.';
COMMENT ON COLUMN approvals.forge_digest IS 'writer: internal/forgecalls. Digest of agent, server, tool and canonical arguments: an approval counts for exactly this call.';
COMMENT ON COLUMN approvals.forge_key IS 'writer: internal/forgecalls. Agent and pull request (or head and base branch): a changed call of the same key replaces the pending one.';
COMMENT ON COLUMN approvals.forge_until IS 'writer: internal/forgecalls. When a pending or approved approval that nobody used, or a refusal, stops counting.';
COMMENT ON COLUMN approvals.forge_used_at IS 'writer: internal/forgecalls. The one call that the approval let pass; taken in the same statement that checks it is null.';
ALTER TABLE changes ADD COLUMN forge boolean NOT NULL DEFAULT false;
COMMENT ON COLUMN changes.forge IS 'writer: git gate. The content of a pull request or merge request that waits for a forge approval: it is shown like a push and never pushed.';
CREATE INDEX approvals_forge ON approvals (forge_key, id DESC) WHERE kind = 'forge';

-- +goose Down
DROP INDEX approvals_forge;
DELETE FROM changes WHERE forge;
ALTER TABLE changes DROP COLUMN forge;
ALTER TABLE approvals DROP COLUMN forge_used_at, DROP COLUMN forge_until, DROP COLUMN forge_key, DROP COLUMN forge_digest, DROP COLUMN forge;
DELETE FROM approvals WHERE kind = 'forge';
ALTER TABLE approvals DROP CONSTRAINT approvals_kind_check;
ALTER TABLE approvals ADD CONSTRAINT approvals_kind_check CHECK (kind IN ('push', 'tool', 'question'));
