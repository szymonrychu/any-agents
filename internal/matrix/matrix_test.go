package matrix_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/szymonrychu/any-agents/internal/actorcred"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/matrix"
	"github.com/szymonrychu/any-agents/internal/ops"
)

const (
	saToken    = "sa-token-of-the-console"
	canary     = "canary-actor-token-7f3a9c"
	strangerNm = "Alice Example"
)

// connector is a fake of the connector's API that records what it was sent.
type connector struct {
	srv *httptest.Server

	mu     sync.Mutex
	reqs   []*http.Request
	bodies []string
	// reply decides the answer; the default is the chat list of the contract.
	reply func(w http.ResponseWriter, r *http.Request)
}

func newConnector(t *testing.T) *connector {
	c := &connector{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.reqs = append(c.reqs, r)
		c.bodies = append(c.bodies, string(b))
		reply := c.reply
		c.mu.Unlock()
		if reply != nil {
			reply(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/chats":
			_, _ = w.Write([]byte(chatList))
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/v1/chats/"):
			_, _ = w.Write([]byte(chatOne))
		case r.Method == "GET" && r.URL.Path == "/api/v1/requests":
			_, _ = w.Write([]byte(requestList))
		case r.Method == "GET":
			_, _ = w.Write([]byte(requestOne))
		case strings.HasSuffix(r.URL.Path, "/allow"):
			_, _ = w.Write([]byte(`{"result":"Allowed","item":` + chatOne + `}`))
		case strings.HasSuffix(r.URL.Path, "/block"):
			_, _ = w.Write([]byte(`{"result":"Blocked","item":` + chatOne + `}`))
		case strings.HasSuffix(r.URL.Path, "/approve"):
			_, _ = w.Write([]byte(`{"result":"Approved","item":` + requestOne + `}`))
		default:
			_, _ = w.Write([]byte(`{"result":"Rejected","item":` + requestOne + `}`))
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *connector) last() (*http.Request, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.reqs) == 0 {
		return nil, ""
	}
	return c.reqs[len(c.reqs)-1], c.bodies[len(c.bodies)-1]
}

func (c *connector) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reqs)
}

const chatOne = `{"roomID":"!abcdefg:example.com","objectName":"room-3f9a1c07be52","configured":false,"kind":"Direct","membership":"Invite","encrypted":false,
"messageRequest":true,"memberCount":2,"lastEventAt":"2026-12-16T18:00:00Z","access":{"allowed":false,"reason":"NoRule","rule":null},"agentRef":null,
"needsYou":["Invite","MessageRequest","WaitingPeople"],"names":{"title":"` + strangerNm + `","inviteName":"Holiday plans","inviter":"@facebook_111:example.com",
"waiting":[{"userID":"@facebook_111:example.com","name":"` + strangerNm + `","messages":2,"lastAt":"2026-12-16T18:00:00Z"}]},
"pageURL":"https://kagent.example.com/matrix/rooms/%21abcdefg:example.com","seen":"5d0c1f0e7a9b4c2d8e6f1a3b"}`

const chatList = `{"items":[` + chatOne + `],"nextCursor":"c2"}`

const requestOne = `{"id":12,"action":"Open","state":"Candidates","reason":null,"agentRef":{"namespace":"kagent","name":"chat"},"roomID":null,
"createdAt":"2026-12-16T18:00:00Z","decidedAt":null,"decidedBy":null,"names":{"target":"` + strangerNm + `","targetKind":"Name","chatTitle":null,
"candidates":[{"pick":"111","name":"` + strangerNm + `","userID":null,"facebookID":"111"}]},"seen":"a1b2c3d4e5f60718293a4b5c"}`

const requestList = `{"items":[` + requestOne + `],"nextCursor":null}`

type origins struct {
	by  map[string][]string
	err error
}

func (o origins) StartedBy(_ context.Context, session string) ([]string, error) {
	if o.err != nil {
		return nil, o.err
	}
	v, ok := o.by[session]
	if !ok {
		return nil, matrix.ErrOriginUnknown
	}
	return v, nil
}

type fixture struct {
	c    *connector
	m    *matrix.Client
	logs *bytes.Buffer
}

