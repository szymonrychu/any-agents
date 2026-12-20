package gitgate

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

const (
	uploadPack  = "git-upload-pack"
	receivePack = "git-receive-pack"

	// maxNegotiation bounds the body of a fetch: what the client wants and has.
	maxNegotiation = 32 << 20
)

// protocolRE is the only value of Git-Protocol that is handed to git.
var protocolRE = regexp.MustCompile(`^version=[0-2]$`)

// Handler serves the smart HTTP protocol of git and nothing else.
func (g *Gate) Handler() http.Handler { return http.HandlerFunc(g.serve) }

func (g *Gate) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		// net/http takes a request with both Content-Length and Transfer-Encoding for
		// a chunked one and removes the Content-Length, so it cannot be refused here.
		// What stands behind a body is never read as another request instead.
		w.Header().Set("Connection", "close")
	}
	path, service, advertise := route(r)
	if service == "" {
		if isLFS(r) {
			g.serveLFS(w, r)
			return
		}
		http.NotFound(w, r)
		return
	}
	agent, err := g.agentOf(r)
	if err != nil {
		g.fail(w, r, err, ops.Unauthenticated("the agent behind this request is not known"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), g.limits.Time)
	defer cancel()
	defer context.AfterFunc(g.ctx, cancel)()
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(g.limits.Time)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline.Add(10 * time.Second))

	t, err := g.find(ctx, "https://"+path, agent.String(), agent.SessionID)
	if err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	if service == receivePack && t.object.Spec.WriteCredentialRef == nil {
		g.fail(w, r, ops.Forbidden("this repository is read only here"), nil)
		return
	}
	if service == receivePack {
		if _, err := g.credential(ctx, t, t.object.Spec.WriteCredentialRef, "push to"); err != nil {
			g.fail(w, r, err, ops.Unavailable("the gate cannot reach its credentials right now, try again"))
			return
		}
	}
	rp := g.repoFor(t.key)
	rp.use.RLock()
	defer rp.use.RUnlock()
	w.Header().Set("Cache-Control", "no-cache")
	switch {
	case advertise:
		g.advertise(ctx, w, r, t, rp, service)
	case !g.exists(rp):
		http.Error(w, "fetch first", http.StatusConflict)
	case service == uploadPack:
		g.upload(ctx, w, r, rp)
	default:
		_ = rc.EnableFullDuplex()
		g.receive(ctx, w, r, push{target: t, repo: rp, agent: agent})
	}
}

// agentOf asks who is behind a request; it must be a session of an agent.
func (g *Gate) agentOf(r *http.Request) (Agent, error) {
	agent, err := g.o.Agents.Agent(r)
	if err == nil && (agent.Ref.Namespace == "" || agent.Ref.Name == "" || agent.SessionID == "") {
		err = ops.Unauthenticated("the request does not come from a session of an agent")
	}
	return agent, err
}

// route splits /<forge host>/<path>/info/refs and the two POST endpoints.
func route(r *http.Request) (repository, service string, advertise bool) {
	if r.URL.RawPath != "" { // an escaped slash or the like: never part of a name
		return "", "", false
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if repository, ok := strings.CutSuffix(path, "/info/refs"); ok && r.Method == http.MethodGet {
		if s := r.URL.Query().Get("service"); s == uploadPack || s == receivePack {
			return repository, s, true
		}
		return "", "", false
	}
	for _, s := range []string{uploadPack, receivePack} {
		if repository, ok := strings.CutSuffix(path, "/"+s); ok && r.Method == http.MethodPost {
			return repository, s, false
		}
	}
	return "", "", false
}

// fail answers with plain text, which git prints after "remote:". An error that
// is not an *ops.Error is logged and other is shown instead.
func (g *Gate) fail(w http.ResponseWriter, r *http.Request, err error, other *ops.Error) {
	e, ok := errors.AsType[*ops.Error](err)
	if !ok {
		g.log.ErrorContext(r.Context(), "git request failed", "path", r.URL.Path, "error", err)
		e = other
	}
	if e.Code == ops.CodeUnauthenticated {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	status := e.HTTPStatus()
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "5")
	}
	if isLFS(r) {
		lfsMessage(w, status, "%s", e.Message)
		return
	}
	http.Error(w, e.Message, status)
}

