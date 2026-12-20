package gitgate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/repourl"
)

// repo is one repository on disk.
type repo struct {
	dir string
	// use is held for reading by everybody who works in the directories, and for
	// writing by the clean-up, which only ever tries.
	use sync.RWMutex
	// refreshing is the semaphore of refresh; it guards refreshed.
	refreshing chan struct{}
	refreshed  time.Time
	// garbage says that objects may be stored that nothing needs.
	garbage atomic.Bool
	// lfsMu guards lfsReserved, the bytes of LFS objects that are being written.
	lfsMu       sync.Mutex
	lfsReserved int64
}

func (r *repo) mirror() string { return filepath.Join(r.dir, "mirror.git") }
func (r *repo) held() string   { return filepath.Join(r.dir, "held.git") }
func (r *repo) used() string   { return filepath.Join(r.dir, "used") }

func heldRef(id int64) string { return fmt.Sprintf("refs/held/%d", id) }

// repoFor returns the repository with the key of a forge URL. Its directory name is a hash,
// so nothing a name holds can lead out of the data directory.
func (g *Gate) repoFor(key string) *repo {
	sum := sha256.Sum256([]byte(key))
	return g.repoAt(hex.EncodeToString(sum[:16]))
}

func (g *Gate) repoAt(name string) *repo {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.repos[name]
	if r == nil {
		r = &repo{dir: filepath.Join(g.o.Dir, "repos", name), refreshing: make(chan struct{}, 1)}
		r.garbage.Store(true) // not known after a start
		g.repos[name] = r
	}
	return r
}

// target is a repository that is configured.
type target struct {
	object v1alpha1.Repository
	key    string // equal for all spellings of its URL
	url    string // https URL on the forge, without .git
	name   string // path on the forge, owner/name
}

// remote is the address git talks to. The suffix matters: GitLab redirects without it.
func (t *target) remote() string { return t.url + ".git" }

// find returns the configured repository with this URL for an agent. One that the
// agent may not use is not told apart from one that does not exist.
func (g *Gate) find(ctx context.Context, want, agent, session string) (*target, error) {
	key := repourl.Key(want)
	if key == "" {
		return nil, errNoRepository
	}
	list, err := g.o.Repositories.Repositories(ctx)
	if err != nil {
		g.log.ErrorContext(ctx, "list repositories", "error", err)
		return nil, ops.Unavailable("the list of repositories cannot be read, try again")
	}
	project, err := g.projectOf(ctx, agent, session)
	if err != nil {
		return nil, err
	}
	var found []v1alpha1.Repository
	allowed := false
	for _, r := range list {
		if repourl.Key(r.Spec.URL) == key {
			found = append(found, r)
			allowed = allowed || mayUseIn(r, agent, project)
		}
	}
	if !allowed {
		if len(found) > 0 {
			g.log.WarnContext(ctx, "the agent is not one of this repository", "repository", found[0].Name, "agent", agent)
		}
		return nil, errNoRepository
	}
	url, path, err := repourl.Canonical(found[0].Spec.URL)
	if err != nil {
		return nil, err
	}
	if len(found) > 1 { // two sets of rules: none of them is right
		return nil, ops.Unavailable("more than one Repository object describes %s", path)
	}
	return &target{object: found[0], key: key, url: url, name: path}, nil
}

var errNoRepository = ops.NotFound("no such repository")

// mayUse reports whether the agent, as namespace/name, is in the list.
func mayUse(agents []string, agent string) bool {
	return slices.Contains(agents, "*") || slices.Contains(agents, agent)
}

const globalProject = "global"

func mayUseIn(r v1alpha1.Repository, agent, project string) bool {
	return r.Spec.Project == project && mayUse(r.Spec.Agents, agent)
}

func (g *Gate) projectOf(ctx context.Context, agent, session string) (string, error) {
	if g.o.ProjectOf == nil {
		return "default", nil
	}
	project := g.o.ProjectOf(agent)
	if project != globalProject {
		return project, nil
	}
	var bound *string
	if err := g.o.Pool.QueryRow(ctx, "SELECT project_id FROM sessions WHERE id = $1", session).Scan(&bound); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if bound == nil || *bound == "" {
		return globalProject, nil
	}
	return *bound, nil
}

