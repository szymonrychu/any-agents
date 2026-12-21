package app_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

func (r *replica) send(t *testing.T, token bearer, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, r.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Transport: token}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (r *replica) post(t *testing.T, token bearer, path, body string) (int, string) {
	t.Helper()
	return r.send(t, token, "POST", path, body)
}

func TestAgentsStartAgentsOnlyWhereTheSettingSaysAndNeverAsSomebodyElse(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	agentToken := func(session string) bearer {
		tok := signintest.ActorJWT("actor/agents/a-"+session, map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix()})
		w.fake.AddActorToken(tok, "agents", "chat", "uid", session)
		return bearer(tok)
	}
	run := `{"agent":{"namespace":"agents","name":"chat"},"prompt":"hello","parent_session_id":"somebody-else"}`
	closed := w.start(t, oidcEnv(p))
	if code, body := closed.post(t, agentToken("s1"), httpapi.Prefix+"/runs", run); code != http.StatusForbidden || !strings.Contains(body, brand.EnvPrefix+"AGENT_STARTS") {
		t.Fatalf("by default an agent starts = %d %s", code, body)
	}
	cs, err := closed.connect(agentToken("s1"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	if text := callTool(t, cs, "run_create", map[string]any{"agent": map[string]any{"namespace": "agents", "name": "chat"}, "prompt": "hello"}); !strings.Contains(text, "AGENT_STARTS") {
		t.Fatalf("over MCP: %s", text)
	}

	open := w.start(t, append(oidcEnv(p), brand.EnvPrefix+`AGENT_STARTS={"agents/chat":["agents/chat"]}`))
	if code, body := open.post(t, agentToken("s1"), httpapi.Prefix+"/runs", run); code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("a listed agent starts = %d %s", code, body)
	}
	var creator, parent string
	if err := open.Pool.QueryRow(t.Context(), "SELECT created_by, parent_session_id FROM runs ORDER BY id DESC LIMIT 1").Scan(&creator, &parent); err != nil {
		t.Fatal(err)
	}
	if creator != "session:s1" || parent != "s1" {
		t.Fatalf("the run is by %q under %q, not by its own session", creator, parent)
	}
	elsewhere := `{"agent":{"namespace":"agents","name":"other"},"prompt":"hello"}`
	for who, tok := range map[string]bearer{"an agent": agentToken("s1"), "a person": bearer(p.Sign(p.Claims("ada", "api", "web")))} {
		if code, _ := open.post(t, tok, httpapi.Prefix+"/runs", elsewhere); code < 400 {
			t.Errorf("%s started an agent that is not in the agents map = %d", who, code)
		}
	}

	for i, parent := range []string{"d1", "d2", "d3", ""} {
		id := "d" + string(rune('0'+i))
		if _, err := open.Pool.Exec(t.Context(), `INSERT INTO runs (agent, source, state, session_id, parent_session_id, max_attempts, created_at, queued_at, updated_at)
			VALUES ('agents/chat', 'session', 'running', $1, $2, 1, now(), now(), now())`, id, parent); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := open.post(t, agentToken("d0"), httpapi.Prefix+"/runs", run); code != http.StatusForbidden || !strings.Contains(body, brand.EnvPrefix+"AGENT_STARTS_DEPTH") {
		t.Fatalf("an agent at the end of a chain of three = %d %s", code, body)
	}
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error()
	}
	return textOf(res)
}

func TestAgentRunCreateNamesTheRoomAndTheChildIsToldAtDispatch(t *testing.T) {
	p := signintest.NewProvider(t)
	messages := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","token_type":"Bearer","expires_in":3600}`))
		}
	}))
	t.Cleanup(messages.Close)
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("ok"); tn.Finish() })
	r := w.start(t, append(oidcEnv(p), brand.EnvPrefix+`AGENT_STARTS={"agents/chat":["agents/chat"]}`,
		brand.EnvPrefix+"UPSTREAMS_MESSAGES="+messages.URL, brand.EnvPrefix+"MESSAGE_ROOMS_CLIENT_ID=rooms", brand.EnvPrefix+"MESSAGE_ROOMS_CLIENT_SECRET=s",
		brand.EnvPrefix+"MESSAGE_ROOMS_TOKEN_URL="+messages.URL+"/token"))
	tok := signintest.ActorJWT("actor/agents/a-s1", map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix()})
	w.fake.AddActorToken(tok, "agents", "chat", "uid", "s1")
	body := `{"agent":{"namespace":"agents","name":"chat"},"prompt":"hello","idempotency_key":"k1"}`
	var rooms [2]string
	for i := range rooms {
		code, out := r.post(t, bearer(tok), httpapi.Prefix+"/runs", body)
		if code >= 300 {
			t.Fatalf("run_create %d = %d %s", i, code, out)
		}
		var run struct {
			Room string `json:"room"`
		}
		if err := json.Unmarshal([]byte(out), &run); err != nil {
			t.Fatal(err)
		}
		rooms[i] = run.Room
	}
	if rooms[0] != "spawn-s1-1" || rooms[1] != rooms[0] {
		t.Fatalf("rooms %v", rooms)
	}
	eventually(t, "the child got its first message", func() bool {
		s := w.fake.Sessions()
		return len(s) > 0 && len(w.fake.Turns(s[0].ID)) > 0
	})
	if text := w.fake.Turns(w.fake.Sessions()[0].ID)[0].Text; !strings.HasPrefix(text, "hello") || !strings.HasSuffix(text, "any-agents reports your finish.") || !strings.Contains(text, "spawn-s1-1") {
		t.Fatalf("first message %q", text)
	}
	var prompt string
	if err := r.Pool.QueryRow(t.Context(), "SELECT prompt FROM runs ORDER BY id LIMIT 1").Scan(&prompt); err != nil || prompt != "hello" {
		t.Fatalf("stored prompt %q %v", prompt, err)
	}
}
