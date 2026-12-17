package app_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

func TestAgentReadsWidensReadingAndNothingElse(t *testing.T) {
	p := signintest.NewProvider(t)
	w := newWorld(t, 4)
	r := w.start(t, append(oidcEnv(p), brand.EnvPrefix+`AGENT_READS={"agents/chat":["agents/researcher"]}`))
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	t0 := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	sess := map[string]string{}
	for i, s := range []struct{ id, ns, agent string }{{"own", "agents", "chat"}, {"res1", "agents", "researcher"}, {"res2", "agents", "researcher"}, {"oth", "agents", "other"}} {
		ref := kagent.AgentRef{Namespace: s.ns, Name: s.agent}
		w.fake.AddAgent(ref, "x", true)
		st, err := r.Kagent.StartTurn(t.Context(), ref, "m-"+s.id, "hi", s.id)
		if err != nil {
			t.Fatal(err)
		}
		sess[s.id] = st.SessionID
		eventually(t, "the adoption", func() bool {
			_, err := r.Pool.Exec(t.Context(), "UPDATE sessions SET last_activity_at = $2 WHERE id = $1", st.SessionID, t0.Add(time.Duration(i)*time.Minute))
			var n int
			return err == nil && r.Pool.QueryRow(t.Context(), "SELECT count(*) FROM sessions WHERE id = $1 AND last_activity_at = $2", st.SessionID, t0.Add(time.Duration(i)*time.Minute)).Scan(&n) == nil && n == 1
		})
	}
	tok := signintest.ActorJWT("actor/agents/a-own", map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix()})
	w.fake.AddActorToken(tok, "agents", "chat", "uid", sess["own"])
	agent := bearer(tok)

	ids := func(query url.Values) string {
		code, body := r.get(t, agent, httpapi.Prefix+"/sessions?"+query.Encode())
		if code != 200 {
			t.Fatalf("sessions %v = %d %s", query, code, body)
		}
		var out struct {
			Items []struct{ ID string } `json:"items"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range out.Items {
			got = append(got, it.ID)
		}
		for i := range got {
			for name, id := range sess {
				if got[i] == id {
					got[i] = name
				}
			}
		}
		return strings.Join(got, ",")
	}
	if got := ids(url.Values{"agent": {"agents/researcher"}, "oldest": {"true"}}); got != "res1,res2" {
		t.Fatalf("the researcher, oldest first = %q (all %q)", got, ids(url.Values{}))
	}
	if got := ids(url.Values{"agent": {"agents/researcher"}, "oldest": {"true"}, "after": {t0.Add(time.Minute).Format(time.RFC3339)}}); got != "res2" {
		t.Fatalf("the researcher after the first = %q", got)
	}
	if got := ids(url.Values{"oldest": {"true"}}); got != "own,res1,res2" {
		t.Fatalf("all it may read = %q", got)
	}
	if code, body := r.get(t, agent, httpapi.Prefix+"/sessions/"+sess["res1"]+"/items"); code != 200 {
		t.Fatalf("items of a widened session = %d %s", code, body)
	}
	if code, _ := r.get(t, agent, httpapi.Prefix+"/sessions/"+sess["oth"]+"/items"); code != http.StatusNotFound {
		t.Fatalf("items of a session out of reach = %d", code)
	}
	for _, c := range [][2]string{{"POST", "/sessions/res1/messages"}, {"POST", "/sessions/res1/interrupt"}, {"POST", "/sessions/res1/archive"},
		{"POST", "/sessions/res1/recover"}, {"PATCH", "/sessions/res1"}, {"DELETE", "/sessions/res1"}, {"POST", "/approvals/1/decision"}} {
		if code, body := r.send(t, agent, c[0], httpapi.Prefix+strings.ReplaceAll(c[1], "res1", sess["res1"]), `{"text":"x","name":"x","archived":true,"decision":"approve"}`); code != http.StatusForbidden {
			t.Errorf("%s %s = %d %s, want 403", c[0], c[1], code, body)
		}
	}
}

func TestASessionStartedOutsideHasItsTranscriptFetchedOnRead(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	r := w.start(t, oidcEnv(p))
	person := bearer(p.Sign(p.Claims("ada", "api", "web")))
	started, err := r.Kagent.StartTurn(t.Context(), chat, "m1", "hello from outside", "outside")
	if err != nil {
		t.Fatal(err)
	}
	var before time.Time
	eventually(t, "the adoption", func() bool {
		return r.Pool.QueryRow(t.Context(), "SELECT last_activity_at FROM sessions WHERE id = $1 AND origin = 'unknown'", started.SessionID).Scan(&before) == nil
	})
	code, body := r.get(t, person, httpapi.Prefix+"/sessions/"+started.SessionID+"/items")
	if code != 200 || !strings.Contains(body, "hello from outside") {
		t.Fatalf("items = %d %s", code, body)
	}
	var after time.Time
	if err := r.Pool.QueryRow(t.Context(), "SELECT last_activity_at FROM sessions WHERE id = $1", started.SessionID).Scan(&after); err != nil || !after.Equal(before) {
		t.Fatalf("reading moved the last activity from %v to %v (%v)", before, after, err)
	}
}
