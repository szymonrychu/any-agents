package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/szymonrychu/any-agents/internal/agenttools"
	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

const gib = int64(1) << 30

var chat = kagent.AgentRef{Namespace: "agents", Name: "chat"}

// canary is shaped like a GitHub token, so the masking of the transcript package knows it. It is
// built here so that the source holds no token-like text.
var canary = "ghp_" + strings.Repeat("Zq7Kd2", 6)

// logs collects what the service logs, so a test can look for what must not be in it.
type logs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// world is what several replicas of the service share: the database, kagent and the log.
type world struct {
	t    *testing.T
	url  string
	fake *fakekagent.Server
	log  *logs
}

func newWorld(t *testing.T, actors int32) *world {
	t.Helper()
	w := &world{t: t, url: storetest.EmptyURL(t), fake: fakekagent.New(t), log: &logs{}}
	w.fake.AddWorker(&ateapi.Worker{
		Metadata: &ateapi.ResourceMetadata{Name: "w1"}, WorkerNamespace: "ate-system", WorkerPool: "default", WorkerPod: "w1-pod", NodeName: "n1",
		Status: &ateapi.WorkerStatus{
			State: ateapi.WorkerState_WORKER_STATE_ACTIVE, RegisteredEpoch: 1,
			Capacity:       &ateapi.WorkerResources{CpuMillicores: 8000, MemoryBytes: 16 * gib, Actors: actors},
			Allocated:      &ateapi.WorkerResources{},
			SandboxClasses: []*ateapi.WorkerSandboxClass{{SandboxClass: "microvm", DefaultRuntime: &ateapi.WorkerSandboxRuntime{}}},
		},
	})
	w.fake.AddActorTemplate(&ateapi.ActorTemplate{
		Metadata:  &ateapi.ResourceMetadata{Atespace: "agents", Name: "chat"},
		Resources: &ateapi.ResourceRequirements{Limits: &ateapi.Resources{CpuMillicores: 500, MemoryBytes: gib}},
	})
	w.fake.AddAgent(chat, "a chat agent", true)
	return w
}

// replica is one running copy of the service.
type replica struct {
	*app.App
	base string
	srv  *httptest.Server
}

// allowAgentOps switches on, besides the default set, the operations that agents may call.
func (r *replica) allowAgentOps(t *testing.T, names ...string) {
	t.Helper()
	enabled := append(slices.Clone(agenttools.Default), names...)
	if _, err := r.AgentTools.AgentToolsPut(t.Context(), contract.AgentToolsPutIn{Enabled: enabled}); err != nil {
		t.Fatal(err)
	}
}

