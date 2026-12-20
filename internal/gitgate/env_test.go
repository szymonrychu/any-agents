package gitgate_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/gitgate/gittest"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

// The test binary is the proc-receive hook of the gate under test.
func TestMain(m *testing.M) {
	gitgate.HookMain()
	os.Exit(m.Run())
}

const app = "example-owner/app-a"

type env struct {
	t         *testing.T
	forge     *forge
	upstream  *work // a person who pushes to the forge directly
	pool      *pgxpool.Pool
	clock     *store.Clock
	opts      gitgate.Options
	gate      *gitgate.Gate
	approvals *approval.Service
	srv       *httptest.Server
	repos     *repositories
	sessions  *sessions
	logs      *syncBuffer
	argv      string // file with the arguments of every git the gate ran
	pids      string // file with their process ids, which are their process groups too
	full      string // file that names a git command for which the disk is full
	stop      func()
}

// newEnv starts a forge with one repository and a gate in front of it.
func newEnv(t *testing.T, change func(*gitgate.Options)) *env {
	t.Helper()
	t.Parallel()
	e := &env{t: t, forge: newForge(t), pool: storetest.New(t), clock: &store.Clock{}, sessions: &sessions{}, logs: &syncBuffer{}}
	e.upstream = e.forge.create(app)
	e.repos = &repositories{list: []v1alpha1.Repository{e.repository("app-a", app)}}
	dir := t.TempDir()
	e.argv, e.pids, e.full = filepath.Join(dir, "argv"), filepath.Join(dir, "pids"), filepath.Join(dir, "full")
	e.opts = gitgate.Options{
		Pool: e.pool, Clock: e.clock, Dir: filepath.Join(t.TempDir(), "gate"), Git: e.gitWrapper(), CAFile: e.forge.ca,
		Repositories: e.repos, Secrets: secrets{e.forge}, Agents: headerAgents{}, Sessions: e.sessions,
		Log: slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	if change != nil {
		change(&e.opts)
	}
	e.start()
	t.Cleanup(func() {
		e.stop()
		if t.Failed() {
			t.Logf("the log of the gate:\n%s", e.logs)
		}
	})
	return e
}

// gitWrapper is a git that writes down its arguments, to look for tokens in them,
// and its process id. For the command that e.full names no file can grow, as on a
// full disk: each write fails.
func (e *env) gitWrapper() string {
	git, err := exec.LookPath("git")
	if err != nil {
		e.t.Fatal(err)
	}
	p := filepath.Join(e.t.TempDir(), "git")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + e.argv + "'\necho $$ >> '" + e.pids + "'\n" +
		"if [ -s '" + e.full + "' ]; then case \" $* \" in *\" $(cat '" + e.full + "') \"*) trap '' XFSZ; ulimit -f 0;; esac; fi\nexec '" + git + "' \"$@\"\n"
	gittest.WriteExecutable(e.t, p, script)
	return p
}

func (e *env) start() {
	e.t.Helper()
	g, err := gitgate.New(e.opts)
	if err != nil {
		e.t.Fatal(err)
	}
	e.gate = g
	e.approvals = approval.New(approval.Options{Pool: e.pool, Clock: e.clock, Deciders: map[contract.ApprovalKind]approval.Decider{contract.ApprovalPush: g}})
	e.srv = httptest.NewServer(g.Handler())
	var once sync.Once
	e.stop = func() { once.Do(func() { e.srv.Close(); g.Close() }) }
}

// restart is a new process on the same directory and database.
func (e *env) restart() {
	e.stop()
	e.start()
}

// run starts the background loops until the returned function is called.
func (e *env) run() (stop func()) {
	ctx, cancel := context.WithCancel(e.t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = e.gate.Run(ctx) }()
	return func() { cancel(); <-done }
}

func (e *env) repository(name, path string) v1alpha1.Repository {
	return v1alpha1.Repository{ObjectMeta: metav1.ObjectMeta{Namespace: "console", Name: name}, Spec: v1alpha1.RepositorySpec{
		Forge: v1alpha1.ProviderGitHub, Project: "default", URL: e.forge.url(path),
		ReadCredentialRef:  &v1alpha1.SecretKeyReference{Name: "forge", Key: "read"},
		WriteCredentialRef: &v1alpha1.SecretKeyReference{Name: "forge", Key: "write"},
		Agents:             []string{"*"},
	}}
}

// gateURL is the address an agent uses in place of the one of the forge.
func (e *env) gateURL(path string) string {
	return e.srv.URL + "/" + strings.TrimPrefix(e.forge.url(path), "https://")
}

// agent is a working copy without a repository whose git talks to the gate as this agent and session.
func (e *env) agent(name, session string, config ...string) *work {
	w := &work{t: e.t, dir: e.t.TempDir(), env: cleanEnv(e.t.TempDir())}
	all := append([]string{"http.extraHeader", "X-Test-Agent: " + name, "http.extraHeader", "X-Test-Session: " + session}, config...)
	w.env = append(w.env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(all)/2))
	for i := 0; i < len(all); i += 2 {
		w.env = append(w.env, "GIT_CONFIG_KEY_"+strconv.Itoa(i/2)+"="+all[i], "GIT_CONFIG_VALUE_"+strconv.Itoa(i/2)+"="+all[i+1])
	}
	return w
}