func newFixture(t *testing.T, mod func(*matrix.Options)) *fixture {
	t.Helper()
	c := newConnector(t)
	logs := &bytes.Buffer{}
	o := matrix.Options{BaseURL: c.srv.URL + "/api/v1", Token: func(context.Context) (string, error) { return saToken, nil },
		Origins: origins{by: map[string][]string{"s1": {"s0", "s-1"}, "root": {}}}, Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	if mod != nil {
		mod(&o)
	}
	m, err := matrix.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{c: c, m: m, logs: logs}
}

func person(token string) context.Context {
	return ops.WithActor(context.Background(), ops.Actor{Subject: "u1", Name: "Olga", Kind: ops.ActorPerson, Via: ops.ViaWeb,
		Roles: []ops.Role{ops.RoleAdmin}, Credential: actorcred.New(token)})
}

func helper(token string) context.Context {
	return ops.WithActor(context.Background(), ops.Actor{Subject: "u1", Kind: ops.ActorHelper, Via: ops.ViaMCP, Client: "claude",
		Roles: []ops.Role{ops.RoleAdmin}, Credential: actorcred.New(token)})
}

func agent(session, ref, token string) context.Context {
	return ops.WithActor(context.Background(), ops.Actor{Subject: "session:" + session, Name: ref, Kind: ops.ActorAgent, Via: ops.ViaMCP,
		Credential: actorcred.New(token)})
}

func TestAPersonAndAHelperPassTheirOwnTokenAndNothingElseAboutThemselves(t *testing.T) {
	for name, ctx := range map[string]context.Context{"person": person(canary), "helper": helper(canary)} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			out, err := f.m.MatrixChatList(ctx, contract.MatrixChatListIn{State: contract.MatrixChatsAll, Page: ops.Page{Limit: 20, Cursor: "c1"}})
			if err != nil {
				t.Fatal(err)
			}
			r, _ := f.c.last()
			if r.Header.Get("Authorization") != "Bearer "+saToken || r.Header.Get("X-Actor-Token") != canary {
				t.Fatalf("headers = %v", r.Header)
			}
			if r.Header.Get("X-Actor-Started-By") != "" {
				t.Fatal("only a session has a started-by list")
			}
			for h := range r.Header {
				if strings.HasPrefix(strings.ToLower(h), "x-actor-") && h != "X-Actor-Token" && h != "X-Actor-Started-By" {
					t.Errorf("the connector ignores %s, do not send it", h)
				}
			}
			if r.URL.Path != "/api/v1/chats" || r.URL.Query().Get("state") != "all" || r.URL.Query().Get("limit") != "20" || r.URL.Query().Get("cursor") != "c1" {
				t.Fatalf("url = %s", r.URL)
			}
			if len(out.Items) != 1 || out.NextCursor != "c2" {
				t.Fatalf("out = %+v", out)
			}
			ch := out.Items[0]
			if ch.RoomID != "!abcdefg:example.com" || ch.NeedsYou[0] != "Invite" || ch.Names.Title != strangerNm || ch.Names.Waiting[0].Messages != 2 ||
				ch.Names.Notice != contract.MatrixNotice || ch.Seen != "5d0c1f0e7a9b4c2d8e6f1a3b" || ch.Access.Reason != "NoRule" || ch.LastEventAt == nil {
				t.Fatalf("chat = %+v", ch)
			}
		})
	}
}