func (w *world) start(t *testing.T, env []string, opts ...func(*app.Options)) *replica {
	t.Helper()
	all := append([]string{
		brand.EnvPrefix + "DATABASE_URL=" + w.url,
		brand.EnvPrefix + "KAGENT_URL=" + w.fake.URL,
		brand.EnvPrefix + "OWNER_ISSUER=https://id.example.com",
		brand.EnvPrefix + "OWNER_SUBJECT=owner",
		brand.EnvPrefix + `AGENTS={"agents/chat":{"template":"agents/chat"}}`,
		brand.EnvPrefix + "LIMITS_POLL=100ms",
		brand.EnvPrefix + "LIMITS_BACKOFF=100ms",
		brand.EnvPrefix + "METRICS_LISTEN=127.0.0.1:0",
	}, env...)
	cfg, err := config.Load(all, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := app.Options{Log: slog.New(slog.NewTextHandler(w.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		LeaderRetry: 50 * time.Millisecond, LeaderCheck: 50 * time.Millisecond}
	for _, f := range opts {
		f(&o)
	}
	a, err := app.New(t.Context(), cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	r := &replica{App: a, srv: httptest.NewServer(a.Handler())}
	r.base = r.srv.URL
	a.Start(t.Context())
	t.Cleanup(func() { r.srv.Close(); a.Close() })
	return r
}

// call runs one operation over HTTP and returns the status and the JSON body.
func (r *replica) call(method, path string, body any) (int, map[string]any) {
	r.srv.Config.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil)) // keeps the import of httptest honest
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, r.base+"/api/v1"+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (r *replica) must(t *testing.T, method, path string, body any) map[string]any {
	t.Helper()
	code, out := r.call(method, path, body)
	if code != 200 {
		t.Fatalf("%s %s = %d %v", method, path, code, out)
	}
	return out
}

// tool calls one operation over MCP and returns its structured result.
func (r *replica) tool(t *testing.T, name string, args map[string]any) map[string]any {
	t.Helper()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: r.base + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	if res.IsError {
		t.Fatalf("tool %s: %s", name, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func str(m map[string]any, keys ...string) string {
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[k]
	}
	s, _ := cur.(string)
	return s
}

func list(m map[string]any, key string) []any {
	l, _ := m[key].([]any)
	return l
}

// runState polls a run until it has the state.
func (r *replica) waitRun(t *testing.T, id, state string) map[string]any {
	t.Helper()
	var run map[string]any
	eventually(t, "run "+id+" to be "+state, func() bool {
		_, got := r.call("GET", "/runs/"+id, nil)
		run, _ = got["run"].(map[string]any)
		return str(run, "state") == state
	})
	return run
}

func createRun(t *testing.T, r *replica, prompt string) string {
	t.Helper()
	return str(r.must(t, "POST", "/runs", map[string]any{"agent": map[string]any{"namespace": "agents", "name": "chat"}, "prompt": prompt}), "id")
}

func TestARunIsCreatedStartedStreamedAndFinished(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		tn.Think("let me look")
		tn.ToolCall("c1", "bash", map[string]any{"command": "ls"})
		tn.ToolResult("c1", "bash", "README.md")
		tn.Say("all done")
		tn.Finish()
	})
	r := w.start(t, nil)
	id := createRun(t, r, "list the files")
	run := r.waitRun(t, id, "succeeded")
	session := str(run, "session_id")
	if session == "" || str(run, "agent", "name") != "chat" || run["attempt"].(float64) != 1 {
		t.Fatalf("run = %v", run)
	}
	if n := len(w.fake.Sessions()); n != 1 {
		t.Fatalf("%d sessions in kagent", n)
	}

	eventually(t, "the session to be idle", func() bool {
		_, s := r.call("GET", "/sessions/"+session, nil)
		return str(s, "state") == "idle"
	})
	s := r.must(t, "GET", "/sessions/"+session, nil)
	if str(s, "run_id") != id || str(s, "root_session_id") != session || str(s, "agent", "name") != "chat" {
		t.Fatalf("session = %v", s)
	}
	items := r.must(t, "GET", "/sessions/"+session+"/items", nil)
	var kinds []string
	for i, it := range list(items, "items") {
		m := it.(map[string]any)
		if int(m["seq"].(float64)) != i+1 {
			t.Fatalf("seq of item %d is %v", i, m["seq"])
		}
		kinds = append(kinds, str(m, "role")+":"+str(m, "kind"))
	}
	if got := strings.Join(kinds, " "); got != "user:text agent:thought agent:tool_call agent:tool_result agent:text agent:status" {
		t.Fatalf("items = %s", got)
	}
	if str(items, "next_cursor") != "6" {
		t.Fatalf("next_cursor = %v", items["next_cursor"])
	}
	// The same over MCP.
	via := r.tool(t, "session_items", map[string]any{"id": session, "after": "3"})
	if len(list(via, "items")) != 3 {
		t.Fatalf("mcp items = %v", via)
	}
	if got := r.tool(t, "run_get", map[string]any{"id": id}); str(got, "run", "state") != "succeeded" {
		t.Fatalf("mcp run = %v", got)
	}
	tree := r.must(t, "GET", "/session-tree", nil)
	groups := list(tree, "groups")
	if len(groups) != 1 || len(list(groups[0].(map[string]any), "sessions")) != 1 {
		t.Fatalf("tree = %v", tree)
	}
}

func TestAPoolThatIsFullShowsTheReasonAndTheRunStartsLater(t *testing.T) {
	w := newWorld(t, 1)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "first") {
			tn.Hang()
			return
		}
		tn.Say("second ran")
		tn.Finish()
	})
	r := w.start(t, nil)
	first := createRun(t, r, "first")
	r.waitRun(t, first, "running")
	second := createRun(t, r, "second")
	var reason map[string]any
	eventually(t, "the reason no_slot", func() bool {
		_, got := r.call("GET", "/runs/"+second, nil)
		reason, _ = got["run"].(map[string]any)["wait_reason"].(map[string]any)
		return str(reason, "code") == "no_slot"
	})
	if !strings.Contains(str(reason, "message"), "No free slot") {
		t.Fatalf("reason = %v", reason)
	}
	q := r.must(t, "GET", "/queue", nil)
	waiting := list(q, "waiting")
	if len(waiting) != 1 || str(waiting[0].(map[string]any), "wait_reason", "code") != "no_slot" {
		t.Fatalf("queue = %v", q)
	}
	r.must(t, "POST", "/runs/"+first+"/cancel", map[string]any{})
	r.waitRun(t, first, "cancelled")
	r.waitRun(t, second, "succeeded")
}

