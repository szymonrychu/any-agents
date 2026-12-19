package app_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

type connector struct {
	mu      sync.Mutex
	refuse  bool
	alerts  []string
	auth    []string
	started []string
	url     string
	token   string
}

func newConnector(t *testing.T) *connector {
	c := &connector{token: filepath.Join(t.TempDir(), "token")}
	c.rotate(t, "first")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.auth = append(c.auth, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/alerts") {
			c.started = append(c.started, r.Header.Get("X-Actor-Started-By"))
			_, _ = w.Write([]byte(`{"items":[]}`))
			return
		}
		if c.refuse {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"code":"owner_room_unset"}`))
			return
		}
		var in struct{ Text, Link string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		c.alerts = append(c.alerts, in.Text+" "+in.Link)
		_, _ = w.Write([]byte(`{"state":"Sent"}`))
	}))
	t.Cleanup(srv.Close)
	c.url = srv.URL
	return c
}

func (c *connector) rotate(t *testing.T, token string) {
	t.Helper()
	if err := os.WriteFile(c.token, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (c *connector) env() []string {
	return []string{brand.EnvPrefix + "MATRIX_URL=" + c.url, brand.EnvPrefix + "MATRIX_TOKEN_FILE=" + c.token, brand.EnvPrefix + "PUBLIC_URL=https://agents.example.com"}
}

func (c *connector) read(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

func TestTheOwnerIsToldOnceOfWhatNobodyHasSeen(t *testing.T) {
	c := newConnector(t)
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Fail("boom hunter2") })
	r := w.start(t, c.env())
	failed := func() map[string]any { return r.waitRun(t, createRun(t, r, "fail"), "failed") }

	failed()
	r.must(t, "POST", "/me/visit", map[string]any{"at": time.Now().Add(time.Hour).Format(time.RFC3339)})
	r.Clock.Advance(time.Second)
	run := failed()
	r.Clock.Advance(2 * time.Minute)
	var sent []string
	eventually(t, "the alert", func() bool { c.read(func() { sent = append([]string(nil), c.alerts...) }); return len(sent) > 0 })
	if want := "A run failed after its last try. https://agents.example.com/runs/" + str(run, "id"); len(sent) != 1 || sent[0] != want {
		t.Fatalf("sent %q, want %q", sent, want)
	}

	c.rotate(t, "second")
	c.read(func() { c.refuse = true })
	r.Clock.Advance(time.Hour)
	failed()
	r.Clock.Advance(2 * time.Minute)
	eventually(t, "attention to say that alerts are blocked", func() bool {
		for _, a := range list(r.must(t, "GET", "/attention", nil), "items") {
			if str(a.(map[string]any), "kind") == "alerts_blocked" {
				return true
			}
		}
		return false
	})
	c.read(func() {
		if c.auth[0] != "Bearer first" || c.auth[len(c.auth)-1] != "Bearer second" {
			t.Errorf("tokens %v", c.auth)
		}
	})
}

func TestAnAlertLeadsToThePageOfWhatItIsAbout(t *testing.T) {
	c := newConnector(t)
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	r := w.start(t, c.env())
	for i, kind := range []string{"push", "question", "tool"} {
		r.Clock.Advance(time.Hour)
		var id string
		if _, err := r.Pool.Exec(t.Context(), "UPDATE approvals SET state = 'superseded'"); err != nil {
			t.Fatal(err)
		}
		if err := r.Pool.QueryRow(t.Context(), "INSERT INTO approvals (kind, state, session_id, created_at) VALUES ($1, 'pending', 's1', now()) RETURNING id::text", kind).Scan(&id); err != nil {
			t.Fatal(err)
		}
		var last string
		eventually(t, "the alert", func() bool {
			c.read(func() {
				if len(c.alerts) == i+1 {
					last = c.alerts[i]
				}
			})
			return last != ""
		})
		if !strings.HasSuffix(last, " https://agents.example.com/approvals/"+id) {
			t.Errorf("%s: %q", kind, last)
		}
	}
}

func TestMatrixLearnsWhichSessionsLedToTheOneThatAsks(t *testing.T) {
	c := newConnector(t)
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	r := w.start(t, append(append(c.env(), oidcEnv(p)...), brand.EnvPrefix+"MATRIX_AGENTS=agents/chat", brand.EnvPrefix+`AGENT_STARTS={"agents/chat":["*"]}`))
	r.allowAgentOps(t, "matrix_chat_list")
	person := bearer(p.Sign(p.Claims("ada", "api", "web")))
	agent := func(session string) bearer {
		tok := signintest.ActorJWT("actor/agents/a1", map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "jti": session})
		w.fake.AddActorToken(tok, "agents", "chat", "uid", session)
		return bearer(tok)
	}
	session := func(by bearer, before int) string {
		t.Helper()
		if code := r.as(t, by, "POST", httpapi.Prefix+"/runs", `{"agent":{"namespace":"agents","name":"chat"},"prompt":"go"}`); code != 200 {
			t.Fatalf("run_create = %d", code)
		}
		var id string
		eventually(t, "the session", func() bool {
			var n int
			_ = r.Pool.QueryRow(t.Context(), "SELECT count(*), coalesce((array_agg(id ORDER BY created_at DESC))[1], '') FROM sessions").Scan(&n, &id)
			return n == before+1
		})
		return id
	}
	first := session(person, 0)
	second := session(agent(first), 1)
	var action string
	if err := r.Pool.QueryRow(t.Context(), "SELECT action FROM audit WHERE action = 'run_start' AND actor->>'subject' = $1", "session:"+first).Scan(&action); err != nil {
		t.Fatalf("the origin of the second run is not in the audit: %v", err)
	}
	for id, want := range map[string]int{first: 200, second: 200, "never-seen": 403} {
		if code := r.as(t, agent(id), "GET", httpapi.Prefix+"/matrix/chats", ""); code != want {
			t.Errorf("session %s = %d, want %d", id, code, want)
		}
	}
	c.read(func() {
		got := strings.Join(c.started, " ")
		if len(c.started) != 2 || !strings.Contains(got, "none") || !strings.Contains(got, first) {
			t.Errorf("started by %q", got)
		}
	})
}
