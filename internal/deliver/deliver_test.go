package deliver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/deliver"
	"github.com/szymonrychu/any-agents/internal/ops"
)

type reviewer map[string]string

func (r reviewer) Review(_ context.Context, token string) (string, error) {
	if u, ok := r[token]; ok {
		return u, nil
	}
	return "", ops.Unauthenticated("unknown token")
}

type sessions struct {
	sent  []contract.SessionSendIn
	actor ops.Actor
}

func (s *sessions) SessionSend(ctx context.Context, in contract.SessionSendIn) (contract.SessionSendOut, error) {
	s.actor, _ = ops.ActorFrom(ctx)
	s.sent = append(s.sent, in)
	return contract.SessionSendOut{Disposition: contract.QueuedSend, RunID: "7"}, nil
}

type scopes map[string][2]string

func (s scopes) SessionScope(_ context.Context, id string) (string, string, error) {
	if v, ok := s[id]; ok {
		return v[0], v[1], nil
	}
	return "", "", ops.NotFound("session not found")
}

type waker struct {
	in  []contract.SpecWakeIn
	out contract.SpecWakeOut
}

func (w *waker) SpecWake(_ context.Context, in contract.SpecWakeIn) (contract.SpecWakeOut, error) {
	w.in = append(w.in, in)
	return w.out, nil
}

func serve(t *testing.T) (*httptest.Server, *sessions) {
	t.Helper()
	srv, s, _ := serveWake(t)
	return srv, s
}

