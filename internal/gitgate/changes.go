package gitgate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

const (
	// maxBlob is how much of a file change_blob_get returns.
	maxBlob = 1 << 20
	// defaultPatch and maxPatch are the limits of change_patch_get.
	defaultPatch = 1 << 20
	maxPatch     = 10 << 20
	// maxBody is the longest review comment.
	maxBody = 16 << 10
)

type changeRow struct {
	ID            int64
	Version       int
	ApprovalID    *int64
	SessionID     string
	Agent         string
	RunID         *int64
	Repository    string
	RepoURL       string
	Ref           string
	TargetBranch  string
	BaseSHA       string
	HeadSHA       string
	UpstreamSHA   string
	Force         bool
	Lost          contract.ChangeLost
	State         string
	Title         string
	Commits       []contract.Commit
	Warnings      []contract.ChangeWarning
	WarningTotals []contract.WarningTotal
	Hidden        contract.ChangeHidden
	Additions     int
	Deletions     int
	CreatedAt     time.Time
	PushedAt      *time.Time
	PushError     string
	ThreadID      int64
	ContentGone   bool
	Forge         bool
}

func idText(id *int64) string {
	if id == nil {
		return ""
	}
	return strconv.FormatInt(*id, 10)
}

const changeCols = `c.id, c.version, c.approval_id, c.session_id, c.agent, c.run_id, c.repository, c.repo_url, c.ref, c.target_branch, c.base_sha, c.head_sha,
	c.upstream_sha, c.force, c.lost, c.state, c.title, c.commits, c.warnings, c.warning_totals, c.hidden, c.additions, c.deletions, c.created_at, c.pushed_at, c.push_error,
	coalesce(c.thread_id, c.id) AS thread_id, c.content_gone, c.forge`