func TestEveryOperationTalksToItsRouteWithItsBody(t *testing.T) {
	f := newFixture(t, nil)
	ctx := person(canary)
	type call struct {
		do       func() (any, error)
		method   string
		escaped  string
		bodyHas  []string
		bodyNone bool
	}
	room := "!abcdefg:example.com"
	calls := map[string]call{
		"chat get": {func() (any, error) { return f.m.MatrixChatGet(ctx, contract.MatrixChatIn{RoomID: room}) }, "GET", "/api/v1/chats/%21abcdefg:example.com", nil, true},
		"allow": {func() (any, error) {
			return f.m.MatrixChatAllow(ctx, contract.MatrixChatAllowIn{RoomID: room, Seen: "s", AgentRef: &contract.AgentRef{Namespace: "kagent", Name: "chat"}, Trigger: contract.MatrixTriggerMention})
		}, "POST", "/api/v1/chats/%21abcdefg:example.com/allow", []string{`"seen":"s"`, `"agentRef":{"namespace":"kagent","name":"chat"}`, `"trigger":"Mention"`}, false},
		"allow bare": {func() (any, error) {
			return f.m.MatrixChatAllow(ctx, contract.MatrixChatAllowIn{RoomID: room, Seen: "s"})
		}, "POST", "/api/v1/chats/%21abcdefg:example.com/allow", []string{`"seen":"s"`}, false},
		"block":    {func() (any, error) { return f.m.MatrixChatBlock(ctx, contract.MatrixChatBlockIn{RoomID: room}) }, "POST", "/api/v1/chats/%21abcdefg:example.com/block", nil, false},
		"req list": {func() (any, error) { return f.m.MatrixRequestList(ctx, contract.MatrixRequestListIn{}) }, "GET", "/api/v1/requests", nil, true},
		"req get":  {func() (any, error) { return f.m.MatrixRequestGet(ctx, contract.MatrixRequestIn{ID: 12}) }, "GET", "/api/v1/requests/12", nil, true},
		"approve": {func() (any, error) {
			return f.m.MatrixRequestApprove(ctx, contract.MatrixRequestApproveIn{ID: 12, Seen: "s", Pick: "111"})
		}, "POST", "/api/v1/requests/12/approve", []string{`"seen":"s"`, `"pick":"111"`}, false},
		"reject": {func() (any, error) {
			return f.m.MatrixRequestReject(ctx, contract.MatrixRequestRejectIn{ID: 12, Seen: "s"})
		}, "POST", "/api/v1/requests/12/reject", []string{`"seen":"s"`}, false},
	}
	for name, c := range calls {
		t.Run(name, func(t *testing.T) {
			if _, err := c.do(); err != nil {
				t.Fatal(err)
			}
			r, body := f.c.last()
			if r.Method != c.method || r.URL.EscapedPath() != c.escaped {
				t.Fatalf("%s %s", r.Method, r.URL.EscapedPath())
			}
			for _, want := range c.bodyHas {
				if !strings.Contains(body, want) {
					t.Errorf("body %q lacks %s", body, want)
				}
			}
			if c.bodyNone && body != "" {
				t.Errorf("body = %q", body)
			}
			if c.method == "POST" && r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("content type = %q", r.Header.Get("Content-Type"))
			}
		})
	}
	// A request is mapped with its candidates, and its notice.
	req, _ := f.m.MatrixRequestGet(ctx, contract.MatrixRequestIn{ID: 12})
	if req.ID != 12 || req.Action != contract.MatrixOpen || req.State != contract.MatrixCandidates || req.AgentRef.Name != "chat" ||
		req.Names.Candidates[0].Pick != "111" || req.Names.Candidates[0].FacebookID != "111" || req.Names.Notice != contract.MatrixNotice {
		t.Fatalf("request = %+v", req)
	}
	res, _ := f.m.MatrixChatAllow(ctx, contract.MatrixChatAllowIn{RoomID: room, Seen: "s"})
	if res.Result != contract.MatrixAllowed || res.Item.Names.Notice == "" {
		t.Fatalf("allow = %+v", res)
	}
}

func TestAnAgentOnlyWorksWhenTheSettingsListIt(t *testing.T) {
	// The list starts empty: no agent may.
	f := newFixture(t, nil)
	_, err := f.m.MatrixChatList(agent("s1", "kagent/chat", canary), contract.MatrixChatListIn{})
	if code(err) != ops.CodeForbidden || f.c.calls() != 0 {
		t.Fatalf("empty list: %v, calls %d", err, f.c.calls())
	}
	f = newFixture(t, func(o *matrix.Options) { o.Agents = []string{"kagent/chat"} })
	if _, err := f.m.MatrixChatList(agent("s1", "kagent/other", canary), contract.MatrixChatListIn{}); code(err) != ops.CodeForbidden || f.c.calls() != 0 {
		t.Fatalf("unlisted agent: %v", err)
	}
	if _, err := f.m.MatrixChatList(agent("s1", "kagent/chat", canary), contract.MatrixChatListIn{}); err != nil {
		t.Fatal(err)
	}
	r, _ := f.c.last()
	if r.Header.Get("X-Actor-Token") != canary || r.Header.Get("X-Actor-Started-By") != "s0,s-1" {
		t.Fatalf("headers = %v", r.Header)
	}
}

