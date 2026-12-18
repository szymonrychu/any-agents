package gitgate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/store"
)

// clean applies the retention: changes that waited too long expire, the content
// of old changes goes, and so do repositories that nobody uses.
func (g *Gate) clean(ctx context.Context) error {
	now, err := g.o.Clock.Now(ctx, g.o.Pool)
	if err != nil {
		return err
	}
	limit := now.Add(-g.o.Retention)
	if err := g.expire(ctx, now, limit); err != nil {
		return err
	}
	if _, err := g.o.Pool.Exec(ctx, `UPDATE changes SET content_gone = true
		WHERE NOT content_gone AND updated_at < $1 AND state IN ('pushed', 'rejected', 'superseded', 'stale')
		OR (NOT content_gone AND updated_at < $1 AND state = 'failed' AND approval_id IS NULL)
		OR (NOT content_gone AND updated_at < $1 AND forge AND state = 'approved')`, limit); err != nil {
		return err
	}
	dirs, err := os.ReadDir(filepath.Join(g.o.Dir, "repos"))
	if err != nil {
		return err
	}
	var all error
	for _, d := range dirs {
		if err := g.cleanRepo(ctx, g.repoAt(d.Name()), limit); err != nil {
			all = errors.Join(all, err)
		}
	}
	return all
}

// expire ends the changes that nobody decided in time.
func (g *Gate) expire(ctx context.Context, now, limit time.Time) error {
	rows, err := g.o.Pool.Query(ctx, `SELECT c.id FROM changes c WHERE c.state IN ('pending', 'failed') AND c.approval_id IS NOT NULL AND c.updated_at < $1`, limit)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := store.InTx(ctx, g.o.Pool, func(tx pgx.Tx) error {
			var ap int64
			err := tx.QueryRow(ctx, `SELECT a.id FROM approvals a JOIN changes c ON c.approval_id = a.id WHERE c.id = $1 AND a.state = 'pending' FOR UPDATE OF a`, id).Scan(&ap)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // decided just now
			}
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE changes SET state = 'stale', updated_at = $2, notice_after = $2,
				notice = 'Change ' || id || ' expired: nobody decided it in time, and nothing was pushed. Push the branch again if it is still needed.'
				WHERE id = $1 AND state IN ('pending', 'failed')`, id, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if err := approval.Close(ctx, tx, g.o.Clock, store.System, strconv.FormatInt(ap, 10), contract.ApprovalExpired); err != nil {
				return err
			}
			return changeEvent(ctx, tx, store.System, id)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (g *Gate) anyGarbage() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, r := range g.repos {
		if r.garbage.Load() {
			return true
		}
	}
	return false
}

// cleanRepo removes held refs without a change that needs them, the objects only
// they had, and the whole repository when nobody used it for long. It leaves a
// repository alone that somebody works with; the next run comes.
func (g *Gate) cleanRepo(ctx context.Context, r *repo, limit time.Time) error {
	if !r.use.TryLock() {
		return nil
	}
	defer r.use.Unlock()
	used, err := os.Stat(r.used())
	if errors.Is(err, os.ErrNotExist) {
		r.garbage.Store(false)
		return os.RemoveAll(r.dir)
	}
	if err != nil {
		return err
	}
	held, err := g.refs(ctx, r.held())
	if err != nil {
		return err
	}
	var ids []int64
	for name := range held {
		if id, ok := strings.CutPrefix(name, "refs/held/"); ok {
			ids = append(ids, parseID(id))
		}
	}
	rows, err := g.o.Pool.Query(ctx, "SELECT id FROM changes WHERE id = ANY($1) AND NOT content_gone", ids)
	if err != nil {
		return err
	}
	needed, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if len(needed) == 0 && used.ModTime().Before(limit) {
		return os.RemoveAll(r.dir)
	}
	if err := g.sweepLFS(ctx, r); err != nil {
		return err
	}
	keep := map[int64]bool{}
	for _, id := range needed {
		keep[id] = true
	}
	var gone strings.Builder
	for _, id := range ids {
		if !keep[id] {
			gone.WriteString("delete " + heldRef(id) + "\n")
		}
	}
	if gone.Len() > 0 {
		if err := g.git(ctx, command{dir: r.held(), args: []string{"update-ref", "--stdin"}, stdin: strings.NewReader(gone.String())}); err != nil {
			return err
		}
		r.garbage.Store(true)
	}
	if r.garbage.Load() {
		// Nobody is in there, so nothing is being written that has no ref yet.
		if _, err := g.output(ctx, r.held(), "gc", "-q", "--prune=now"); err != nil {
			return err
		}
		r.garbage.Store(false)
	}
	// The held commits build on objects of the mirror, also on those the forge has
	// dropped since: they go only when nothing is held.
	prune := "--no-prune"
	if len(needed) == 0 {
		prune = "--prune=now"
	}
	return g.git(ctx, command{dir: r.mirror(), args: []string{"gc", "-q", "--auto", prune}, config: [][2]string{{"gc.auto", "2000"}, {"gc.autoDetach", "false"}, {"gc.autoPackLimit", "20"}}})
}