// credential reads a token for the repository from its Secret, for the use
// "read" or "push to". No reference means no credential, not an error. A Secret
// or key that is not there, or not readable, gets a text for the agent; an
// answer that never came does not.
func (g *Gate) credential(ctx context.Context, t *target, ref *v1alpha1.SecretKeyReference, use string) (*credential, error) {
	if ref == nil {
		return nil, nil
	}
	token, err := g.o.Secrets.Secret(ctx, t.object.Namespace, *ref)
	if e, ok := errors.AsType[*ops.Error](err); ok && e.Code == ops.CodeNotFound {
		return nil, fmt.Errorf("%w: read secret %s: %w", errSecret, ref.Name, ops.Forbidden("the gate has no credential to %s this repository, the owner has to add it", use))
	}
	if err != nil {
		return nil, fmt.Errorf("%w: read secret %s: %w", errSecret, ref.Name, err)
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, fmt.Errorf("%w: key %s of secret %s does not hold one", errSecret, ref.Key, ref.Name)
	}
	user := "x-access-token"
	if t.object.Spec.Forge == v1alpha1.ProviderGitLab {
		user = "oauth2"
	}
	return &credential{url: t.remote(), user: user, token: token}, nil
}

// refs of a repository by name.
type refs map[string]string

// mirrored are the refs that are copied from the forge, as patterns for git.
func mirrored(p v1alpha1.Provider) []string {
	if p == v1alpha1.ProviderGitLab {
		return []string{"refs/heads/*", "refs/tags/*", "refs/merge-requests/*/head"}
	}
	return []string{"refs/heads/*", "refs/tags/*", "refs/pull/*/head"}
}