// advertise refreshes the mirror and lists its refs.
func (g *Gate) advertise(ctx context.Context, w http.ResponseWriter, r *http.Request, t *target, rp *repo, service string) {
	if err := g.refresh(ctx, t, rp); err != nil {
		g.fail(w, r, err, ops.Unavailable("the forge cannot be read right now, try again"))
		return
	}
	c := command{dir: rp.mirror(), args: []string{"upload-pack", "--strict", "--stateless-rpc", "--http-backend-info-refs", "."}, config: uploadConfig, env: protocol(r)}
	if service == receivePack { // has no protocol v2
		c = command{dir: rp.held(), args: []string{"receive-pack", "--stateless-rpc", "--http-backend-info-refs", "."}, config: g.receiveConfig()}
	}
	out, err := g.outputWith(ctx, c)
	if err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	w.Header().Set("Content-Type", "application/x-"+service+"-advertisement")
	if len(c.env) == 0 || c.env[0] != "GIT_PROTOCOL=version=2" {
		out = pkt("# service="+service+"\n") + "0000" + out
	}
	_, _ = io.WriteString(w, out)
}

// uploadConfig lets clients ask for any object by its id, which partial clones
// and submodules do. The mirror holds nothing but what the forge has shown.
var uploadConfig = [][2]string{{"uploadpack.allowFilter", "true"}, {"uploadpack.allowAnySHA1InWant", "true"}}

func protocol(r *http.Request) []string {
	if v := r.Header.Get("Git-Protocol"); protocolRE.MatchString(v) {
		return []string{"GIT_PROTOCOL=" + v}
	}
	return nil
}

// body is the request body, unpacked.
func body(r *http.Request) (io.Reader, error) {
	if r.Header.Get("Content-Encoding") == "gzip" {
		return gzip.NewReader(r.Body)
	}
	return r.Body, nil
}

// upload serves a clone or fetch from the mirror.
func (g *Gate) upload(ctx context.Context, w http.ResponseWriter, r *http.Request, rp *repo) {
	in, err := body(r)
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
	err = g.git(ctx, command{dir: rp.mirror(), args: []string{"upload-pack", "--strict", "--stateless-rpc", "."},
		config: uploadConfig, env: protocol(r), stdin: io.LimitReader(in, maxNegotiation), stdout: w})
	if err != nil { // a client that went away, or asked for what is not there: git told it
		g.log.DebugContext(ctx, "upload-pack", "error", err)
	}
}

// push is one push request.
type push struct {
	target *target
	repo   *repo
	agent  Agent
	forge  bool // a pull request: its objects are at the forge, the gate holds none for it
}

// receiveConfig makes git hand every ref to the hook and update none itself.
func (g *Gate) receiveConfig() [][2]string {
	return [][2]string{
		{"core.hooksPath", g.hooks},
		{"receive.procReceiveRefs", "refs"},
		{"receive.maxInputSize", strconv.FormatInt(g.limits.PackBytes, 10)},
		{"receive.denyDeletes", "true"},
		{"receive.denyNonFastForwards", "true"},
		{"receive.advertiseAtomic", "false"},
		{"receive.advertisePushOptions", "false"},
		{"receive.shallowUpdate", "false"},
		{"receive.autogc", "false"},
		{"receive.hideRefs", "refs/pull"},
		{"receive.hideRefs", "refs/merge-requests"},
		{"transfer.hideRefs", "refs/held"},
	}
}

