-- +goose Up

-- Who decided and who commented are actors (subject, name, kind, via), not plain names.
ALTER TABLE approvals ALTER COLUMN decided_by DROP NOT NULL, ALTER COLUMN decided_by DROP DEFAULT,
    ALTER COLUMN decided_by TYPE jsonb USING NULL;
ALTER TABLE change_comments ALTER COLUMN author TYPE jsonb USING jsonb_build_object('subject', author);
CREATE INDEX approvals_session ON approvals (session_id, id DESC);

-- +goose Down
DROP INDEX approvals_session;
ALTER TABLE change_comments ALTER COLUMN author TYPE text USING coalesce(author->>'subject', '');
ALTER TABLE approvals ALTER COLUMN decided_by TYPE text USING coalesce(decided_by->>'subject', '');
UPDATE approvals SET decided_by = '' WHERE decided_by IS NULL;
ALTER TABLE approvals ALTER COLUMN decided_by SET DEFAULT '', ALTER COLUMN decided_by SET NOT NULL;