// load reads changes with their files and comments, and the marks of viewer.
// where is what follows WHERE, and may hold ORDER BY and LIMIT.
func load(ctx context.Context, db store.DB, viewer, where string, args ...any) ([]contract.Change, error) {
	rows, err := store.Many[changeRow](ctx, db, "SELECT "+changeCols+" FROM changes c WHERE "+where, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	out := make([]contract.Change, len(rows))
	at := map[int64]*contract.Change{}
	var ids, threads []int64
	for i, r := range rows {
		out[i] = contract.Change{ID: strconv.FormatInt(r.ID, 10), Kind: kindOf(r.Forge), Version: r.Version, ApprovalID: idText(r.ApprovalID), SessionID: r.SessionID,
			RunID: idText(r.RunID), Repository: r.Repository, Ref: r.Ref, TargetBranch: r.TargetBranch, BaseSHA: r.BaseSHA, HeadSHA: r.HeadSHA,
			UpstreamSHA: r.UpstreamSHA, Force: r.Force, Lost: r.Lost, State: contract.ChangeState(r.State), Title: r.Title, Commits: r.Commits, Warnings: r.Warnings,
			WarningTotals: r.WarningTotals, Hidden: r.Hidden,
			Files: []contract.ChangeFile{}, Checks: []contract.Check{}, Comments: []contract.ReviewComment{}, ViewedPaths: []string{},
			Additions: r.Additions, Deletions: r.Deletions, CreatedAt: r.CreatedAt, PushedAt: r.PushedAt, PushError: r.PushError}
		out[i].Lost.Commits = nonNil(out[i].Lost.Commits)
		at[r.ID] = &out[i]
		ids, threads = append(ids, r.ID), append(threads, r.ThreadID)
	}

	var id int64
	var f contract.ChangeFile
	var status string
	var lfs lfsSizes
	files, err := db.Query(ctx, `SELECT change_id, path, old_path, status, additions, deletions, "binary", generated, too_large, lfs_old_size, lfs_new_size
		FROM change_files WHERE change_id = ANY($1) ORDER BY change_id, position`, ids)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(files, []any{&id, &f.Path, &f.OldPath, &status, &f.Additions, &f.Deletions, &f.Binary, &f.Generated, &f.TooLarge, &lfs.Old, &lfs.New}, func() error {
		f.Status, f.LFS = contract.FileStatus(status), lfs.shown()
		at[id].Files = append(at[id].Files, f)
		return nil
	}); err != nil {
		return nil, err
	}

	comments, err := loadComments(ctx, db, "coalesce(h.thread_id, h.id) = ANY($1)", threads)
	if err != nil {
		return nil, err
	}
	for i, r := range rows {
		for _, c := range comments {
			// A change shows what was said before it, not what a later version got.
			if c.ThreadID == r.ThreadID && c.ChangeID <= r.ID {
				out[i].Comments = append(out[i].Comments, c.comment(r.HeadSHA))
			}
		}
	}

	var path string
	views, err := db.Query(ctx, `SELECT v.change_id, v.path FROM change_views v JOIN changes c ON c.id = v.change_id AND c.head_sha = v.head_sha
		WHERE v.change_id = ANY($1) AND v.viewer = $2 ORDER BY v.path`, ids, viewer)
	if err != nil {
		return nil, err
	}
	_, err = pgx.ForEachRow(views, []any{&id, &path}, func() error {
		at[id].ViewedPaths = append(at[id].ViewedPaths, path)
		return nil
	})
	return out, err
}

type commentRow struct {
	ID        int64
	ChangeID  int64
	ThreadID  int64
	Path      string
	Side      string
	Line      int
	Body      string
	HeadSHA   string
	Author    contract.Actor
	CreatedAt time.Time
}

// comment as it looks on a change with this head.
func (c commentRow) comment(head string) contract.ReviewComment {
	return contract.ReviewComment{ID: strconv.FormatInt(c.ID, 10), Path: c.Path, Side: contract.Side(c.Side), Line: c.Line, Body: c.Body,
		HeadSHA: c.HeadSHA, Outdated: c.HeadSHA != head, Author: c.Author, CreatedAt: c.CreatedAt}
}

func loadComments(ctx context.Context, db store.DB, where string, args ...any) ([]commentRow, error) {
	return store.Many[commentRow](ctx, db, `SELECT m.id, m.change_id, coalesce(h.thread_id, h.id) AS thread_id, m.path, m.side, m.line, m.body, m.head_sha,
		m.author, m.created_at FROM change_comments m JOIN changes h ON h.id = m.change_id WHERE m.deleted_at IS NULL AND `+where+" ORDER BY m.id", args...)
}

// viewer is the subject whose marks are shown.
func viewer(ctx context.Context) string {
	a, _ := ops.ActorFrom(ctx)
	return a.Subject
}

func notFound(id string) error { return ops.NotFound("change %.40q does not exist", id) }

// cursor reads the id behind a cursor, 0 without one.
func cursor(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	if id := parseID(s); id > 0 {
		return id, nil
	}
	return 0, ops.Invalid("cursor is not one of this list")
}

// ChangeList implements contract.Changes, newest first.
func (g *Records) ChangeList(ctx context.Context, in contract.ChangeListIn) (ops.List[contract.Change], error) {
	var out ops.List[contract.Change]
	before, err := cursor(in.Cursor)
	if err != nil {
		return out, err
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	out.Items, err = load(ctx, g.o.Pool, viewer(ctx), `($1 = 0 OR c.id < $1) AND ($2 = '' OR c.state = $2) AND ($3 = '' OR c.repository = $3)
		AND ($4 = '' OR c.session_id = $4)
		AND ($6 = '' OR coalesce((SELECT r.project_id FROM runs r WHERE r.id = c.run_id), (SELECT s.project_id FROM sessions s WHERE s.id = c.session_id)) = $6)
		ORDER BY c.id DESC LIMIT $5`, before, string(in.State), in.Repository, in.SessionID, limit+1, in.ProjectID)
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.NextCursor = out.Items[limit-1].ID
	}
	return out, err
}

// ChangeGet implements contract.Changes.
func (g *Records) ChangeGet(ctx context.Context, in contract.ChangeIDIn) (contract.Change, error) {
	return g.get(ctx, g.o.Pool, in.ID)
}

func (g *Records) get(ctx context.Context, db store.DB, id string) (contract.Change, error) {
	list, err := load(ctx, db, viewer(ctx), "c.id = $1", parseID(id))
	if err != nil {
		return contract.Change{}, err
	}
	if len(list) == 0 {
		return contract.Change{}, notFound(id)
	}
	return list[0], nil
}

// content gives f the directory that holds the objects of a change, while nobody can remove them.
func (g *Gate) content(ctx context.Context, id string, f func(ctx context.Context, dir string, c changeRow) error) error {
	c, err := store.One[changeRow](ctx, g.o.Pool, "SELECT "+changeCols+" FROM changes c WHERE c.id = $1", parseID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(id)
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	r := g.repoFor(c.RepoURL)
	r.use.RLock()
	defer r.use.RUnlock()
	gone := ops.NotFound("the content of change %s is not kept any more", id)
	if c.ContentGone || !g.exists(r) {
		return gone
	}
	if sha, err := g.output(ctx, r.held(), "rev-parse", "--verify", "-q", heldRef(c.ID)); err != nil || sha != c.HeadSHA {
		return gone
	}
	return f(ctx, r.held(), c)
}

// file finds a file of the net diff by the path it is shown with.
func (g *Gate) file(ctx context.Context, dir string, c changeRow, match func(entry) bool) (entry, error) {
	entries, err := g.entries(ctx, dir, tree(c.BaseSHA), c.HeadSHA)
	if err != nil {
		return entry{}, err
	}
	if i := slices.IndexFunc(entries, match); i >= 0 {
		return entries[i], nil
	}
	return entry{}, ops.NotFound("the change has no such file")
}

// ChangeFileGet implements contract.Changes. path is the one in files.
func (g *Gate) ChangeFileGet(ctx context.Context, in contract.ChangeFileIn) (contract.FileDiff, error) {
	out := contract.FileDiff{Hunks: []contract.Hunk{}}
	err := g.content(ctx, in.ID, func(ctx context.Context, dir string, c changeRow) error {
		f, err := store.One[fileRow](ctx, g.o.Pool, `SELECT path, old_path, status, additions, deletions, "binary", generated, too_large, lfs_old_size, lfs_new_size
			FROM change_files WHERE change_id = $1 AND path = $2`, c.ID, in.Path)
		if errors.Is(err, pgx.ErrNoRows) {
			return ops.NotFound("the change has no such file")
		}
		if err != nil {
			return err
		}
		out.File = f.file()
		if f.Binary || f.TooLarge {
			return nil
		}
		e, err := g.file(ctx, dir, c, func(e entry) bool { return showPath(e.path) == in.Path })
		if err != nil {
			return err
		}
		args := []string{"diff-tree", "-r", "-p", "-M", "--full-index", "--no-color", "--no-ext-diff", "--no-textconv", tree(c.BaseSHA), c.HeadSHA, "--", e.path}
		if e.oldPath != e.path {
			args = append(args, e.oldPath)
		}
		patch, err := g.output(ctx, dir, args...)
		if err != nil {
			return err
		}
		out.Hunks = maskHunks(parseHunks(patch, e))
		return nil
	})
	return out, err
}

type fileRow struct {
	Path       string
	OldPath    string
	Status     contract.FileStatus
	Additions  int
	Deletions  int
	Binary     bool
	Generated  bool
	TooLarge   bool
	LFSOldSize int64
	LFSNewSize int64
}

func (f fileRow) file() contract.ChangeFile {
	return contract.ChangeFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions, Binary: f.Binary,
		Generated: f.Generated, TooLarge: f.TooLarge, LFS: lfsSizes{f.LFSOldSize, f.LFSNewSize}.shown()}
}

// lfsSizes are the sizes of the Git LFS objects on the two sides of a file, 0 for none.
type lfsSizes struct{ Old, New int64 }

func (s lfsSizes) shown() *contract.ChangeLFS {
	if s.Old == 0 && s.New == 0 {
		return nil
	}
	return &contract.ChangeLFS{OldSize: s.Old, NewSize: s.New}
}

// ChangeBlobGet implements contract.Changes, for the files of the change.
func (g *Gate) ChangeBlobGet(ctx context.Context, in contract.ChangeBlobIn) (contract.Blob, error) {
	out := contract.Blob{Path: in.Path, Side: in.Side}
	if in.Side != contract.SideOld && in.Side != contract.SideNew {
		return out, ops.Invalid("side must be old or new")
	}
	err := g.content(ctx, in.ID, func(ctx context.Context, dir string, c changeRow) error {
		e, err := g.file(ctx, dir, c, func(e entry) bool {
			return showPath(e.path) == in.Path || (in.Side == contract.SideOld && showPath(e.oldPath) == in.Path)
		})
		if err != nil {
			return err
		}
		sha, mode := e.newSHA, e.newMode
		if in.Side == contract.SideOld {
			sha, mode = e.oldSHA, e.oldMode
		}
		switch {
		case sha == zeroSHA:
			return ops.NotFound("the file does not exist on the %s side", in.Side)
		case mode == modeSubmodule:
			out.Text = "Subproject commit " + sha + "\n"
			return nil
		}
		text, truncated, err := g.limited(ctx, dir, maxBlob, "cat-file", "blob", sha)
		if err != nil {
			return err
		}
		if o, ok := parsePointer(text); ok && !truncated {
			if text, err = g.lfsContent(ctx, c, o); err != nil {
				return err
			}
		}
		if out.Binary = isBinary(text); !out.Binary {
			out.Text, out.Truncated = maskText(validText(text)), truncated
		}
		return nil
	})
	return out, err
}

// limited runs git and stops it after limit bytes.
func (g *Gate) limited(ctx context.Context, dir string, limit int, args ...string) (text string, truncated bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	w := &cutWriter{left: limit, full: func() { truncated = true; cancel() }}
	if err := g.git(ctx, command{dir: dir, args: args, stdout: w}); err != nil && !truncated {
		return "", false, err
	}
	return w.String(), truncated, nil
}

// ChangePatchGet implements contract.Changes: the net diff, or one commit with
// its message. A merge commit shows what differs from all of its parents; the
// rest of it is in the commits it merges.
func (g *Gate) ChangePatchGet(ctx context.Context, in contract.ChangePatchIn) (contract.Patch, error) {
	limit := in.LimitBytes
	if limit == 0 {
		limit = defaultPatch
	}
	if limit < 1 || limit > maxPatch {
		return contract.Patch{}, ops.Invalid("limit_bytes must be between 1 and %d", maxPatch)
	}
	if in.Range && in.Commit != "" {
		return contract.Patch{}, ops.Invalid("range and commit cannot be asked together")
	}
	var out contract.Patch
	err := g.content(ctx, in.ID, func(ctx context.Context, dir string, c changeRow) error {
		flags := []string{"-p", "-M", "--full-index", "--no-color", "--no-ext-diff", "--no-textconv"}
		args := append(append([]string{"diff-tree", "-r"}, flags...), tree(c.BaseSHA), c.HeadSHA)
		if in.Range {
			if !c.Force {
				return ops.Invalid("the change is not a force push: it has no range diff")
			}
			n, err := g.output(ctx, dir, "rev-list", "--count", c.UpstreamSHA+"..."+c.HeadSHA)
			if err != nil {
				return err
			}
			if count, _ := strconv.Atoi(n); count > maxRange {
				return ops.LimitReached("the range diff is too large: more than %d commits differ", maxRange)
			}
			args = []string{"range-diff", "--no-color", c.UpstreamSHA + "..." + c.HeadSHA}
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, rangeTime)
			defer cancel()
		}
		if in.Commit != "" {
			if !slices.ContainsFunc(c.Commits, func(k contract.Commit) bool { return k.SHA == in.Commit }) {
				return ops.NotFound("the change has no such commit")
			}
			args = append(append([]string{"show", "--diff-merges=combined", "--format=commit %H%nAuthor: %an%nDate: %cI%n%n%w(0,4,4)%B"}, flags...), in.Commit)
		}
		text, truncated, err := g.limited(ctx, dir, limit, args...)
		if err != nil {
			return err
		}
		if truncated { // half a line may be half a secret
			text = text[:strings.LastIndexByte(text, '\n')+1]
		}
		out = contract.Patch{Patch: maskPatch(validText(text)), Truncated: truncated}
		return nil
	})
	return out, err
}

