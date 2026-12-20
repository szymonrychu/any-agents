package app_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/gitgate/gittest"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

var gateKey = brand.EnvPrefix + "GATE_KEY=" + strings.Repeat("k", 32)

func (w *world) gate(t *testing.T, c *cluster, f *gittest.Forge) (g *app.GateProcess, stop func()) {
	t.Helper()
	var env []string
	for k, v := range map[string]string{"DATABASE_URL": w.url, "KAGENT_URL": w.fake.URL, "NAMESPACE": c.ns, "AGENT_NAMESPACE": "agents", "METRICS_LISTEN": "",
		"GATE_LISTEN": "127.0.0.1:0", "GATE_INTERNAL_LISTEN": "127.0.0.1:0", "GATE_DIR": t.TempDir(), "GATE_CA": f.CA, "PROJECTS": `{"default":{"title":"Default","repositories":{"github":["example-owner/*"]}}}`} {
		env = append(env, brand.EnvPrefix+k+"="+v)
	}
	cfg, err := config.Load(append(env, gateKey), nil)
	if err != nil {
		t.Fatal(err)
	}
	if g, err = app.NewGate(t.Context(), cfg, app.Options{Log: slog.New(slog.NewTextHandler(w.log, nil)), Kubernetes: kubetest.Config(t)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- g.Run(ctx) }()
	stop = sync.OnceFunc(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the gate ended: %v", err)
		}
		g.Close()
	})
	t.Cleanup(stop)
	return g, stop
}

func (w *world) gitToken(session string, aud ...string) string {
	tok := signintest.ActorJWT("actor/agents/"+session, map[string]any{"aud": append(aud, "kagent-agent-info"), "exp": time.Now().Add(time.Hour).Unix()})
	w.fake.AddActorToken(tok, "agents", "chat", "uid", session)
	return tok
}