func TestACrashedSessionIsRevertedAndContinued(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "interrupted") {
			tn.Say("recovered")
			tn.Finish()
			return
		}
		tn.ToolCall("c1", "bash", map[string]any{"command": "make build"})
		tn.Hang()
	})
	r := w.start(t, nil)
	id := createRun(t, r, "build it")
	run := r.waitRun(t, id, "running")
	session := str(run, "session_id")
	eventually(t, "the tool call to be stored", func() bool {
		_, items := r.call("GET", "/sessions/"+session+"/items", nil)
		return len(list(items, "items")) >= 2
	})
	w.fake.CrashActor(session, "OOMKilled: the container used more memory than its limit")
	run = r.waitRun(t, id, "succeeded")
	if run["attempt"].(float64) != 2 {
		t.Fatalf("attempt = %v", run["attempt"])
	}
	if got := w.fake.Reverted(); len(got) != 1 || got[0] != session {
		t.Fatalf("reverted = %v", got)
	}
	if len(w.fake.Sessions()) != 1 {
		t.Fatalf("the recovery started a second session")
	}
	detail := r.must(t, "GET", "/runs/"+id, nil)
	attempts := list(detail, "attempts")
	if len(attempts) != 2 || str(attempts[0].(map[string]any), "cause") != "memory_limit" || str(attempts[1].(map[string]any), "kind") != "recover" {
		t.Fatalf("attempts = %v", attempts)
	}
}

func TestASilentSessionIsCancelledAndContinued(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "interrupted") {
			tn.Say("back")
			tn.Finish()
			return
		}
		tn.Hang()
	})
	r := w.start(t, nil)
	id := createRun(t, r, "wait forever")
	r.waitRun(t, id, "running")
	r.Clock.Advance(30 * time.Minute) // longer than the silence the policy allows
	run := r.waitRun(t, id, "succeeded")
	detail := r.must(t, "GET", "/runs/"+id, nil)
	attempts := list(detail, "attempts")
	if run["attempt"].(float64) != 2 || len(attempts) != 2 || str(attempts[0].(map[string]any), "cause") != "silent" {
		t.Fatalf("attempts = %v", attempts)
	}
	if len(w.fake.Sessions()) != 1 {
		t.Fatal("a second session was started")
	}
}

func TestALostAnswerToTheStartFindsTheSessionAndStartsNoSecondOne(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("hi"); tn.Finish() })
	w.fake.DropNextResponse("SendMessage")
	r := w.start(t, nil)
	id := createRun(t, r, "start me")
	eventually(t, "the attempt to be unclear", func() bool {
		var n int
		err := r.Pool.QueryRow(t.Context(), "SELECT count(*) FROM run_attempts WHERE run_id = 1 AND state = 'verifying'").Scan(&n)
		return err == nil && n == 1
	})
	r.Clock.Advance(time.Minute) // the lease of the unclear start ends
	r.waitRun(t, id, "succeeded")
	if n := len(w.fake.Sessions()); n != 1 {
		t.Fatalf("%d sessions", n)
	}
}

// killAt returns an option that kills the service when the dispatcher reaches the crash point:
// the loop ends where it stands, and the replica is closed without finishing the step.
func killAt(point string, killed chan<- struct{}, kill func()) func(*app.Options) {
	var once sync.Once
	return func(o *app.Options) {
		o.Dispatcher = append(o.Dispatcher, queue.WithCrashHook(func(p string) {
			if p != point {
				return
			}
			once.Do(func() {
				close(killed)
				go kill()
			})
			runtime.Goexit()
		}))
	}
}