// edit runs f on a change of which the comments and marks may be changed.
func (g *Records) edit(ctx context.Context, id string, f func(tx pgx.Tx, c contract.Change, by ops.Actor, now time.Time) error) error {
	by, ok := ops.ActorFrom(ctx)
	if !ok {
		return ops.Unauthenticated("no authenticated actor")
	}
	return store.InTx(ctx, g.o.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM changes WHERE id = $1 FOR UPDATE", parseID(id)); err != nil {
			return err
		}
		c, err := g.get(ctx, tx, id)
		if err != nil {
			return err
		}
		now, err := g.o.Clock.Now(ctx, tx)
		if err != nil {
			return err
		}
		return f(tx, c, by, now)
	})
}

func hasFile(c contract.Change, path string) bool {
	return slices.ContainsFunc(c.Files, func(f contract.ChangeFile) bool { return f.Path == path || (f.OldPath != "" && f.OldPath == path) })
}

// ChangeCommentAdd implements contract.Changes. Comments go to the agent with a
// reject, so a change that is decided takes none.
func (g *Records) ChangeCommentAdd(ctx context.Context, in contract.ChangeCommentAddIn) (contract.ReviewComment, error) {
	var out contract.ReviewComment
	if strings.TrimSpace(in.Body) == "" || len(in.Body) > maxBody || strings.ContainsRune(in.Body, 0) {
		return out, ops.Invalid("body must be text of 1 to %d bytes", maxBody)
	}
	if in.Line < 1 || in.Line > 1<<30 || (in.Side != contract.SideOld && in.Side != contract.SideNew) {
		return out, ops.Invalid("side must be old or new and line at least 1")
	}
	err := g.edit(ctx, in.ID, func(tx pgx.Tx, c contract.Change, by ops.Actor, now time.Time) error {
		if c.State != contract.ChangePending && c.State != contract.ChangeFailed {
			return ops.Conflict("the change is already "+string(c.State), c)
		}
		if in.HeadSHA != c.HeadSHA {
			return ops.Conflict("the change has another head than the one you reviewed", c)
		}
		if !hasFile(c, in.Path) {
			return ops.NotFound("the change has no such file")
		}
		author, err := json.Marshal(by)
		if err != nil {
			return err
		}
		id := parseID(c.ID)
		r, err := store.One[commentRow](ctx, tx, `INSERT INTO change_comments (change_id, path, side, line, body, head_sha, author, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id, change_id, change_id AS thread_id, path, side, line, body, head_sha, author, created_at`,
			id, in.Path, string(in.Side), in.Line, transcript.Mask(in.Body), c.HeadSHA, author, now)
		if err != nil {
			return fmt.Errorf("store comment: %w", err)
		}
		out = r.comment(c.HeadSHA)
		return changeEvent(ctx, tx, approval.StoreActor(by), id)
	})
	return out, err
}