// receive takes a push: git stores the objects, the hook asks judge about the refs.
func (g *Gate) receive(ctx context.Context, w http.ResponseWriter, r *http.Request, p push) {
	in, err := body(r)
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
	src := bufio.NewReaderSize(in, 64<<10)
	head, err := readPushHead(src)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(head.updates) == 0 { // the probe git sends before a large push
		return
	}
	// What is left is read to the end, so that the client gets to see the answer.
	defer func() { _, _ = io.Copy(io.Discard, io.LimitReader(src, 8*g.limits.PackBytes)) }()
	verdicts, done, err := g.refuseEarly(ctx, p, head)
	if err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	if verdicts != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(src, 8*g.limits.PackBytes))
		_ = head.writeReport(w, verdicts)
		return
	}
	defer done()

	socket := filepath.Join(g.tmp, strconv.FormatInt(g.sockets.Add(1), 10))
	ln, err := net.Listen("unix", socket)
	if err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		g.serveHook(ctx, ln, p)
	}()
	err = g.git(ctx, command{dir: p.repo.held(), args: []string{"receive-pack", "--stateless-rpc", "."}, config: g.receiveConfig(),
		env: []string{socketEnv + "=" + socket}, stdin: io.MultiReader(strings.NewReader(string(head.raw)), src), stdout: w})
	_ = ln.Close() // also removes the socket
	<-served
	if err != nil {
		p.repo.garbage.Store(true)
		g.log.WarnContext(ctx, "receive-pack", "repository", p.target.name, "session", p.agent.SessionID, "error", err)
	}
}

// refuseEarly refuses a push before its pack is stored: too many things, or no
// ref that could be taken. Otherwise it counts the push until done is called.
func (g *Gate) refuseEarly(ctx context.Context, p push, head *pushHead) (verdicts []verdict, done func(), err error) {
	all := func(format string, args ...any) []verdict {
		out := make([]verdict, 0, len(head.updates))
		for _, u := range head.updates {
			out = append(out, refused(u.Ref, format, args...))
		}
		return out
	}
	if n := len(head.updates); n > g.limits.Refs {
		return all("too many refs in one push, at most %d", g.limits.Refs), nil, nil
	}
	if uint64(head.objects) > uint64(g.limits.Objects) {
		return all("too many objects in one push, at most %d", g.limits.Objects), nil, nil
	}
	branch, err := g.defaultBranch(ctx, p.repo)
	if err != nil {
		return nil, nil, err
	}
	bad := all("")
	possible := false
	for i, u := range head.updates {
		bad[i].Reason = g.forbidden(p.target, branch, u)
		possible = possible || bad[i].Reason == ""
	}
	if !possible {
		return bad, nil, nil
	}
	if err := g.checkDisk(p.repo); err != nil {
		p.repo.garbage.Store(true)
		g.wake()
		if e, ok := errors.AsType[*ops.Error](err); ok {
			return all("%s", e.Message), nil, nil
		}
		return nil, nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	session := p.agent.SessionID
	if g.pushing[session] >= g.limits.PushesPerSession {
		return all("this session is already pushing, wait for that to end"), nil, nil
	}
	g.pushing[session]++
	return nil, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.pushing[session]--; g.pushing[session] == 0 {
			delete(g.pushing, session)
		}
	}, nil
}

// serveHook answers the hook of one push.
func (g *Gate) serveHook(ctx context.Context, ln net.Listener, p push) {
	conn, err := ln.Accept()
	if err != nil {
		return // git ended before its hook ran
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	var updates []refUpdate
	if err := json.NewDecoder(io.LimitReader(conn, 4*maxCommandBytes)).Decode(&updates); err != nil {
		g.log.WarnContext(ctx, "read the refs of a push", "error", err)
		return
	}
	verdicts := make([]verdict, 0, len(updates))
	for _, u := range updates {
		v, err := g.judge(ctx, p, u)
		if err != nil {
			g.log.ErrorContext(ctx, "push", "repository", p.target.name, "ref", u.Ref, "session", p.agent.SessionID, "error", err)
			v = refused(u.Ref, "the gate failed, try again later")
		}
		if v.kept == 0 {
			p.repo.garbage.Store(true)
		}
		g.log.LogAttrs(ctx, slog.LevelInfo, "push", slog.String("repository", p.target.name), slog.String("ref", u.Ref), slog.String("new", u.New),
			slog.String("agent", p.agent.String()), slog.String("session", p.agent.SessionID), slog.String("answer", v.Reason))
		verdicts = append(verdicts, v)
	}
	_ = json.NewEncoder(conn).Encode(verdicts)
}