// refresh brings the mirror to what the forge has now. Callers at the same time
// share one run, when it began after they asked. A failure that may be gone in a
// moment is tried once more. The caller holds r.use.
func (g *Gate) refresh(ctx context.Context, t *target, r *repo) error {
	asked := time.Now()
	select {
	case r.refreshing <- struct{}{}:
		defer func() { <-r.refreshing }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if r.refreshed.After(asked) {
		return nil
	}
	err := g.refreshOnce(ctx, t, r)
	if err == nil {
		return nil
	}
	why := causeOf(err)
	again := (why == causeRefLock || why == causeNetwork) && ctx.Err() == nil
	g.refreshFailed(ctx, t, why, again, err)
	if !again {
		return err
	}
	if why == causeRefLock { // nobody else writes these refs now, so the lock is of a git that was killed
		for _, dir := range []string{r.mirror(), r.held()} {
			if err := removeLocks(dir); err != nil {
				return err
			}
		}
	}
	select {
	case <-time.After(250 * time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}
	if err = g.refreshOnce(ctx, t, r); err != nil {
		g.refreshFailed(ctx, t, causeOf(err), false, err)
	}
	return err
}

func (g *Gate) refreshFailed(ctx context.Context, t *target, why cause, again bool, err error) {
	g.failures.add(why)
	g.log.WarnContext(ctx, "the mirror could not be refreshed", "repository", t.name, "cause", string(why), "again", again, "error", err)
}

// refreshOnce is one try of refresh, which is the only one at this time.
func (g *Gate) refreshOnce(ctx context.Context, t *target, r *repo) error {
	began := time.Now()
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		return err
	}
	if err := g.initRepo(ctx, r); err != nil {
		return err
	}
	patterns := mirrored(t.object.Spec.Forge)
	list, err := g.outputWith(ctx, command{dir: r.mirror(), cred: cred, args: append([]string{"ls-remote", "--symref", t.remote(), "HEAD"}, patterns...)})
	if err != nil {
		return fmt.Errorf("read %s: %w", t.name, err)
	}
	remote, head := parseLsRemote(list, patterns)
	local, err := g.refs(ctx, r.mirror())
	if err != nil {
		return err
	}
	if !same(remote, local) {
		if err := g.checkDisk(r); err != nil {
			return err
		}
		args := []string{"fetch", "-q", "--prune", "--no-tags", "--no-write-fetch-head", t.remote()}
		for _, p := range patterns {
			args = append(args, "+"+p+":"+p)
		}
		if err := g.git(ctx, command{dir: r.mirror(), cred: cred, args: args}); err != nil {
			return fmt.Errorf("fetch %s: %w", t.name, err)
		}
	}
	if head != "" {
		if _, err := g.output(ctx, r.mirror(), "symbolic-ref", "HEAD", head); err != nil {
			return err
		}
	}
	if err := g.copyRefs(ctx, r); err != nil {
		return err
	}
	now := time.Now()
	if err := os.Chtimes(r.used(), now, now); err != nil {
		return err
	}
	r.refreshed = began
	return nil
}

// initRepo makes the two directories when they are not there yet.
func (g *Gate) initRepo(ctx context.Context, r *repo) error {
	if _, err := os.Stat(r.used()); err == nil {
		return nil
	}
	if err := os.RemoveAll(r.dir); err != nil { // half made
		return err
	}
	for _, d := range []string{r.mirror(), r.held()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		if _, err := g.output(ctx, d, "init", "-q", "--bare", "--template=", "--object-format=sha1", "-b", "main"); err != nil {
			return err
		}
	}
	info := filepath.Join(r.held(), "objects", "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(info, "alternates"), []byte("../../mirror.git/objects\n"), 0o600); err != nil {
		return err
	}
	return os.WriteFile(r.used(), nil, 0o600) // last: now it is complete
}

func (g *Gate) exists(r *repo) bool {
	_, err := os.Stat(r.used())
	return err == nil
}

func parseLsRemote(out string, patterns []string) (found refs, head string) {
	found = refs{}
	for _, line := range strings.Split(out, "\n") {
		value, name, ok := strings.Cut(line, "\t")
		if target, symref := strings.CutPrefix(value, "ref: "); symref {
			if name == "HEAD" && strings.HasPrefix(target, "refs/heads/") {
				head = target
			}
			continue
		}
		if !ok || strings.HasSuffix(name, "^{}") {
			continue
		}
		for _, p := range patterns {
			if matches(p, name) {
				found[name] = value
				break
			}
		}
	}
	return found, head
}

// refs reads all refs of a directory.
func (g *Gate) refs(ctx context.Context, dir string) (refs, error) {
	out, err := g.output(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname)")
	if err != nil {
		return nil, err
	}
	all := refs{}
	for _, line := range strings.Split(out, "\n") {
		if sha, name, ok := strings.Cut(line, " "); ok {
			all[name] = sha
		}
	}
	return all, nil
}

// ref is the value of one ref in the mirror, zeroSHA when it does not exist.
func (g *Gate) ref(ctx context.Context, r *repo, name string) (string, error) {
	all, err := g.refs(ctx, r.mirror())
	if err != nil {
		return "", err
	}
	if sha := all[name]; sha != "" {
		return sha, nil
	}
	return zeroSHA, nil
}

func same(a, b refs) bool {
	if len(a) != len(b) {
		return false
	}
	for name, sha := range a {
		if b[name] != sha {
			return false
		}
	}
	return true
}

// copyRefs gives the repository of the held pushes the refs of the mirror, so
// that a pushing client sees the state of the forge.
func (g *Gate) copyRefs(ctx context.Context, r *repo) error {
	want, err := g.refs(ctx, r.mirror())
	if err != nil {
		return err
	}
	have, err := g.refs(ctx, r.held())
	if err != nil {
		return err
	}
	var gone, set []string
	for name := range have {
		if _, ok := want[name]; !ok && !strings.HasPrefix(name, "refs/held/") {
			gone = append(gone, "delete "+name)
		}
	}
	for name, sha := range want {
		if have[name] != sha {
			set = append(set, "update "+name+" "+sha)
		}
	}
	// Two runs: git cannot replace refs/heads/a by refs/heads/a/b in one.
	for _, lines := range [][]string{gone, set} {
		if len(lines) == 0 {
			continue
		}
		sort.Strings(lines)
		if err := g.git(ctx, command{dir: r.held(), args: []string{"update-ref", "--stdin"}, stdin: strings.NewReader(strings.Join(lines, "\n") + "\n")}); err != nil {
			return err
		}
	}
	return nil
}

// defaultBranch is the ref the forge calls its default, empty when not known.
func (g *Gate) defaultBranch(ctx context.Context, r *repo) (string, error) {
	return g.output(ctx, r.mirror(), "symbolic-ref", "HEAD")
}

// checkDisk refuses when the directories of the repository are over the limit.
func (g *Gate) checkDisk(r *repo) error {
	size, err := dirBytes(r.dir)
	if err != nil {
		return err
	}
	if size > g.limits.DiskBytes {
		return ops.LimitReached("the gate holds too much data of this repository (%d MiB), try again later", size>>20)
	}
	return nil
}

func ignoreGone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
