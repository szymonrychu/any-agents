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
	t0 := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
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

func outside(t *testing.T, w *world, r *replica, text string) string {
	t.Helper()
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	started, err := r.Kagent.StartTurn(t.Context(), chat, "m-"+text, text, "outside")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the adoption", func() bool {
		var n int
		return r.Pool.QueryRow(t.Context(), "SELECT count(*) FROM sessions WHERE id = $1 AND origin = 'unknown'", started.SessionID).Scan(&n) == nil && n == 1
	})
	return started.SessionID
}

func stored(t *testing.T, r *replica, id string) []string {
	t.Helper()
	rows, err := r.Pool.Query(t.Context(), "SELECT coalesce(text, '') FROM session_items WHERE session_id = $1 ORDER BY seq", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestASessionStartedOutsideHasItsTranscriptFetchedOnRead(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	r := w.start(t, oidcEnv(p))
	person := bearer(p.Sign(p.Claims("ada", "api", "web")))
	id := outside(t, w, r, "hello from outside")
	var before time.Time
	if err := r.Pool.QueryRow(t.Context(), "SELECT last_activity_at FROM sessions WHERE id = $1", id).Scan(&before); err != nil {
		t.Fatal(err)
	}
	code, body := r.get(t, person, httpapi.Prefix+"/sessions/"+id+"/items")
	if code != 200 || !strings.Contains(body, "hello from outside") {
		t.Fatalf("items = %d %s", code, body)
	}
	var after time.Time
	if err := r.Pool.QueryRow(t.Context(), "SELECT last_activity_at FROM sessions WHERE id = $1", id).Scan(&after); err != nil || !after.Equal(before) {
		t.Fatalf("reading moved the last activity from %v to %v (%v)", before, after, err)
	}
	if _, err := r.Pool.Exec(t.Context(), "DELETE FROM session_items WHERE session_id = $1", id); err != nil {
		t.Fatal(err)
	}
	if code, body := r.get(t, person, httpapi.Prefix+"/sessions/"+id+"/items"); code != 200 || strings.Contains(body, "hello from outside") {
		t.Fatalf("a purged transcript came back: %d %s", code, body)
	}
}

func TestAMessageIntoASessionStartedOutsideKeepsItsOlderTurnsInOrder(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	r := w.start(t, oidcEnv(p))
	person := bearer(p.Sign(p.Claims("ada", "api", "web")))
	id := outside(t, w, r, "the first words")
	if code, body := r.post(t, person, httpapi.Prefix+"/sessions/"+id+"/messages", `{"text":"the second words"}`); code != 200 {
		t.Fatalf("send = %d %s", code, body)
	}
	eventually(t, "the new turn stored", func() bool { return strings.Contains(strings.Join(stored(t, r, id), "|"), "the second words") })
	got := strings.Join(stored(t, r, id), "|")
	if a, b := strings.Index(got, "the first words"), strings.Index(got, "the second words"); a < 0 || a > b {
		t.Fatalf("stored in this order: %s", got)
	}
}

func TestReadingWhileKagentIsAwayGivesWhatIsStoredAndFetchesLater(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	r := w.start(t, oidcEnv(p))
	person := bearer(p.Sign(p.Claims("ada", "api", "web")))
	id := outside(t, w, r, "said before the outage")
	w.fake.SetDown(true)
	if code, body := r.get(t, person, httpapi.Prefix+"/sessions/"+id+"/items"); code != 200 || strings.Contains(body, "said before") {
		t.Fatalf("items while kagent is away = %d %s", code, body)
	}
	w.fake.SetDown(false)
	eventually(t, "the history", func() bool {
		_, body := r.get(t, person, httpapi.Prefix+"/sessions/"+id+"/items")
		return strings.Contains(body, "said before the outage")
	})
}

func TestAChatThatGoesOnElsewhereShowsAsChangedAndItsNewTurnArrivesInOrder(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	r := w.start(t, oidcEnv(p))
	person := bearer(p.Sign(p.Claims("ada", "api", "web")))
	id := outside(t, w, r, "the first words")
	if code, body := r.get(t, person, httpapi.Prefix+"/sessions/"+id+"/items"); code != 200 || !strings.Contains(body, "the first words") {
		t.Fatalf("items = %d %s", code, body)
	}
	var seen time.Time
	if err := r.Pool.QueryRow(t.Context(), "SELECT last_activity_at FROM sessions WHERE id = $1", id).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Kagent.ContinueTurn(t.Context(), id, "m-later", "the later words"); err != nil {
		t.Fatal(err)
	}
	q := url.Values{"agent": {"agents/chat"}, "oldest": {"true"}, "after": {seen.Format(time.RFC3339Nano)}}
	eventually(t, "the session as changed", func() bool {
		_, body := r.get(t, person, httpapi.Prefix+"/sessions?"+q.Encode())
		return strings.Contains(body, id)
	})
	eventually(t, "the new turn", func() bool {
		_, body := r.get(t, person, httpapi.Prefix+"/sessions/"+id+"/items")
		return strings.Contains(body, "the later words")
	})
	got := strings.Join(stored(t, r, id), "|")
	if a, b := strings.Index(got, "the first words"), strings.Index(got, "the later words"); a < 0 || a > b {
		t.Fatalf("stored in this order: %s", got)
	}
}
