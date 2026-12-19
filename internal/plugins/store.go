package plugins

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

const columns = `id, repo, ref, commit, path, name, description, skills, added_by, added_at`

type row struct {
	ID          int64     `db:"id"`
	Repo        string    `db:"repo"`
	Ref         string    `db:"ref"`
	Commit      string    `db:"commit"`
	Path        string    `db:"path"`
	Name        string    `db:"name"`
	Description string    `db:"description"`
	Skills      []string  `db:"skills"`
	AddedBy     string    `db:"added_by"`
	AddedAt     time.Time `db:"added_at"`
}

func (r row) view() contract.Plugin {
	return contract.Plugin{
		ID: strconv.FormatInt(r.ID, 10),
		PluginScanned: contract.PluginScanned{Repo: r.Repo, Ref: r.Ref, Commit: r.Commit, Path: r.Path, Name: r.Name,
			Description: r.Description, Skills: r.Skills},
		AddedBy: r.AddedBy, AddedAt: r.AddedAt,
	}
}

func parseID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id < 1 {
		return 0, ops.NotFound("plugin not found")
	}
	return id, nil
}

func insert(ctx context.Context, db store.DB, s Scanned, by string, at time.Time) (contract.Plugin, error) {
	skills := s.Skills
	if skills == nil {
		skills = []string{}
	}
	r, err := store.One[row](ctx, db, `INSERT INTO plugins (repo, ref, commit, path, name, description, skills, added_by, added_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (repo, commit, path) DO NOTHING RETURNING `+columns,
		s.Repo, s.Ref, s.Commit, s.Path, s.Name, s.Description, skills, by, at)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Plugin{}, ops.Conflict("this plugin at this commit is already in the catalogue", nil)
	}
	if err != nil {
		return contract.Plugin{}, err
	}
	return r.view(), nil
}

func list(ctx context.Context, db store.DB, before int64, limit int) ([]contract.Plugin, error) {
	rows, err := store.Many[row](ctx, db, `SELECT `+columns+` FROM plugins WHERE id < $1 ORDER BY id DESC LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Plugin, len(rows))
	for i, r := range rows {
		out[i] = r.view()
	}
	return out, nil
}

func get(ctx context.Context, db store.DB, id int64) (contract.Plugin, error) {
	r, err := store.One[row](ctx, db, `SELECT `+columns+` FROM plugins WHERE id = $1`, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Plugin{}, ops.NotFound("plugin not found")
	}
	if err != nil {
		return contract.Plugin{}, err
	}
	return r.view(), nil
}

func remove(ctx context.Context, db store.DB, id int64) error {
	tag, err := db.Exec(ctx, `DELETE FROM plugins WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ops.NotFound("plugin not found")
	}
	return nil
}