func TestAnUnknownOriginIsRefusedNeverSentAsNone(t *testing.T) {
	f := newFixture(t, func(o *matrix.Options) { o.Agents = []string{"kagent/chat"} })
	_, err := f.m.MatrixChatList(agent("mystery", "kagent/chat", canary), contract.MatrixChatListIn{})
	if code(err) != ops.CodeForbidden || f.c.calls() != 0 {
		t.Fatalf("unknown origin: %v, calls %d", err, f.c.calls())
	}
	// A session we know to have no ancestor is sent as none, which the contract allows.
	if _, err := f.m.MatrixChatList(agent("root", "kagent/chat", canary), contract.MatrixChatListIn{}); err != nil {
		t.Fatal(err)
	}
	if r, _ := f.c.last(); r.Header.Get("X-Actor-Started-By") != "none" {
		t.Fatalf("root session: %q", r.Header.Get("X-Actor-Started-By"))
	}
	// Records that cannot be read are unavailable, and nothing is sent.
	f2 := newFixture(t, func(o *matrix.Options) {
		o.Agents = []string{"kagent/chat"}
		o.Origins = origins{err: errors.New("database down")}
	})
	_, err = f2.m.MatrixChatList(agent("s1", "kagent/chat", canary), contract.MatrixChatListIn{})
	if code(err) != ops.CodeUnavailable || f2.c.calls() != 0 || strings.Contains(err.Error(), "database down") {
		t.Fatalf("records down: %v", err)
	}
	// A session id with odd characters could not be put in a header.
	if _, err := f.m.MatrixChatList(agent("s1,evil", "kagent/chat", canary), contract.MatrixChatListIn{}); code(err) != ops.CodeForbidden {
		t.Fatalf("odd session: %v", err)
	}
	// No origins source at all: sessions are refused.
	f3 := newFixture(t, func(o *matrix.Options) { o.Agents = []string{"kagent/chat"}; o.Origins = nil })
	if _, err := f3.m.MatrixChatList(agent("s1", "kagent/chat", canary), contract.MatrixChatListIn{}); code(err) != ops.CodeForbidden || f3.c.calls() != 0 {
		t.Fatalf("no records: %v", err)
	}
}

func TestACallWithoutACredentialIsRefused(t *testing.T) {
	f := newFixture(t, func(o *matrix.Options) { o.Agents = []string{"kagent/chat"} })
	for name, ctx := range map[string]context.Context{
		"no actor":     context.Background(),
		"no token":     ops.WithActor(context.Background(), ops.Actor{Subject: "dev", Kind: ops.ActorPerson, Via: ops.ViaAPI, Roles: []ops.Role{ops.RoleAdmin}}),
		"system actor": ops.WithActor(context.Background(), ops.Actor{Subject: "system", Kind: ops.ActorSystem, Credential: actorcred.New(canary)}),
		"agent no tok": ops.WithActor(context.Background(), ops.Actor{Subject: "session:s1", Name: "kagent/chat", Kind: ops.ActorAgent}),
	} {
		if _, err := f.m.MatrixChatList(ctx, contract.MatrixChatListIn{}); err == nil || f.c.calls() != 0 {
			t.Errorf("%s: %v (calls %d)", name, err, f.c.calls())
		}
	}
}

func code(err error) ops.Code {
	e, _ := ops.FromError(err)
	return e.Code
}