func TestKillingTheServiceBetweenAnyTwoStepsLosesNothingAndStartsNothingTwice(t *testing.T) {
	for _, point := range []string{queue.CrashClaimed, queue.CrashSent, queue.CrashRecorded} {
		t.Run(point, func(t *testing.T) {
			w := newWorld(t, 4)
			w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("done"); tn.Finish() })
			killed := make(chan struct{})
			var first *replica
			var ready sync.WaitGroup
			ready.Add(1)
			first = w.start(t, nil, killAt(point, killed, func() { ready.Wait(); first.srv.Close(); first.Close() }))
			ready.Done()
			id := createRun(t, first, "work")
			select {
			case <-killed:
			case <-time.After(20 * time.Second):
				t.Fatalf("the dispatcher did not reach %s", point)
			}
			eventually(t, "the first replica to be gone", func() bool { return !first.Leader.IsLeader() })
			second := w.start(t, nil)
			second.Clock.Advance(10 * time.Minute) // the lease of the dead dispatcher ends
			second.waitRun(t, id, "succeeded")
			if n := len(w.fake.Sessions()); n != 1 {
				t.Fatalf("%d sessions after a kill at %s", n, point)
			}
			if n := len(w.fake.Turns(w.fake.Sessions()[0].ID)); n != 1 {
				t.Fatalf("%d turns after a kill at %s", n, point)
			}
			var quotas int
			_ = second.Pool.QueryRow(t.Context(), "SELECT count(*) FROM run_attempts WHERE run_id = $1", 1).Scan(&quotas)
			if quotas != 1 {
				t.Fatalf("%d attempts", quotas)
			}
		})
	}
}

func TestTwoReplicasRunOneDispatcherAndOneWatcher(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("ok"); tn.Finish() })
	a := w.start(t, nil)
	b := w.start(t, nil)
	eventually(t, "a leader", func() bool { return a.Leader.IsLeader() != b.Leader.IsLeader() })
	leader, other := a, b
	if b.Leader.IsLeader() {
		leader, other = b, a
	}
	// Either replica takes the request; only the leader's loops run it.
	id := createRun(t, other, "through the replica that does not lead")
	other.waitRun(t, id, "succeeded")
	if n := len(w.fake.Sessions()); n != 1 {
		t.Fatalf("%d sessions", n)
	}
	leader.Close()
	eventually(t, "the other replica to lead", func() bool { return other.Leader.IsLeader() })
	id2 := createRun(t, other, "after the leader is gone")
	other.waitRun(t, id2, "succeeded")
	if n := len(w.fake.Sessions()); n != 2 {
		t.Fatalf("%d sessions", n)
	}
	_ = fmt.Sprint
}