// ChangeCommentList implements contract.Changes, oldest first, with the comments
// on earlier versions of the change.
func (g *Records) ChangeCommentList(ctx context.Context, in contract.ChangeCommentListIn) (ops.List[contract.ReviewComment], error) {
	var out ops.List[contract.ReviewComment]
	after, err := cursor(in.Cursor)
	if err != nil {
		return out, err
	}
	c, err := g.get(ctx, g.o.Pool, in.ID)
	if err != nil {
		return out, err
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	for _, m := range c.Comments {
		if parseID(m.ID) <= after || (in.Path != "" && m.Path != in.Path) {
			continue
		}
		if len(out.Items) == limit {
			out.NextCursor = out.Items[limit-1].ID
			break
		}
		out.Items = append(out.Items, m)
	}
	return out, nil
}

// ChangeCommentDelete implements contract.Changes.
func (g *Records) ChangeCommentDelete(ctx context.Context, in contract.ChangeCommentDeleteIn) (contract.Ack, error) {
	err := g.edit(ctx, in.ID, func(tx pgx.Tx, c contract.Change, by ops.Actor, now time.Time) error {
		if !slices.ContainsFunc(c.Comments, func(m contract.ReviewComment) bool { return m.ID == in.CommentID }) {
			return ops.NotFound("the change has no such comment")
		}
		if _, err := tx.Exec(ctx, "UPDATE change_comments SET deleted_at = $2 WHERE id = $1", parseID(in.CommentID), now); err != nil {
			return err
		}
		return changeEvent(ctx, tx, approval.StoreActor(by), parseID(c.ID))
	})
	return contract.Ack{OK: err == nil}, err
}

// ChangeViewedSet implements contract.Changes. The marks belong to one person
// and one head; they are nobody else's news, so they write no event.
func (g *Records) ChangeViewedSet(ctx context.Context, in contract.ChangeViewedSetIn) (contract.Viewed, error) {
	var out contract.Viewed
	err := g.edit(ctx, in.ID, func(tx pgx.Tx, c contract.Change, by ops.Actor, now time.Time) error {
		if in.HeadSHA != c.HeadSHA {
			return ops.Conflict("the change has another head than the one you viewed", c)
		}
		if !slices.ContainsFunc(c.Files, func(f contract.ChangeFile) bool { return f.Path == in.Path }) {
			return ops.NotFound("the change has no such file")
		}
		sql, args := "DELETE FROM change_views WHERE change_id = $1 AND viewer = $2 AND path = $3", []any{parseID(c.ID), by.Subject, in.Path}
		if in.Viewed {
			sql = `INSERT INTO change_views (change_id, viewer, path, head_sha, viewed_at) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (change_id, viewer, path) DO UPDATE SET head_sha = excluded.head_sha, viewed_at = excluded.viewed_at`
			args = append(args, c.HeadSHA, now)
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
		after, err := g.get(ctx, tx, in.ID)
		out.ViewedPaths = after.ViewedPaths
		return err
	})
	return out, err
}

func kindOf(forge bool) contract.ChangeKind {
	if forge {
		return contract.ChangeKindForge
	}
	return contract.ChangeKindPush
}