func TestConnectorErrorsBecomeOurErrorsWithoutTheirWords(t *testing.T) {
	for _, c := range []struct {
		status int
		code   string
		want   ops.Code
	}{
		{400, "origin_required", ops.CodeForbidden}, {400, "bad_request", ops.CodeInvalid},
		{401, "unauthenticated", ops.CodeUnavailable}, {401, "actor_unproven", ops.CodeForbidden},
		{403, "caller_not_allowed", ops.CodeUnavailable}, {403, "actor_not_allowed", ops.CodeForbidden},
		{404, "chat_unknown", ops.CodeNotFound}, {404, "request_unknown", ops.CodeNotFound},
		{409, "changed", ops.CodeConflict}, {409, "already_decided", ops.CodeConflict}, {409, "managed_in_git", ops.CodeManagedByCode},
		{409, "chat_never", ops.CodeConflict}, {422, "no_agent", ops.CodeInvalid}, {422, "agent_missing", ops.CodeInvalid}, {422, "bad_pick", ops.CodeInvalid},
		{503, "cluster_unavailable", ops.CodeUnavailable}, {503, "kagent_unavailable", ops.CodeUnavailable},
		{429, "rate_limited", ops.CodeLimitReached}, {500, "", ops.CodeUnavailable}, {418, "teapot", ops.CodeInternal},
	} {
		t.Run(c.code, func(t *testing.T) {
			f := newFixture(t, nil)
			f.c.reply = func(w http.ResponseWriter, r *http.Request) {
				// A hostile or sloppy connector that echoes names and the actor's token everywhere.
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(`{"code":"` + c.code + `","message":"` + strangerNm + ` asked ` + r.Header.Get("X-Actor-Token") + `","detail":"` + strangerNm + `",
"item":` + chatOne + `}`))
			}
			_, err := f.m.MatrixChatGet(person(canary), contract.MatrixChatIn{RoomID: "!abcdefg:example.com"})
			e, cause := ops.FromError(err)
			if e.Code != c.want {
				t.Fatalf("code = %s (%v), want %s", e.Code, err, c.want)
			}
			if cause != nil {
				t.Fatalf("the error must be an *ops.Error already: %v", cause)
			}
			b, _ := json.Marshal(ops.Envelope(e))
			for _, bad := range []string{strangerNm, canary, "Holiday", "facebook_111"} {
				if strings.Contains(string(b)+err.Error()+f.logs.String(), bad) {
					t.Fatalf("%q leaked: %s | %s", bad, b, f.logs.String())
				}
			}
		})
	}
}

func TestACannotReachConnectorIsUnavailableAndALoopIsNotFollowed(t *testing.T) {
	f := newFixture(t, nil)
	f.c.srv.Close()
	if _, err := f.m.MatrixChatList(person(canary), contract.MatrixChatListIn{}); code(err) != ops.CodeUnavailable {
		t.Fatalf("closed: %v", err)
	}
	f = newFixture(t, nil)
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the redirect was followed") }))
	defer other.Close()
	f.c.reply = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) }
	if _, err := f.m.MatrixChatList(person(canary), contract.MatrixChatListIn{}); err == nil {
		t.Fatal("a redirect is an answer we do not understand")
	}
}

func TestTheCredentialIsNeverLoggedStoredOrAudited(t *testing.T) {
	f := newFixture(t, func(o *matrix.Options) { o.Agents = []string{"kagent/chat"} })
	rec := &recorder{}
	reg := ops.NewRegistry(ops.Options{Auditor: rec})
	if err := contract.Register(reg, service{m: f.m}); err != nil {
		t.Fatal(err)
	}
	for name, ctx := range map[string]context.Context{"person": person(canary), "agent": agent("s1", "kagent/chat", canary)} {
		for _, call := range []struct {
			op, in string
		}{
			{"matrix_chat_list", `{}`}, {"matrix_chat_allow", `{"room_id":"!abcdefg:example.com","seen":"x"}`},
			{"matrix_request_approve", `{"id":12,"seen":"x","pick":"111"}`}, {"matrix_chat_get", `{"room_id":"!abcdefg:example.com"}`},
		} {
			op, _ := reg.Lookup(call.op)
			out, err := op.Invoke(ctx, json.RawMessage(call.in))
			if err != nil {
				t.Fatalf("%s %s: %v", name, call.op, err)
			}
			if b, _ := json.Marshal(out); strings.Contains(string(b), canary) {
				t.Fatalf("the token is in the result of %s", call.op)
			}
		}
	}
	// And the failing path, with a connector that echoes it.
	f.c.reply = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(r.Header.Get("X-Actor-Token")))
	}
	op, _ := reg.Lookup("matrix_chat_allow")
	if _, err := op.Invoke(person(canary), json.RawMessage(`{"room_id":"!abcdefg:example.com","seen":"x"}`)); err == nil {
		t.Fatal("expected an error")
	}
	all := f.logs.String() + rec.dump()
	for _, bad := range []string{canary, strangerNm, saToken} {
		if strings.Contains(all, bad) {
			t.Fatalf("%q reached a log or an audit record:\n%s", bad, all)
		}
	}
	if !strings.Contains(rec.dump(), "matrix_chat_allow") {
		t.Fatal("the writes must be audited")
	}
}

