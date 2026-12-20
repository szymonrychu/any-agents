// Package gitgate is the git server between the agents and the forges: agents
// clone and fetch through it, and what they push is held until a person approves it.
//
// # How it works
//
// For every Repository object the gate keeps two bare repositories in Dir. The
// mirror holds what the forge has, refreshed with the read token, and serves
// clones and fetches. The other one takes the pushes, reads the objects of the
// mirror as alternates, and keeps each pushed head as refs/held/<change id>. It
// never serves anything, so held content cannot be fetched, and the mirror never
// learns of it, so it cannot leave with a fetch from the forge either.
//
// A push runs stock git receive-pack. Its proc-receive hook is this binary (see
// HookMain), which hands the refs to the gate process over a unix socket and
// prints the answer. The gate checks the rules, stores a change with its
// approval and answers "held for approval: change N". The only code that writes
// to a forge is forward, and it only runs for a change in state approved: after
// a decision (Decide), or after a rule of the Repository that says Allow.
//
// # Exactly one process
//
// Exactly one gate process per database and per data directory is supported. A
// second one is refused at the start: a lock on the file Dir/lock covers the
// directory, an advisory lock of Postgres the database, whatever directory the
// other one has. Neither of the two covers both. Deploy it with one replica that
// is stopped before the next one starts (strategy Recreate), apart from replicas
// that serve the API. The database lock needs a direct connection, no pooler in
// transaction mode. When its connection breaks, Run takes the lock again and
// pushes nothing until it has it; when another gate was faster, Run and Serve
// end with an error or with nil, and the process must exit.
//
// # Wiring
//
// New(Options) returns a *Gate. It implements contract.Changes and the
// approval.Decider of push approvals. The process must
//
//   - call HookMain first thing in main (and in TestMain of a test that pushes),
//   - serve the git port with Serve, on its own listener that only agents reach,
//   - run Run in the background: pushes to the forge, messages, retention; it
//     returns an error when this process must not go on,
//   - add WriteMetrics to what the service serves as /metrics,
//   - call Close at the end.
//
// Configuration values: the data directory (a volume), the path of git (2.45 or
// newer, with git-remote-https; New checks it), a CA bundle for the forges,
// Limits, Retention, AllowedRefs. Next to Dir only the directory for temporary
// files has to be writable: the sockets of the hook are there.
// The interfaces Repositories, Secrets, Agents and Sessions come from internal/controllers
// and internal/gatelink. Processes that serve the API use Records instead of a Gate; after
// their decisions Decided wakes the gate (internal/app listens for the events).
//
// A push whose head does not contain the branch of the forge is a force push. It is refused unless
// the rule says forcePush: Ask; then it is held for a person, whatever the action of the rule is, with
// the lost commits and a range diff, and forwarded with a lease on the old head the person saw. For
// that the gate asks the API of the forge, with the read credential, whether the branch is protected;
// it is never held when the answer is yes or cannot be had, and never for the default branch.
//
// Git LFS goes through the gate too, at <repository>.git/info/lfs (batch API, basic transfer). A download is asked of
// the forge with the read credential and fetched by the gate, which checks size and sha256 before it sends the object on;
// the links of the forge never reach the agent. An upload goes to the gate, which checks size and sha256 while it
// writes, keeps the object with the held data and sends it to the forge, with the write credential, only after the
// approval and before the branch. A push whose pointers name objects that neither the gate nor the forge has is refused.
// Locking is answered with 501, which git-lfs takes as "not supported". Limits: LFSObjectBytes, LFSPushBytes, LFSRepoBytes.
//
// An agent may use a repository only when the Repository object lists it in
// agents, as namespace/name, or lists "*". For any other agent it does not exist.
//
// Agents address a repository as http://<gate>/<forge host>/<path>, which a
// git "insteadOf" rule for https://<forge host>/ produces.
package gitgate

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Agent is who is behind a git request.
type Agent struct {
	Ref       contract.AgentRef
	SessionID string
}

// String is the agent as namespace/name, the only form in which it is compared.
func (a Agent) String() string { return a.Ref.Namespace + "/" + a.Ref.Name }

// Agents tells which agent and session sends a git request. It must prove it,
// for example from the actor token that the egress gateway adds, and never
// believe what git itself says. An error (an *ops.Error) refuses the request.
type Agents interface {
	Agent(r *http.Request) (Agent, error)
}