func TestSessionOperationsOverHTTPAndTheAgentList(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "stay") {
			tn.Hang()
			return
		}
		tn.Say("ok")
		tn.Finish()
	})
	r := w.start(t, nil)
	agents := r.must(t, "GET", "/agents", nil)
	if a := list(agents, "items")[0].(map[string]any); a["ready"] != true || str(a, "name") != "chat" {
		t.Fatalf("agents = %v", agents)
	}
	id := createRun(t, r, "first")
	session := str(r.waitRun(t, id, "succeeded"), "session_id")
	eventually(t, "the session to be idle", func() bool { return str(r.must(t, "GET", "/sessions/"+session, nil), "state") == "idle" })

	// A message to an idle session is queued as a run that continues it; the same key sends once.
	body := map[string]any{"text": "again", "idempotency_key": "k1"}
	a := r.must(t, "POST", "/sessions/"+session+"/messages", body)
	b := r.must(t, "POST", "/sessions/"+session+"/messages", body)
	if str(a, "disposition") != "queued" || str(a, "run_id") != str(b, "run_id") {
		t.Fatalf("send = %v, again = %v", a, b)
	}
	if code, _ := r.call("POST", "/sessions/"+session+"/messages", map[string]any{"text": "other", "idempotency_key": "k1"}); code != 409 {
		t.Fatalf("a reused key with another text = %d", code)
	}
	r.waitRun(t, str(a, "run_id"), "succeeded")

	// Rename, archive and the lists.
	r.must(t, "PATCH", "/sessions/"+session, map[string]any{"name": "Renamed"})
	if str(r.must(t, "GET", "/sessions/"+session, nil), "name") != "Renamed" {
		t.Fatal("not renamed")
	}
	r.must(t, "POST", "/sessions/"+session+"/archive", map[string]any{"archived": true})
	if got := list(r.must(t, "GET", "/sessions", nil), "items"); len(got) != 0 {
		t.Fatalf("archived session listed: %v", got)
	}
	if got := list(r.must(t, "GET", "/sessions?archived=true", nil), "items"); len(got) != 1 {
		t.Fatalf("archived list = %v", got)
	}

	// Interrupt stops a working session; delete needs force while it works.
	busy := str(r.waitRun(t, createRun(t, r, "stay"), "running"), "session_id")
	eventually(t, "the session row", func() bool { code, _ := r.call("GET", "/sessions/"+busy, nil); return code == 200 })
	if code, _ := r.call("DELETE", "/sessions/"+busy, nil); code != 409 {
		t.Fatalf("delete of a working session = %d", code)
	}
	if out := r.must(t, "POST", "/sessions/"+busy+"/interrupt", map[string]any{"reason": "test"}); len(list(out, "stopped")) != 1 {
		t.Fatalf("interrupt = %v", out)
	}
	r.must(t, "DELETE", "/sessions/"+busy+"?force=true", nil)
	if code, _ := r.call("GET", "/sessions/"+busy, nil); code != 404 {
		t.Fatalf("deleted session = %d", code)
	}
}

// everything reads what the service shows about a session and a run, over HTTP and over MCP.
func (r *replica) everything(t *testing.T, session, run string) string {
	t.Helper()
	var all strings.Builder
	for _, p := range []string{"/sessions/" + session, "/sessions/" + session + "/items", "/session-tree", "/sessions", "/runs/" + run, "/runs", "/queue", "/agents", "/audit", "/dashboard", "/attention", "/me"} {
		_, out := r.call("GET", p, nil)
		b, _ := json.Marshal(out)
		all.Write(b)
	}
	for name, args := range map[string]map[string]any{
		"session_items": {"id": session}, "event_list": {}, "audit_list": {}, "dashboard_get": {}, "attention_list": {}, "session_get": {"id": session}, "run_get": {"id": run},
	} {
		b, _ := json.Marshal(r.tool(t, name, args))
		all.Write(b)
	}
	return all.String()
}