type recorder struct {
	mu sync.Mutex
	e  []ops.AuditEntry
}

func (r *recorder) Record(_ context.Context, e ops.AuditEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.e = append(r.e, e)
}

// dump renders every entry in every way an audit store might: as JSON and with %+v.
func (r *recorder) dump() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, e := range r.e {
		j, _ := json.Marshal(e)
		b.Write(j)
		b.WriteString(string(e.Input))
		b.WriteString(strings.ReplaceAll(strings.TrimSpace(fmt.Sprintf("%+v", e)), "\n", " "))
		b.WriteString("\n")
	}
	return b.String()
}

func TestTheAgentListStartsEmptyAndTheSettingsAreChecked(t *testing.T) {
	for name, o := range map[string]matrix.Options{
		"no base url": {Token: func(context.Context) (string, error) { return "t", nil }},
		"no token":    {BaseURL: "http://connector.example.com:8082/api/v1"},
		"bad url":     {BaseURL: "ftp://x", Token: func(context.Context) (string, error) { return "t", nil }},
		"bad agent":   {BaseURL: "http://connector.example.com:8082/api/v1", Token: func(context.Context) (string, error) { return "t", nil }, Agents: []string{"chat"}},
	} {
		if _, err := matrix.New(o); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestInputsAreCheckedBeforeAnythingIsSent(t *testing.T) {
	f := newFixture(t, nil)
	for _, room := range []string{"", "abc", "!a/../../x", strings.Repeat("!", 300)} {
		if _, err := f.m.MatrixChatGet(person(canary), contract.MatrixChatIn{RoomID: room}); code(err) != ops.CodeInvalid {
			t.Errorf("room %q: %v", room, err)
		}
	}
	if _, err := f.m.MatrixRequestGet(person(canary), contract.MatrixRequestIn{ID: 0}); code(err) != ops.CodeInvalid {
		t.Errorf("request 0: %v", err)
	}
	if f.c.calls() != 0 {
		t.Fatal("a bad input was sent")
	}
}

func TestEveryMatrixOperationIsOpenToAgentsInTheRegistry(t *testing.T) {
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, op := range reg.Operations() {
		if strings.HasPrefix(op.Name, "matrix_") {
			n++
			if !op.AllowAgent {
				t.Errorf("%s is not open to agents", op.Name)
			}
		}
	}
	if n != 8 {
		t.Fatalf("%d matrix operations", n)
	}
}

var _ contract.Matrix = (*matrix.Client)(nil)

// service is the Matrix area of the client and everything else not built.
type service struct {
	contract.Unimplemented
	m *matrix.Client
}

func (s service) MatrixChatList(ctx context.Context, in contract.MatrixChatListIn) (ops.List[contract.MatrixChat], error) {
	return s.m.MatrixChatList(ctx, in)
}

func (s service) MatrixChatGet(ctx context.Context, in contract.MatrixChatIn) (contract.MatrixChat, error) {
	return s.m.MatrixChatGet(ctx, in)
}

func (s service) MatrixChatAllow(ctx context.Context, in contract.MatrixChatAllowIn) (contract.MatrixChatResult, error) {
	return s.m.MatrixChatAllow(ctx, in)
}

func (s service) MatrixChatBlock(ctx context.Context, in contract.MatrixChatBlockIn) (contract.MatrixChatResult, error) {
	return s.m.MatrixChatBlock(ctx, in)
}

func (s service) MatrixRequestList(ctx context.Context, in contract.MatrixRequestListIn) (ops.List[contract.MatrixRequest], error) {
	return s.m.MatrixRequestList(ctx, in)
}

func (s service) MatrixRequestGet(ctx context.Context, in contract.MatrixRequestIn) (contract.MatrixRequest, error) {
	return s.m.MatrixRequestGet(ctx, in)
}

func (s service) MatrixRequestApprove(ctx context.Context, in contract.MatrixRequestApproveIn) (contract.MatrixRequestResult, error) {
	return s.m.MatrixRequestApprove(ctx, in)
}

func (s service) MatrixRequestReject(ctx context.Context, in contract.MatrixRequestRejectIn) (contract.MatrixRequestResult, error) {
	return s.m.MatrixRequestReject(ctx, in)
}