// Repositories lists the Repository objects. A repository without one does not exist here.
type Repositories interface {
	Repositories(ctx context.Context) ([]v1alpha1.Repository, error)
}

// Secrets reads one key of a Secret in the namespace of the Repository.
type Secrets interface {
	Secret(ctx context.Context, namespace string, ref v1alpha1.SecretKeyReference) (string, error)
}

// Sessions sends a message to the session of an agent.
type Sessions interface {
	// Tell sends the text, or queues it until the session can take it. key is the
	// same when the gate tries again: a text with a known key is not sent twice.
	// An *ops.Error that is not retryable ends the tries.
	Tell(ctx context.Context, sessionID, key, text string) error
}

// Limits bound what one push or repository may use. Zero fields take the default.
type Limits struct {
	PackBytes        int64         // size of one pushed pack, and of one file in it, default 100 MiB
	Objects          int           // objects in one push, default 50000
	Refs             int           // refs in one push, default 20
	Commits          int           // new commits on one ref, default 500
	Files            int           // changed files of one ref, default 2000
	TreeFiles        int           // all files of one commit, default 300000
	DiskBytes        int64         // all directories of one repository, LFS objects too, default 5 GiB
	LFSObjectBytes   int64         // one Git LFS object, default 1 GiB
	LFSPushBytes     int64         // the Git LFS objects of one push, default 2 GiB
	LFSRepoBytes     int64         // the Git LFS objects that the gate holds for one repository, default 4 GiB
	PushesPerSession int           // pushes of one session at the same time, default 2
	Time             time.Duration // one clone, fetch or push, default 10 minutes
}

func (l Limits) withDefaults() Limits {
	def(&l.PackBytes, 100<<20)
	def(&l.Objects, 50000)
	def(&l.Refs, 20)
	def(&l.Commits, 500)
	def(&l.Files, 2000)
	def(&l.TreeFiles, 300000)
	def(&l.DiskBytes, 5<<30)
	def(&l.LFSObjectBytes, 1<<30)
	def(&l.LFSPushBytes, 2<<30)
	def(&l.LFSRepoBytes, 4<<30)
	def(&l.PushesPerSession, 2)
	def(&l.Time, 10*time.Minute)
	return l
}

func def[T comparable](v *T, d T) {
	var zero T
	if *v == zero {
		*v = d
	}
}

// Options configure New.
type Options struct {
	Pool *pgxpool.Pool
	// Clock is nil for the database time.
	Clock *store.Clock
	// Dir is the data directory; it is made when it does not exist.
	Dir string
	// Git is the git binary, default "git" of the PATH.
	Git string
	// CAFile is a PEM bundle to verify the forges with, default the one git uses.
	CAFile string

	Repositories Repositories
	Secrets      Secrets
	Agents       Agents
	Sessions     Sessions
	// ProjectOf is the project of an agent, as namespace/name; nil puts every agent in default.
	ProjectOf func(agent string) string

	Limits Limits
	// Retention is how long a change waits for a decision before it expires, and
	// how long its content can be read after it ended. A mirror that nobody used
	// for that long is removed. Default 30 days.
	Retention time.Duration
	// AllowedRefs are patterns of refs that may be pushed at all, default
	// refs/heads/*. A star matches any run of characters. Nothing outside
	// refs/heads/ can be allowed.
	AllowedRefs []string
	Log         *slog.Logger
}

// Records is the part of the gate that needs only the database. The processes that serve
// the API use it; the gate process sees a decision through the event that Decide writes.
type Records struct{ o Options }

func NewRecords(pool *pgxpool.Pool, clock *store.Clock) *Records {
	return &Records{Options{Pool: pool, Clock: clock, Retention: defaultRetention}}
}

func (*Records) Decided(contract.Approval) {}

const defaultRetention = 30 * 24 * time.Hour