func serveWake(t *testing.T) (*httptest.Server, *sessions, *waker) {
	t.Helper()
	s := &sessions{}
	w := &waker{out: contract.SpecWakeOut{Disposition: contract.WakeSpawned, RunID: "9", SessionID: "s2"}}
	h := deliver.Handler(deliver.Options{Sessions: s, Scopes: scopes{"s1": {"ns/a", "a"}}, ServiceAccounts: []string{"rag/any-messages"},
		Waker: w, WakeServiceAccounts: []string{"rag/any-sdd"},
		Reviewer: reviewer{"messages": "system:serviceaccount:rag:any-messages", "other": "system:serviceaccount:rag:any-rag", "sdd": "system:serviceaccount:rag:any-sdd"}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, s, w
}

func call(t *testing.T, srv *httptest.Server, method, path, token string) *http.Response {
	t.Helper()
	return callBody(t, srv, method, path, token, `{"tenant":"a","text":"<channel/>","idempotency_key":"wake:default:9:s1"}`)
}

func callBody(t *testing.T, srv *httptest.Server, method, path, token, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestTheMessagesServiceSendsToASession(t *testing.T) {
	srv, s := serve(t)
	res := call(t, srv, http.MethodPost, "/sessions/s1/messages", "messages")
	var out contract.SessionSendOut
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != http.StatusOK || out.Disposition != contract.QueuedSend {
		t.Fatalf("status %d, out %+v", res.StatusCode, out)
	}
	if len(s.sent) != 1 || s.sent[0] != (contract.SessionSendIn{ID: "s1", Text: "<channel/>", IdempotencyKey: "wake:default:9:s1"}) {
		t.Fatalf("sent %+v", s.sent)
	}
	if s.actor.Kind != ops.ActorSystem {
		t.Fatalf("sent as %+v", s.actor)
	}
}

func TestAnotherServiceAccountIsRefused(t *testing.T) {
	srv, s := serve(t)
	if res := call(t, srv, http.MethodPost, "/sessions/s1/messages", "other"); res.StatusCode != http.StatusForbidden || len(s.sent) != 0 {
		t.Fatalf("status %d, sent %+v", res.StatusCode, s.sent)
	}
}

func TestADeliveryForAnotherTenantIsRefused(t *testing.T) {
	srv, s := serve(t)
	res := callBody(t, srv, http.MethodPost, "/sessions/s1/messages", "messages", `{"tenant":"b","text":"x","idempotency_key":"k"}`)
	if res.StatusCode != http.StatusForbidden || len(s.sent) != 0 {
		t.Fatalf("status %d, sent %+v", res.StatusCode, s.sent)
	}
}

func TestADeliveryWithoutTenantIsRefused(t *testing.T) {
	srv, s := serve(t)
	res := callBody(t, srv, http.MethodPost, "/sessions/s1/messages", "messages", `{"text":"x","idempotency_key":"k"}`)
	if res.StatusCode != http.StatusBadRequest || len(s.sent) != 0 {
		t.Fatalf("status %d, sent %+v", res.StatusCode, s.sent)
	}
}

func TestTheScopeOfASessionIsItsAgentAndProject(t *testing.T) {
	srv, _ := serve(t)
	res := call(t, srv, http.MethodGet, "/sessions/s1/scope", "messages")
	var out map[string]string
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != http.StatusOK || out["agent"] != "ns/a" || out["project_id"] != "a" {
		t.Fatalf("status %d, out %+v", res.StatusCode, out)
	}
	if res := call(t, srv, http.MethodGet, "/sessions/s1/scope", "other"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("another account: status %d", res.StatusCode)
	}
}

func TestEveryOtherRouteIsNotFound(t *testing.T) {
	srv, s := serve(t)
	for _, r := range [][2]string{{http.MethodGet, "/sessions/s1/messages"}, {http.MethodPost, "/sessions/s1/interrupt"},
		{http.MethodPost, "/sessions/s1/messages/x"}, {http.MethodPost, "/forge/check"}, {http.MethodDelete, "/sessions/s1"}} {
		if res := call(t, srv, r[0], r[1], "messages"); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: status %d", r[0], r[1], res.StatusCode)
		}
	}
	if len(s.sent) != 0 {
		t.Fatalf("sent %+v", s.sent)
	}
}

const wakeBody = `{"tenant":"t","agent":"kagent/a","session":"s1","group":"sdd:t/S-1/kagent/a","text":"<update/>","idempotency_key":"sdd:t:4:1-3"}`

func TestOnlyWakeAccountsMayWake(t *testing.T) {
	srv, s, w := serveWake(t)
	if res := callBody(t, srv, http.MethodPost, "/wake", "messages", wakeBody); res.StatusCode != http.StatusForbidden {
		t.Fatalf("messages on /wake: status %d", res.StatusCode)
	}
	if res := callBody(t, srv, http.MethodPost, "/sessions/s1/messages", "sdd", `{"tenant":"a","text":"x","idempotency_key":"k"}`); res.StatusCode != http.StatusForbidden {
		t.Fatalf("sdd on send: status %d", res.StatusCode)
	}
	if len(w.in) != 0 || len(s.sent) != 0 {
		t.Fatalf("woken %+v, sent %+v", w.in, s.sent)
	}
	if res := callBody(t, srv, http.MethodPost, "/wake", "sdd", wakeBody); res.StatusCode != http.StatusOK {
		t.Fatalf("sdd on /wake: status %d", res.StatusCode)
	}
	want := contract.SpecWakeIn{Tenant: "t", Agent: "kagent/a", Session: "s1", Group: "sdd:t/S-1/kagent/a", Text: "<update/>", IdempotencyKey: "sdd:t:4:1-3"}
	if len(w.in) != 1 || w.in[0] != want {
		t.Fatalf("woken %+v", w.in)
	}
}

func TestWakeAnswersTheDisposition(t *testing.T) {
	srv, _, _ := serveWake(t)
	res := callBody(t, srv, http.MethodPost, "/wake", "sdd", wakeBody)
	var out contract.SpecWakeOut
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != http.StatusOK || out != (contract.SpecWakeOut{Disposition: contract.WakeSpawned, RunID: "9", SessionID: "s2"}) {
		t.Fatalf("status %d, out %+v", res.StatusCode, out)
	}
}
