package app_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

func (r *replica) get(t *testing.T, token bearer, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", r.base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: token}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestAnAgentReadsOnlyItsOwnSessionAndWhatItStarted(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	r := w.start(t, append(oidcEnv(p), brand.EnvPrefix+`AGENT_STARTS={"agents/chat":["*"]}`))
	person := bearer(p.Sign(p.Claims("ada", "api", "web")))
	agentOf := func(session string) bearer {
		tok := signintest.ActorJWT("actor/agents/a-"+session, map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix()})
		w.fake.AddActorToken(tok, "agents", "chat", "uid", session)
		return bearer(tok)
	}
	count := 0
	start := func(by bearer) string {
		t.Helper()
		if code, body := r.post(t, by, httpapi.Prefix+"/runs", `{"agent":{"namespace":"agents","name":"chat"},"prompt":"go"}`); code != 200 {
			t.Fatalf("run_create = %d %s", code, body)
		}
		count++
		var id string
		eventually(t, "the session", func() bool {
			var n int
			_ = r.Pool.QueryRow(t.Context(), "SELECT count(*), coalesce((array_agg(id ORDER BY created_at DESC))[1], '') FROM sessions").Scan(&n, &id)
			return n == count
		})
		return id
	}
	own := start(person)
	child := start(agentOf(own))
	grandchild := start(agentOf(child))
	stranger := start(person)
	agent := agentOf(own)
	want := []string{own, child, grandchild}
	slices.Sort(want)
	wantIDs := strings.Join(want, ",")

	ids := func(path, key string) string {
		code, body := r.get(t, agent, httpapi.Prefix+path)
		if code != 200 {
			t.Fatalf("%s = %d %s", path, code, body)
		}
		var out struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range out.Items {
			got = append(got, it[key].(string))
		}
		slices.Sort(got)
		return strings.Join(got, ",")
	}
	if got := ids("/sessions", "id"); got != wantIDs {
		t.Fatalf("sessions = %q, want %q", got, wantIDs)
	}
	if got := ids("/runs", "session_id"); got != wantIDs {
		t.Fatalf("runs = %q, want %q", got, wantIDs)
	}
	for _, path := range []string{"/sessions/" + grandchild, "/sessions/" + child + "/items", "/runs/3"} {
		if code, body := r.get(t, agent, httpapi.Prefix+path); code != 200 {
			t.Errorf("%s = %d %s", path, code, body)
		}
	}
	for _, path := range []string{"/sessions/" + stranger, "/sessions/" + stranger + "/items", "/runs/4"} {
		if code, body := r.get(t, agent, httpapi.Prefix+path); code != http.StatusNotFound {
			t.Errorf("%s = %d %s, want 404", path, code, body)
		}
	}
	if code, _ := r.get(t, agent, httpapi.Prefix+"/session-tree"); code != http.StatusForbidden {
		t.Errorf("an agent opens the session tree = %d", code)
	}
}