// Gate is the git gate.
type Gate struct {
	Records
	limits Limits
	log    *slog.Logger
	env    []string // the environment of every git
	hooks  string   // directory with the proc-receive hook
	tmp    string   // sockets of running pushes
	lock   *os.File // keeps other processes off Dir
	single *single  // keeps other gates off the database
	api    *http.Client
	// linkTLS verifies the storages that the LFS answers of forges point to.
	linkTLS *tls.Config

	// ctx ends with Close.
	ctx    context.Context
	cancel context.CancelFunc

	failures counter // of refresh
	wakeup   chan struct{}
	sockets  atomic.Int64

	mu       sync.Mutex
	repos    map[string]*repo
	pushing  map[string]int     // running pushes by session
	inFlight map[int64]bool     // changes that forward works on
	flight   map[string]int64   // bytes of LFS transfers going, by session
	crash    func(string) error // tests stop a push to the forge with it
}

var (
	_ contract.Changes = (*Gate)(nil)
	_ approval.Decider = (*Gate)(nil)
	_ approval.Decider = (*Records)(nil)
)

// New prepares the data directory and returns the gate.
func New(o Options) (_ *Gate, err error) {
	if o.Pool == nil || o.Dir == "" || o.Repositories == nil || o.Secrets == nil || o.Agents == nil || o.Sessions == nil {
		return nil, errors.New("gitgate: Pool, Dir, Repositories, Secrets, Agents and Sessions are required")
	}
	def(&o.Git, "git")
	def(&o.Retention, defaultRetention)
	if len(o.AllowedRefs) == 0 {
		o.AllowedRefs = []string{"refs/heads/*"}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Git, err = exec.LookPath(o.Git); err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	if err := CheckGit(context.Background(), o.Git); err != nil {
		return nil, err
	}
	if o.Dir, err = filepath.Abs(o.Dir); err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	g := &Gate{Records: Records{o}, limits: o.Limits.withDefaults(), log: o.Log, hooks: filepath.Join(o.Dir, "hooks"), wakeup: make(chan struct{}, 1),
		repos: map[string]*repo{}, pushing: map[string]int{}, inFlight: map[int64]bool{}, flight: map[string]int64{}}
	home := filepath.Join(o.Dir, "home")
	for _, d := range []string{home, g.hooks, filepath.Join(o.Dir, "repos")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("gitgate: %w", err)
		}
	}
	g.env = gitEnv(home, o.CAFile)
	if g.api, err = newAPIClient(o.CAFile); err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	if g.linkTLS, err = newLinkTLS(o.CAFile); err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	if g.lock, err = os.OpenFile(filepath.Join(o.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600); err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	defer func() {
		if err != nil {
			_ = g.lock.Close()
		}
	}()
	if err := syscall.Flock(int(g.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, fmt.Errorf("gitgate: another process uses %s: %w", o.Dir, err)
	}
	g.single = &single{config: o.Pool.Config().ConnConfig.Copy()}
	if err := g.single.hold(context.Background()); err != nil {
		return nil, fmt.Errorf("gitgate: the lock of the database: %w", err)
	}
	defer func() {
		if err != nil {
			g.single.release()
		}
	}()
	dirs, err := filepath.Glob(filepath.Join(o.Dir, "repos", "*", "*.git"))
	if err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	for _, dir := range dirs {
		if err := removeLocks(dir); err != nil {
			return nil, fmt.Errorf("gitgate: %w", err)
		}
	}
	if err := g.installHook(); err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	// Not below Dir: the path of a unix socket has to be short.
	if g.tmp, err = os.MkdirTemp("", "gate"); err != nil {
		return nil, fmt.Errorf("gitgate: %w", err)
	}
	g.ctx, g.cancel = context.WithCancel(context.Background())
	return g, nil
}

// Close stops what still runs and releases the data directory.
func (g *Gate) Close() {
	g.cancel()
	_ = os.RemoveAll(g.tmp)
	g.single.release()
	_ = syscall.Flock(int(g.lock.Fd()), syscall.LOCK_UN) // a git that just starts may share the file
	_ = g.lock.Close()
}

// Serve answers git on ln until ctx ends, or until another gate has taken over.
func (g *Gate) Serve(ctx context.Context, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(g.ctx, cancel)()
	hs := &http.Server{Handler: g.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	stopped := context.AfterFunc(ctx, func() {
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if hs.Shutdown(shutdown) != nil {
			_ = hs.Close()
		}
	})
	defer stopped()
	if err := hs.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// wake makes Run look for work now.
func (g *Gate) wake() {
	select {
	case g.wakeup <- struct{}{}:
	default:
	}
}