func TestAPushOfAnAgentReachesTheForgeOnlyAfterAPersonApprovedExactlyThat(t *testing.T) {
	f := gittest.New(t)
	f.Create("example-owner/app-a", map[string]string{"main.go": "package main\n"})
	c := newCluster(t)
	c.create("", "v1", "secrets", map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "forge"},
		"stringData": map[string]any{"read": f.Read, "write": f.Write}})
	c.example("repositories", "repository-app-a.yaml", "app-a", func(spec map[string]any) {
		spec["url"], spec["agents"] = f.URL+"/example-owner/app-a", []any{"agents/chat"}
		spec["readCredentialRef"], spec["writeCredentialRef"] = map[string]any{"name": "forge", "key": "read"}, map[string]any{"name": "forge", "key": "write"}
		delete(spec, "gate")
	})
	w := newWorld(t, 4)
	var mu sync.Mutex
	texts := map[string][]string{}
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		mu.Lock()
		texts[tn.Session] = append(texts[tn.Session], tn.Text)
		mu.Unlock()
		tn.Finish()
	})
	heard := func(session, part string) (n int) {
		mu.Lock()
		defer mu.Unlock()
		for _, text := range texts[session] {
			n += strings.Count(text, part)
		}
		return n
	}
	g, stopGate := w.gate(t, c, f)
	r := w.start(t, append(c.env(), gateKey, brand.EnvPrefix+"GATE_URL=http://"+g.InternalAddr().String()), c.use)
	session := str(r.waitRun(t, createRun(t, r, "work"), "succeeded"), "session_id")

	through := "http://" + g.GitAddr().String() + "/" + strings.TrimPrefix(f.URL, "https://") + "/example-owner/app-a"
	as := func(token string) *gittest.Work {
		return gittest.NewWork(t, "http.extraHeader", "Authorization: Bearer "+token, "http.sslCAInfo", f.CA)
	}
	for name, token := range map[string]string{"a token for the API": w.gitToken(session, brand.Name), "no session's token": signintest.ActorJWT("actor/agents/x", map[string]any{"aud": []string{"kagent-agent-info", gatelink.Audience}})} {
		if out, err := as(token).Git("clone", "-q", through, "."); err == nil {
			t.Fatalf("%s cloned: %s", name, out)
		}
	}
	agent := as(w.gitToken(session, gatelink.Audience))
	agent.OK("clone", "-q", through, ".")
	agent.OK("checkout", "-q", "-b", "fix")
	first := agent.Commit("Fix the start", map[string]string{"main.go": "package main\n\nfunc main() {}\n"})
	refs := f.Git("example-owner/app-a", "for-each-ref")
	if out, err := agent.Git("push", f.URL+"/example-owner/app-a", "fix"); err == nil {
		t.Fatalf("a push around the gate: %s", out)
	}
	if out, err := agent.Git("push", "origin", "fix"); err == nil || !strings.Contains(out, "held for approval") {
		t.Fatalf("push = %v %s", err, out)
	}
	other := as(w.gitToken("another-session", gatelink.Audience))
	other.OK("clone", "-q", through, ".")
	other.OK("checkout", "-q", "-b", "fix")
	other.Commit("Mine", map[string]string{"x": "x"})
	if out, err := other.Git("push", "origin", "fix"); err == nil || !strings.Contains(out, "another session") {
		t.Fatalf("another session took the branch: %v %s", err, out)
	}

	waiting := func() map[string]any {
		t.Helper()
		items := list(r.must(t, "GET", "/approvals?state=pending", nil), "items")
		if len(items) != 1 {
			t.Fatalf("approvals = %v", items)
		}
		return items[0].(map[string]any)
	}
	a := waiting()
	id := str(a, "change_id")
	if str(a, "kind") != "push" || str(a, "session_id") != session || f.Has("example-owner/app-a", first) || f.Git("example-owner/app-a", "for-each-ref") != refs {
		t.Fatalf("before the decision: approval %v, forge %s", a, f.Git("example-owner/app-a", "for-each-ref"))
	}
	if d := r.must(t, "GET", "/changes/"+id+"/file?path=main.go", nil); len(list(d, "hunks")) != 1 {
		t.Fatalf("diff = %v", d)
	}
	r.must(t, "POST", "/approvals/"+str(a, "id")+"/decision", map[string]any{"decision": "approve", "expected_head": first})
	decided := time.Now()
	eventually(t, "the forge to have the commit", func() bool { return str(r.must(t, "GET", "/changes/"+id, nil), "state") == "pushed" })
	t.Logf("pushed %s after the decision", time.Since(decided))
	if got := f.Git("example-owner/app-a", "rev-parse", "refs/heads/fix"); got != first {
		t.Fatalf("the forge has %s, approved was %s", got, first)
	}
	eventually(t, "the session to hear of it", func() bool { return heard(session, "Change "+id+" is approved and pushed") == 1 })

	second := agent.Commit("Again", map[string]string{"main.go": "package main\n\nfunc main() { panic(1) }\n"})
	if out, err := agent.Git("push", "origin", "fix"); err == nil || !strings.Contains(out, "held for approval") {
		t.Fatalf("push = %v %s", err, out)
	}
	a = waiting()
	r.must(t, "POST", "/changes/"+str(a, "change_id")+"/comments", map[string]any{"path": "main.go", "side": "new", "line": 3, "body": "this line panics", "head_sha": second})
	r.must(t, "POST", "/approvals/"+str(a, "id")+"/decision", map[string]any{"decision": "reject", "comment": "please do not"})
	eventually(t, "the session to hear why", func() bool { return heard(session, "please do not") == 1 && heard(session, "this line panics") == 1 })
	time.Sleep(time.Second)
	if n, m := heard(session, "please do not"), heard(session, "is approved and pushed"); n != 1 || m != 1 || f.Has("example-owner/app-a", second) || f.Git("example-owner/app-a", "rev-parse", "refs/heads/fix") != first {
		t.Fatalf("after the reject: heard %d and %d times, forge %s", n, m, f.Git("example-owner/app-a", "for-each-ref"))
	}
	for _, token := range []string{f.Read, f.Write} {
		if strings.Contains(w.log.String(), token) {
			t.Error("a token of the forge is in the log")
		}
	}

	stopGate()
	if code, _ := r.call("GET", "/changes/"+id+"/file?path=main.go", nil); code != http.StatusServiceUnavailable {
		t.Errorf("the content without the gate = %d", code)
	}
	if n := len(list(r.must(t, "GET", "/changes", nil), "items")); n != 2 {
		t.Errorf("%d changes without the gate", n)
	}
}