// clone is an agent with a clone of the repository through the gate.
func (e *env) clone(name, session string, config ...string) *work {
	e.t.Helper()
	w := e.agent(name, session, config...)
	w.ok("clone", "-q", e.gateURL(app), ".")
	return w
}

var heldRE = regexp.MustCompile(`\[remote rejected\] .*\(held for approval: change ([0-9]+)\)`)

// held pushes and returns the ids of the changes that git says are held.
func (w *work) held(args ...string) []string {
	w.t.Helper()
	out, err := w.git(append([]string{"push", "origin"}, args...)...)
	if err == nil {
		w.t.Fatalf("the push was not rejected:\n%s", out)
	}
	var ids []string
	for _, m := range heldRE.FindAllStringSubmatch(out, -1) {
		ids = append(ids, m[1])
	}
	if len(ids) == 0 {
		w.t.Fatalf("no change in the answer:\n%s", out)
	}
	return ids
}

func person(ctx context.Context) context.Context {
	return ops.WithActor(ctx, ops.Actor{Subject: "u1", Name: "Ada", Kind: ops.ActorPerson, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleOperator}})
}

func (e *env) change(id string) contract.Change {
	e.t.Helper()
	c, err := e.gate.ChangeGet(person(e.t.Context()), contract.ChangeIDIn{ID: id})
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *env) decide(id string, d contract.Decision, head, comment string) error {
	e.t.Helper()
	_, err := e.approvals.ApprovalDecide(person(e.t.Context()), contract.ApprovalDecideIn{ID: e.change(id).ApprovalID, Decision: d, ExpectedHead: head, Comment: comment})
	return err
}

// approve approves the change as it is now, with what it hides.
func (e *env) approve(id string) {
	e.t.Helper()
	c := e.change(id)
	if _, err := e.approvals.ApprovalDecide(person(e.t.Context()), contract.ApprovalDecideIn{ID: c.ApprovalID, Decision: contract.DecisionApprove,
		ExpectedHead: c.HeadSHA, AcknowledgeHidden: c.Hidden.Count > 0, AcknowledgeLost: c.Lost.Count > 0}); err != nil {
		e.t.Fatal(err)
	}
}

// wait waits until the change is in the state.
func (e *env) wait(id string, want contract.ChangeState) contract.Change {
	e.t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		c := e.change(id)
		if c.State == want {
			return c
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("change %s is %s (%s), want %s\nlog:\n%s", id, c.State, c.PushError, want, e.logs)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// untouched fails when anything reached the forge since before was taken.
func (e *env) untouched(before string, shas ...string) {
	e.t.Helper()
	if n := e.forge.pushCount(); n != 0 {
		e.t.Errorf("the forge got %d pushes", n)
	}
	if now := e.forge.refs(app); now != before {
		e.t.Errorf("the refs of the forge changed:\n%s\nwere\n%s", now, before)
	}
	for _, sha := range shas {
		if e.forge.has(app, sha) {
			e.t.Errorf("the forge has the object %s", sha)
		}
	}
}

func code(err error) ops.Code {
	var e *ops.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

type repositories struct {
	mu   sync.Mutex
	list []v1alpha1.Repository
}

func (r *repositories) Repositories(context.Context) ([]v1alpha1.Repository, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]v1alpha1.Repository(nil), r.list...), nil
}

func (r *repositories) edit(f func(*v1alpha1.Repository)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := *r.list[0].DeepCopy()
	f(&c)
	r.list[0] = c
}

type secrets struct{ f *forge }

func (s secrets) Secret(_ context.Context, namespace string, ref v1alpha1.SecretKeyReference) (string, error) {
	if ref.Name == "down" {
		return "", errors.New("the API server does not answer")
	}
	if namespace != "console" || ref.Name != "forge" {
		return "", ops.NotFound("no such secret")
	}
	return map[string]string{"read": s.f.read, "write": s.f.write}[ref.Key], nil
}

// headerAgents believes some headers; the real one checks the token of the actor.
type headerAgents struct{}

func (headerAgents) Agent(r *http.Request) (gitgate.Agent, error) {
	name, session, namespace := r.Header.Get("X-Test-Agent"), r.Header.Get("X-Test-Session"), "kagent"
	if n := r.Header.Get("X-Test-Namespace"); n != "" {
		namespace = n
	}
	if name == "" {
		return gitgate.Agent{}, ops.Unauthenticated("no actor token")
	}
	return gitgate.Agent{Ref: contract.AgentRef{Namespace: namespace, Name: name}, SessionID: session}, nil
}

type message struct{ session, key, text string }

type sessions struct {
	mu   sync.Mutex
	sent []message
	err  error
}

func (s *sessions) Tell(_ context.Context, session, key, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.sent = append(s.sent, message{session, key, text})
	return nil
}

func (s *sessions) all() []message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]message(nil), s.sent...)
}

// waitSent waits for n messages.
func (e *env) waitSent(n int) []message {
	e.t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if got := e.sessions.all(); len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("%d messages, want %d\nlog:\n%s", len(e.sessions.all()), n, e.logs)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
