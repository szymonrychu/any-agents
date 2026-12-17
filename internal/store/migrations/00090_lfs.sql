-- +goose Up

ALTER TABLE change_files
    ADD COLUMN lfs_old_size bigint NOT NULL DEFAULT 0,
    ADD COLUMN lfs_new_size bigint NOT NULL DEFAULT 0;
COMMENT ON COLUMN change_files.lfs_old_size IS 'writer: gitgate. Bytes of the Git LFS object that the old side of the file points to; 0 when it is no pointer.';
COMMENT ON COLUMN change_files.lfs_new_size IS 'writer: gitgate. Bytes of the Git LFS object that the new side of the file points to; 0 when it is no pointer.';

CREATE TABLE change_lfs (
    change_id bigint NOT NULL REFERENCES changes (id) ON DELETE CASCADE,
    repo      text NOT NULL,
    oid       text NOT NULL,
    size      bigint NOT NULL,
    PRIMARY KEY (change_id, oid)
);
CREATE INDEX change_lfs_repo ON change_lfs (repo, oid);
COMMENT ON TABLE change_lfs IS 'writer: gitgate. The Git LFS objects that a change needs at the forge and that the gate holds until the change ends: they are sent to the forge before the branch. repo is the directory of the repository in the data directory of the gate.';

-- +goose Down
DROP TABLE change_lfs;
ALTER TABLE change_files DROP COLUMN lfs_new_size, DROP COLUMN lfs_old_size;