func TestASecretInAgentOutputNeverReachesTheAPIMCPLogOrEvents(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		tn.Think("the token is " + canary)
		tn.ToolCall("c1", "bash", map[string]any{"command": "curl -H 'Authorization: token " + canary + "'"})
		tn.ToolResult("c1", "bash", "echo "+canary)
		tn.Say("leaked " + canary)
		tn.Fail("failed with " + canary)
	})
	r := w.start(t, nil)
	id := createRun(t, r, "use the token "+canary)
	run := r.waitRun(t, id, "failed")
	session := str(run, "session_id")
	eventually(t, "the session to settle", func() bool {
		_, items := r.call("GET", "/sessions/"+session+"/items", nil)
		return len(list(items, "items")) >= 5
	})
	if shown := r.everything(t, session, id); strings.Contains(shown, canary) {
		t.Fatalf("the secret is in what the API or MCP shows: %.400s", shown)
	}
	// What the agent said is masked before it is stored; the prompt a person wrote is kept as given,
	// because the agent gets it, and is masked on the way out.
	var stored int
	if err := r.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM events WHERE type LIKE 'session.%' AND data::text LIKE '%' || $1 || '%')
		+ (SELECT count(*) FROM session_items WHERE text LIKE '%' || $1 || '%' OR tool::text LIKE '%' || $1 || '%')
		+ (SELECT count(*) FROM runs WHERE outcome::text LIKE '%' || $1 || '%')`, canary).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("%d rows hold the secret", stored)
	}
	var audited int
	if err := r.Pool.QueryRow(t.Context(), "SELECT count(*) FROM audit WHERE detail::text LIKE '%' || $1 || '%' OR target LIKE '%' || $1 || '%'", canary).Scan(&audited); err != nil || audited != 0 {
		t.Fatalf("%d audit rows hold the secret, err %v", audited, err)
	}
	if strings.Contains(w.log.String(), canary) {
		t.Fatalf("the secret is in the log: %s", w.log.String())
	}
}

// sse reads a stream until it has n frames or the time ends, and returns them as "id|event|data".
func (r *replica) sse(t *testing.T, path, lastID string, n int) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/api/v1"+path, nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var frames []string
	var id, name, data string
	buf := make([]byte, 0, 1<<16)
	tmp := make([]byte, 4096)
	for len(frames) < n {
		k, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:k]...)
		for {
			i := bytes.Index(buf, []byte("\n\n"))
			if i < 0 {
				break
			}
			id, name, data = "", "", ""
			for _, line := range strings.Split(string(buf[:i]), "\n") {
				switch {
				case strings.HasPrefix(line, "id: "):
					id = line[4:]
				case strings.HasPrefix(line, "event: "):
					name = line[7:]
				case strings.HasPrefix(line, "data: "):
					data = line[6:]
				}
			}
			buf = buf[i+2:]
			if name != "" && name != "session" {
				frames = append(frames, id+"|"+name+"|"+data)
			}
		}
		if err != nil {
			break
		}
	}
	return frames
}

func TestTheEventLogStreamsResumesByIDAndResetsWhenTheCursorIsTooOld(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("ok"); tn.Finish() })
	r := w.start(t, nil)
	id := createRun(t, r, "one")
	r.waitRun(t, id, "succeeded")
	all := r.sse(t, "/events", "0", 4)
	if len(all) < 4 || !strings.HasPrefix(all[0], "1|run.created|") || !strings.Contains(all[0], `"id":"`+id+`"`) {
		t.Fatalf("events = %v", all)
	}
	// Resume after the second event: the stream goes on with the third.
	secondID := strings.SplitN(all[1], "|", 2)[0]
	rest := r.sse(t, "/events", secondID, 1)
	if len(rest) == 0 || strings.SplitN(rest[0], "|", 2)[0] != strings.SplitN(all[2], "|", 2)[0] {
		t.Fatalf("resumed = %v, want after %s: %v", rest, secondID, all)
	}
	// A cursor before what retention removed gets a reset.
	if _, err := r.Pool.Exec(t.Context(), "SELECT purge_events(now() + interval '1 hour')"); err != nil {
		t.Fatal(err)
	}
	if got := r.sse(t, "/events", "1", 1); len(got) != 1 || !strings.Contains(got[0], "reset|") || !strings.Contains(got[0], "cursor_too_old") {
		t.Fatalf("too old = %v", got)
	}
}

func TestEventListWaitsForNewsAndThePageResumes(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("ok"); tn.Finish() })
	r := w.start(t, nil)
	first, err := r.Events.List(t.Context(), contract.EventListIn{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan []contract.Event, 1)
	go func() {
		got, err := r.Events.List(t.Context(), contract.EventListIn{After: first.NextCursor, Wait: "20s", Topics: []string{"run.created"}})
		if err != nil {
			t.Error(err)
		}
		done <- got.Items
	}()
	time.Sleep(200 * time.Millisecond)
	id := createRun(t, r, "wake the poll")
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Type != "run.created" || got[0].Subject.ID != id || got[0].Data["prompt"] != "wake the poll" {
			t.Fatalf("events = %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the long poll did not return")
	}
	if _, err := r.Events.List(t.Context(), contract.EventListIn{After: "abc"}); err == nil {
		t.Fatal("a cursor that is not a number was accepted")
	}
}

func TestTheSessionStreamSendsItemsWithTheirSeqAndResumes(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Think("hm"); tn.Say("ok"); tn.Finish() })
	r := w.start(t, nil)
	id := createRun(t, r, "stream me")
	session := str(r.waitRun(t, id, "succeeded"), "session_id")
	eventually(t, "the items", func() bool {
		_, items := r.call("GET", "/sessions/"+session+"/items", nil)
		return len(list(items, "items")) >= 4
	})
	got := r.sse(t, "/sessions/"+session+"/stream", "1", 4)
	var items []string
	for _, f := range got {
		if strings.Contains(f, "|item|") {
			items = append(items, strings.SplitN(f, "|", 2)[0])
		}
	}
	if len(items) < 3 || items[0] != "2" || items[1] != "3" {
		t.Fatalf("frames = %v", got)
	}
}

func TestSystemDashboardAttentionAuditAndVisits(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Fail("boom") })
	r := w.start(t, nil)
	if got := r.must(t, "GET", "/system", nil); str(got, "name") != "any-agents" || got["kagent"].(map[string]any)["reachable"] != true {
		t.Fatalf("system = %v", got)
	}
	me := r.must(t, "GET", "/me", nil)
	if len(list(me, "operations")) < 50 || str(me, "actor", "subject") != "dev" {
		t.Fatalf("me = %v", me)
	}
	id := createRun(t, r, "fail")
	r.waitRun(t, id, "failed")
	att := list(r.must(t, "GET", "/attention", nil), "items")
	if len(att) != 1 || str(att[0].(map[string]any), "kind") != "failed_run" || str(att[0].(map[string]any), "run_id") != id {
		t.Fatalf("attention = %v", att)
	}
	r.must(t, "POST", "/runs/"+id+"/retry", map[string]any{})
	eventually(t, "the retry to take the failed run off the attention list", func() bool {
		for _, a := range list(r.must(t, "GET", "/attention", nil), "items") {
			if str(a.(map[string]any), "run_id") == id {
				return false
			}
		}
		return true
	})
	var dash map[string]any
	eventually(t, "the dashboard to show healthy loops", func() bool {
		dash = r.must(t, "GET", "/dashboard", nil)
		ok := 0
		for _, h := range list(dash, "health") {
			if str(h.(map[string]any), "status") == "ok" {
				ok++
			}
		}
		return ok == 5
	})
	if dash["last_24h"].(map[string]any)["runs_failed"].(float64) < 1 || len(list(dash, "pools")) != 1 {
		t.Fatalf("dashboard = %v", dash)
	}
	rec := list(r.must(t, "GET", "/audit?operation=run_retry", nil), "items")
	if len(rec) != 1 || str(rec[0].(map[string]any), "outcome") != "ok" || str(rec[0].(map[string]any), "actor", "subject") != "dev" {
		t.Fatalf("audit = %v", rec)
	}
	first := r.must(t, "POST", "/me/visit", map[string]any{"at": time.Now().Add(-time.Hour).Format(time.RFC3339)})
	later := r.must(t, "POST", "/me/visit", map[string]any{"at": time.Now().Add(-2 * time.Hour).Format(time.RFC3339)})
	if str(first, "last_visit_at") != str(later, "last_visit_at") {
		t.Fatalf("the last visit moved back: %v then %v", first, later)
	}
}

func TestMetricsAndReadinessThatFailsWithoutTheDatabase(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("ok"); tn.Finish() })
	r := w.start(t, nil)
	r.waitRun(t, createRun(t, r, "count me"), "succeeded")
	get := func(path string) (int, string) {
		resp, err := http.Get(r.base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, _ := get("/metrics"); code != 404 {
		t.Fatalf("/metrics on the public listener = %d, want 404", code)
	}
	resp, err := http.Get("http://" + r.MetricsAddr().String() + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	body := string(raw)
	for _, want := range []string{`any_agents_runs{state="succeeded"} 1`, "any_agents_leader 1", `any_agents_loop_last_round_seconds{loop="dispatcher"}`, "any_agents_event_rewrite_errors 0"} {
		if resp.StatusCode != 200 || !strings.Contains(body, want) {
			t.Fatalf("metrics = %d, missing %q:\n%s", resp.StatusCode, want, body)
		}
	}
	if code, _ := get("/readyz"); code != 200 {
		t.Fatalf("readyz = %d", code)
	}
	r.Close() // closes the pool, as a lost database would leave it
	if code, _ := get("/readyz"); code != 503 {
		t.Fatalf("readyz without the database = %d", code)
	}
	if code, _ := get("/healthz"); code != 200 {
		t.Fatalf("healthz must stay up without the database, got %d", code)
	}
}

func TestARunThatWaitsForAnAnswerEndsWhenItsSessionIsGone(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		_, _ = tn.Ask(fakekagent.Question{Text: "which one?", Choices: []string{"a", "b"}})
	})
	r := w.start(t, nil)
	id := createRun(t, r, "ask")
	run := r.waitRun(t, id, "waiting_input")
	w.fake.ExpireSession(str(run, "session_id"))
	eventually(t, "the run to leave waiting_input", func() bool {
		r.Clock.Advance(time.Minute)
		_, got := r.call("GET", "/runs/"+id, nil)
		run, _ := got["run"].(map[string]any)
		return str(run, "state") != "waiting_input" && str(run, "state") != "recovering"
	})
}

func TestATurnThatFailedOnMemoryGivesTheCauseOnTheSessionAndTheRun(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Fail("the sandbox ran out of memory") })
	r := w.start(t, nil)
	id := createRun(t, r, "build it")
	run := r.waitRun(t, id, "failed")
	if got := str(run, "outcome", "cause"); got != "memory_limit" {
		t.Fatalf("run cause = %q, run = %v", got, run)
	}
	s := r.must(t, "GET", "/sessions/"+str(run, "session_id"), nil)
	if str(s, "state") != "failed" || str(s, "cause") != "memory_limit" {
		t.Fatalf("session = %v", s)
	}
}

func TestAnInterruptedSessionSaysItWasStoppedAndItsOpenToolCallIsClosed(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		tn.ToolCall("c1", "bash", map[string]any{"command": "sleep 99"})
		tn.Hang()
	})
	r := w.start(t, nil)
	id := createRun(t, r, "wait")
	session := str(r.waitRun(t, id, "running"), "session_id")
	eventually(t, "the tool call to be stored", func() bool {
		_, items := r.call("GET", "/sessions/"+session+"/items", nil)
		return len(list(items, "items")) >= 2
	})
	r.must(t, "POST", "/sessions/"+session+"/interrupt", map[string]any{"reason": "test"})
	r.waitRun(t, id, "cancelled")
	eventually(t, "the session to say it was stopped", func() bool {
		_, s := r.call("GET", "/sessions/"+session, nil)
		return str(s, "cause") == "stopped"
	})
	if s := r.must(t, "GET", "/sessions/"+session, nil); str(s, "state") != "idle" {
		t.Fatalf("session = %v", s)
	}
	closed := false
	for _, it := range list(r.must(t, "GET", "/sessions/"+session+"/items", nil), "items") {
		m := it.(map[string]any)
		if str(m, "kind") == "tool_result" && str(m, "tool", "call_id") == "c1" && m["tool"].(map[string]any)["is_error"] == true {
			closed = true
		}
	}
	if !closed {
		t.Fatal("the open tool call has no end")
	}
}

func TestAMessageToAWorkingSessionIsAQueuedRunOfItsOwn(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "first message") {
			tn.Hang()
			return
		}
		tn.Finish()
	})
	r := w.start(t, nil)
	session := str(r.waitRun(t, createRun(t, r, "stay"), "succeeded"), "session_id")
	eventually(t, "the session row", func() bool { code, _ := r.call("GET", "/sessions/"+session, nil); return code == 200 })
	r.must(t, "POST", "/sessions/"+session+"/messages", map[string]any{"text": "first message"})
	r.waitRun(t, "2", "running")
	out := r.must(t, "POST", "/sessions/"+session+"/messages", map[string]any{"text": "and this"})
	if str(out, "disposition") != "queued" {
		t.Fatalf("send = %v", out)
	}
	run := r.must(t, "GET", "/runs/"+str(out, "run_id"), nil)
	if str(run, "run", "state") != "queued" {
		t.Fatalf("run = %v", run)
	}
}

func TestAFailedTurnOfACrashedSessionIsRecoveredOnceWhicheverIsSeenFirst(t *testing.T) {
	w := newWorld(t, 4)
	var mu sync.Mutex
	continues := 0
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "interrupted") {
			mu.Lock()
			continues++
			mu.Unlock()
			tn.Say("recovered")
			tn.Finish()
			return
		}
		w.fake.CrashActor(tn.Session, "OOMKilled: the container used more memory than its limit")
		tn.Fail("the turn failed")
	})
	r := w.start(t, nil)
	id := createRun(t, r, "build it")
	run := r.waitRun(t, id, "succeeded")
	mu.Lock()
	defer mu.Unlock()
	if continues != 1 || run["attempt"].(float64) != 2 {
		t.Fatalf("continue messages = %d, run = %v", continues, run)
	}
}
