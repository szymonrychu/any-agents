// Package fakekagent is a kagent controller for tests. It speaks what kagent speaks, as read from
// its source and measured live: A2A 1.0 over JSON-RPC at /agents/<ns>/<name>, and gRPC (h2c) on
// the same port.
//
// It dedupes every message that opens a task (no task id), in a new and in an existing session, by
// message id as kagent does: the same id and text return the saved task, the same id with other
// text is InvalidRequest. A message that answers a waiting task is not deduped. It refuses a send
// while the session runs a turn, and can: have no room, answer NOT_ACCEPTED, accept a send and lose its
// answer, go silent mid-turn, crash an actor with a message, revert it, page every list, and
// report workers, actor templates and actors. All time comes from a clock a test controls.
package fakekagent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/szymonrychu/any-agents/internal/kagent"
)

const (
	hitlURI         = "https://kagent.dev/extensions/hitl/v1"
	timelineKey     = "kagent.dev/a2a/timeline-position"
	partTypeKey     = "kagent.dev/a2a/part-type"
	thoughtKey      = "kagent.dev/a2a/thought"
	reasonNotAccept = "KAGENT_SEND_NOT_ACCEPTED"
	defaultAtespace = "agents"
)

// Refuse: 1 both, 2 a2a only, 3 grpc only
var Refuse atomic.Int32

func final(s a2a.TaskState) bool { return s.Terminal() }

// quiet is a state in which a stream ends: the task ended or waits for an answer.
func quiet(s a2a.TaskState) bool { return final(s) || s == a2a.TaskStateInputRequired }

// Call is one request the fake received: an A2A method or a gRPC method name.
type Call struct {
	Method        string
	Agent         string // "namespace/name" for A2A calls
	Authorization string
	Header        http.Header
}

// AgentInfo is an agent ListAgents returns.
type AgentInfo struct {
	Ref         kagent.AgentRef
	Description string
	Ready       bool
	// Revision is status.latestSuccessfulRevision; AddAgent sets it for a ready agent.
	Revision string
	Warnings []string
	Harness  string
	Model    string
	// Message is the message of the Ready condition.
	Message string
}

// SessionInfo describes a session of the fake.
type SessionInfo struct {
	ID        string
	Agent     kagent.AgentRef
	Name      string
	RequestID string
	Creator   string
	Deleted   bool
}

type session struct {
	SessionInfo
	createdAt time.Time
	updatedAt time.Time
	turns     []*turn
	crashed   *crash
	actorUID  string
	worker    string // worker name the actor is placed on, "" when none
}

type crash struct {
	message string
	at      time.Time
}

// Server is the fake controller. All methods are safe to call from several goroutines.
type Server struct {
	// URL is the address for the client's Config.URL.
	URL string
	// PageSize is the page size of every list; 0 means the client's limit, or 50.
	PageSize int
	// Atespace is the atespace of the actors of new sessions; it defaults to "agents".
	Atespace string
	// Creator is the creator of the sessions the fake makes; it defaults to "owner".
	Creator string

	t        testing.TB
	srv      *httptest.Server
	grpc     *grpc.Server
	shutdown chan struct{}
	wg       sync.WaitGroup

	mu         sync.Mutex
	clk        kagent.Clock
	agents     []AgentInfo
	templates  []*ateapi.ActorTemplate
	workers    []*ateapi.Worker
	sessions   map[string]*session
	order      []string
	requests   map[string]string
	tasks      map[string]*turn
	firstSends map[string]*turn
	onTurn     func(Turn)
	calls      []Call
	params     map[string][]json.RawMessage
	reverted   []string
	drops      map[string]int
	grpcFaults map[string][]codes.Code
	swallow    int
	streams    int
	dropped    int
	holds      []time.Duration
	noRoom     int
	notAccept  int
	seq        int
	version    *apiv1.GetVersionResponse
	ateErr     string
	actors     map[string]actorToken
	down       chan struct{} // closed while kagent is down, see SetDown
	failing    map[string]bool
	deaf       bool
}

// New starts a fake controller that stops with the test.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{
		t: t, shutdown: make(chan struct{}), clk: kagent.RealClock{}, Atespace: defaultAtespace, Creator: "owner",
		sessions: map[string]*session{}, requests: map[string]string{}, tasks: map[string]*turn{},
		firstSends: map[string]*turn{}, params: map[string][]json.RawMessage{}, drops: map[string]int{},
		grpcFaults: map[string][]codes.Code{}, down: make(chan struct{}), failing: map[string]bool{},
		version: &apiv1.GetVersionResponse{KagentVersion: "0.0.0-fake", GitCommit: "fake", BuildDate: "1970-01-01"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /agents/{ns}/{name}", s.a2a)
	mux.HandleFunc("/", func(http.ResponseWriter, *http.Request) {}) // kagent's catch-all: 200 and an empty body

	s.grpc = grpc.NewServer(grpc.ChainUnaryInterceptor(s.grpcIntercept))
	apiv1.RegisterSessionServiceServer(s.grpc, &sessionSvc{s: s})
	apiv1.RegisterAgentServiceServer(s.grpc, &agentSvc{s: s})
	apiv1.RegisterSystemServiceServer(s.grpc, &systemSvc{s: s})
	apiv1.RegisterAgentIdentityServiceServer(s.grpc, &identitySvc{s: s})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/grpc") {
			s.grpc.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	s.srv = httptest.NewUnstartedServer(handler)
	s.srv.Config.Protocols = new(http.Protocols) // HTTP/1.1 for A2A, h2c for gRPC
	s.srv.Config.Protocols.SetHTTP1(true)
	s.srv.Config.Protocols.SetUnencryptedHTTP2(true)
	s.srv.Start()
	s.URL = s.srv.URL
	t.Cleanup(s.Close)
	return s
}

// Close stops the server and waits for its turns. It runs at the end of the test by itself.
func (s *Server) Close() {
	select {
	case <-s.shutdown:
		return
	default:
		close(s.shutdown)
	}
	s.srv.CloseClientConnections()
	s.srv.Close()
	s.grpc.Stop()
	s.wg.Wait()
}

// SetClock replaces the clock for holds, sleeps and timestamps; call it before any request.
func (s *Server) SetClock(c kagent.Clock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clk = c
}

func (s *Server) clock() kagent.Clock {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clk
}

// AddAgent makes ListAgents return the agent.
func (s *Server) AddAgent(ref kagent.AgentRef, description string, ready bool) {
	info := AgentInfo{Ref: ref, Description: description, Ready: ready}
	if ready {
		info.Revision = "rev-1"
	}
	s.AddAgentInfo(info)
}

// AddAgentInfo makes ListAgents return the agent exactly as described.
func (s *Server) AddAgentInfo(info AgentInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agents = append(s.agents, info)
}

// SetVersion sets what GetVersion answers.
func (s *Server) SetVersion(version, commit, built string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version = &apiv1.GetVersionResponse{KagentVersion: version, GitCommit: commit, BuildDate: built}
}

// OnTurn sets the script of the turns that start after the call. A turn without a script finishes
// at once; a script that returns finishes its turn unless it did so already.
func (s *Server) OnTurn(f func(Turn)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onTurn = f
}

// Calls returns every request received so far, oldest first.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// CallCount returns how many requests of the method (an A2A or a gRPC name) were received.
func (s *Server) CallCount(method string) int {
	n := 0
	for _, c := range s.Calls() {
		if c.Method == method {
			n++
		}
	}
	return n
}

// Params returns the params of the A2A calls of one method, as received.
func (s *Server) Params(method string) []json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]json.RawMessage(nil), s.params[method]...)
}

// Sessions returns the sessions that exist or existed, oldest first.
func (s *Server) Sessions() []SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []SessionInfo
	for _, id := range s.order {
		out = append(out, s.sessions[id].SessionInfo)
	}
	return out
}

// Reverted returns the sessions RevertSession was called for, one entry per call.
func (s *Server) Reverted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.reverted...)
}

// Turns returns the turns of a session, oldest first.
func (s *Server) Turns(session string) []Turn {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.sessions[session]
	if ss == nil {
		return nil
	}
	out := make([]Turn, len(ss.turns))
	for i, t := range ss.turns {
		out[i] = t.public()
	}
	return out
}

// ExpireSession removes a session as kagent does after 7 idle days: its turns end canceled and
// every later call about it gives not found.
func (s *Server) ExpireSession(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.sessions[session]
	if ss == nil {
		s.t.Errorf("fakekagent: ExpireSession: unknown session %s", session)
		return
	}
	s.deleteLocked(ss)
}

func (s *Server) deleteLocked(ss *session) {
	ss.Deleted = true
	ss.updatedAt = s.clk.Now()
	for _, t := range ss.turns {
		t.end(a2a.TaskStateCanceled, "")
	}
}

// StartForeignTurn starts a turn that the console did not send. It runs until the test finishes,
// fails or cancels it, or the session is deleted.
func (s *Server) StartForeignTurn(session string) Turn {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.sessions[session]
	if ss == nil || ss.Deleted {
		s.t.Errorf("fakekagent: StartForeignTurn: no session %s", session)
		return Turn{}
	}
	s.seq++
	return s.newTurn(ss, "foreign-"+strconv.Itoa(s.seq), "").public()
}

// DropNextResponse closes the connection of the next call of the method without an answer. The
// call is carried out before, so a dropped SendMessage has started its turn. Methods: the A2A
// names (SendMessage, GetTask, ListTasks, CancelTask, SubscribeToTask) and the gRPC names
// (CreateSession, RevertSession, ...); a gRPC call answers Unavailable.
func (s *Server) DropNextResponse(method string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drops[method]++
}

// SetDown takes kagent away, and brings it back: while it is down every call loses its connection and
// nothing is carried out, and the open streams end. The turns behind it work on.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if down == s.isDownLocked() {
		return
	}
	if down {
		close(s.down)
	} else {
		s.down = make(chan struct{})
	}
}

func (s *Server) isDownLocked() bool {
	select {
	case <-s.down:
		return true
	default:
		return false
	}
}

// FailSession makes every call about one session lose its connection, while kagent answers about
// all others.
func (s *Server) FailSession(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failing[session] = true
}

// IgnoreCancels makes CancelTask answer with the turn as it is and change nothing.
func (s *Server) IgnoreCancels(ignore bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deaf = ignore
}

// lost reports whether the answer of an A2A call about a task or a session gets lost.
func (s *Server) lost(params json.RawMessage) bool {
	var p struct {
		ID        string `json:"id"`
		ContextID string `json:"contextId"`
		Message   struct {
			ContextID string `json:"contextId"`
		} `json:"message"`
	}
	_ = json.Unmarshal(params, &p)
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[p.ID]
	return s.isDownLocked() || s.failing[p.ContextID] || s.failing[p.Message.ContextID] || (t != nil && s.failing[t.sess.ID])
}

// FailNextGRPC makes the next calls of a gRPC method answer code before they are carried out,
// one code per call, in order.
func (s *Server) FailNextGRPC(method string, code ...codes.Code) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.grpcFaults[method] = append(s.grpcFaults[method], code...)
}

// SwallowNextFinalEvent makes the next stream of SubscribeToTask stay open without sending the
// event that ends the task, as a stream that lost its last event does. The stream ends with the
// request.
func (s *Server) SwallowNextFinalEvent() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.swallow++
}

// HoldNextSend makes the next SendMessage wait d on the fake's clock before it is looked at, as
// kagent does while it waits for a free worker. A caller that gives up meanwhile starts nothing.
func (s *Server) HoldNextSend(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holds = append(s.holds, d)
}

// NoRoomNextSend makes the next n SendMessage calls (after their hold) answer HTTP 503, as the
// router does when no worker has room. Nothing is started.
func (s *Server) NoRoomNextSend(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noRoom += n
}

// NotAcceptNextSend makes the next n SendMessage calls (after their hold) answer -32004 with
// metadata.reason KAGENT_SEND_NOT_ACCEPTED. Nothing is started.
func (s *Server) NotAcceptNextSend(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notAccept += n
}

func (s *Server) takeDrop(method string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drops[method] > 0 {
		s.drops[method]--
		return true
	}
	return false
}

func (s *Server) record(method, agent string, md http.Header, auth string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, Call{Method: method, Agent: agent, Authorization: auth, Header: md.Clone()})
}

// ---- A2A ----

type rpcFault struct {
	code    int
	message string
	data    []any
}

func rpcResult(id json.RawMessage, result any) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	return b
}

func rpcError(id json.RawMessage, f *rpcFault) []byte {
	e := map[string]any{"code": f.code, "message": f.message}
	if f.data != nil {
		e["data"] = f.data
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": e})
	return b
}

var (
	errConflict = &rpcFault{code: -32004, message: "resource conflict", data: []any{
		map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": "UNSUPPORTED_OPERATION"}}}
	errNotAccepted = &rpcFault{code: -32004, message: "input was not accepted; retry after the session becomes available", data: []any{
		map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": "UNSUPPORTED_OPERATION",
			"metadata": map[string]string{"reason": reasonNotAccept, "retryAfterMs": "100"}}}}
	errGone = &rpcFault{code: -32001, message: "task or session not found"}
)

func (s *Server) a2a(w http.ResponseWriter, r *http.Request) {
	agent := r.PathValue("ns") + "/" + r.PathValue("name")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(body, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.record(req.Method, agent, r.Header, r.Header.Get("Authorization"))
	s.mu.Lock()
	s.params[req.Method] = append(s.params[req.Method], req.Params)
	s.mu.Unlock()

	if s.lost(req.Params) {
		panic(http.ErrAbortHandler)
	}
	if Refuse.Load() == 1 || Refuse.Load() == 2 {
		http.Error(w, "login refused", http.StatusUnauthorized)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	reply := func(b []byte) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	}
	if v := r.Header.Get("A2A-Version"); v != "1.0" {
		reply(rpcError(req.ID, &rpcFault{code: -32009, message: fmt.Sprintf("requested %q, served 1.0", v)}))
		return
	}
	withHitl := strings.Contains(r.Header.Get("A2A-Extensions"), hitlURI)
	ref, _ := kagent.ParseAgentRef(agent)

	if req.Method == "SendMessage" {
		switch s.holdAndRefuse(r.Context()) {
		case refusedGone: // the caller left; nothing started
			return
		case refusedNoRoom:
			http.Error(w, "no worker has room", http.StatusServiceUnavailable)
			return
		case refusedNotAccepted:
			reply(rpcError(req.ID, errNotAccepted))
			return
		}
	}
	if req.Method == "SubscribeToTask" {
		if s.takeDrop(req.Method) {
			panic(http.ErrAbortHandler)
		}
		s.subscribe(w, r, req.ID, req.Params, withHitl)
		return
	}
	result, fault := s.dispatch(req.Method, ref, req.Params, withHitl)
	var out []byte
	if fault != nil {
		out = rpcError(req.ID, fault)
	} else {
		out = rpcResult(req.ID, result)
	}
	if s.takeDrop(req.Method) {
		panic(http.ErrAbortHandler)
	}
	reply(out)
}

type refusal int

const (
	accepted refusal = iota
	refusedGone
	refusedNoRoom
	refusedNotAccepted
)

// holdAndRefuse waits out a held send and then refuses it if asked to.
func (s *Server) holdAndRefuse(ctx context.Context) refusal {
	s.mu.Lock()
	var hold time.Duration
	held := len(s.holds) > 0
	if held {
		hold, s.holds = s.holds[0], s.holds[1:]
	}
	clk := s.clk
	s.mu.Unlock()
	if held {
		tm := clk.NewTimer(hold)
		defer tm.Stop()
		select {
		case <-tm.C():
		case <-ctx.Done():
			return refusedGone
		case <-s.shutdown:
			return refusedGone
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.noRoom > 0:
		s.noRoom--
		return refusedNoRoom
	case s.notAccept > 0:
		s.notAccept--
		return refusedNotAccepted
	}
	return accepted
}

func (s *Server) dispatch(method string, agent kagent.AgentRef, params json.RawMessage, hitl bool) (any, *rpcFault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch method {
	case "SendMessage":
		var req a2a.SendMessageRequest
		if json.Unmarshal(params, &req) != nil || req.Message == nil {
			return nil, &rpcFault{code: -32602, message: "invalid params"}
		}
		t, fault := s.sendLocked(agent, req.Message)
		if fault != nil {
			return nil, fault
		}
		if t.echo != nil {
			echo := t.echo
			t.echo = nil
			return map[string]any{"task": echo}, nil
		}
		return map[string]any{"task": s.taskOf(t, hitl, nil, true)}, nil
	case "GetTask", "CancelTask":
		var req struct {
			ID            string `json:"id"`
			HistoryLength *int   `json:"historyLength"`
		}
		if json.Unmarshal(params, &req) != nil {
			return nil, &rpcFault{code: -32602, message: "invalid params"}
		}
		t := s.tasks[req.ID]
		if t == nil || t.sess.Deleted {
			return nil, errGone
		}
		if method == "CancelTask" && !s.deaf {
			t.end(a2a.TaskStateCanceled, "")
		}
		return s.taskOf(t, hitl, req.HistoryLength, true), nil
	case "ListTasks":
		var req a2a.ListTasksRequest
		if json.Unmarshal(params, &req) != nil {
			return nil, &rpcFault{code: -32602, message: "invalid params"}
		}
		if req.ContextID == "" {
			tasks := []*a2a.Task{}
			for _, id := range s.order {
				ss := s.sessions[id]
				if ss.Deleted || ss.Agent != agent {
					continue
				}
				for _, t := range ss.turns {
					if req.StatusTimestampAfter != nil && !t.changedAt.After(*req.StatusTimestampAfter) {
						continue
					}
					task := s.taskOf(t, hitl, req.HistoryLength, false)
					at := t.changedAt.UTC()
					task.Status.Timestamp = &at
					tasks = append(tasks, task)
				}
			}
			return map[string]any{"tasks": tasks, "nextPageToken": "", "pageSize": len(tasks), "totalSize": len(tasks)}, nil
		}
		ss := s.sessions[req.ContextID]
		if ss == nil || ss.Deleted {
			return nil, errGone
		}
		if ss.Agent != agent {
			return nil, &rpcFault{code: -31403, message: "context does not belong to this Agent"}
		}
		size := req.PageSize
		if size == 0 {
			size = 50
		}
		from, perr := strconv.Atoi(req.PageToken)
		if size < 1 || size > 100 || (req.PageToken != "" && perr != nil) {
			return nil, &rpcFault{code: -32600, message: "invalid page size or page token"}
		}
		tasks := []*a2a.Task{}
		next := ""
		for i := from; i < len(ss.turns); i++ {
			if len(tasks) == size {
				next = strconv.Itoa(i)
				break
			}
			tasks = append(tasks, s.taskOf(ss.turns[i], hitl, req.HistoryLength, req.IncludeArtifacts))
		}
		return map[string]any{"tasks": tasks, "nextPageToken": next, "pageSize": size, "totalSize": len(ss.turns)}, nil
	}
	return nil, &rpcFault{code: -32601, message: "method not found"}
}

// sendLocked handles SendMessage. A message that opens a task (no task id) is deduped by its id in
// its session, a first send (no context) in the agent: the saved task comes back for the same text,
// InvalidRequest for other text. A message for a task answers it and is not deduped.
func (s *Server) sendLocked(agent kagent.AgentRef, m *a2a.Message) (*turn, *rpcFault) {
	if m.TaskID != "" {
		return s.answerLocked(string(m.TaskID), m)
	}
	text := textOf(m)
	var ss *session
	if m.ContextID == "" {
		key := agent.String() + "/" + m.ID
		if t := s.firstSends[key]; t != nil {
			return sameMessage(t, text)
		}
		ss = s.newSession(agent, "", "")
		t := s.newTurn(ss, m.ID, text)
		s.firstSends[key] = t
		s.start(t)
		return t, nil
	}
	if ss = s.sessions[m.ContextID]; ss == nil || ss.Deleted {
		return nil, errGone
	}
	if ss.Agent != agent {
		return nil, &rpcFault{code: -31403, message: "session belongs to another agent"}
	}
	for _, t := range ss.turns {
		if t.messageID == m.ID {
			return sameMessage(t, text)
		}
	}
	for _, t := range ss.turns {
		if !final(t.state) {
			return nil, errConflict
		}
	}
	t := s.newTurn(ss, m.ID, text)
	s.start(t)
	return t, nil
}

func sameMessage(t *turn, text string) (*turn, *rpcFault) {
	if t.text != text {
		return nil, &rpcFault{code: -32600, message: "message ID was already used with a different request"}
	}
	return t, nil
}

func textOf(m *a2a.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		b.WriteString(p.Text())
	}
	return b.String()
}

// answerLocked takes the answer to a waiting task. As in kagent a message that answers a task
// (a task id is set) is not deduped by its id: a second answer meets a task that works or ended and is refused as
// a conflict. The task it returns is the one the runtime had when it took the answer, which can
// still be the waiting one.
func (s *Server) answerLocked(taskID string, m *a2a.Message) (*turn, *rpcFault) {
	t := s.tasks[taskID]
	if t == nil || t.sess.Deleted {
		return nil, errGone
	}
	if t.state != a2a.TaskStateInputRequired {
		return nil, errConflict
	}
	var payload struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Answers []struct {
			Answer []string `json:"answer"`
		} `json:"answers"`
		Approvals []struct {
			ID       string `json:"id"`
			Approved bool   `json:"approved"`
			Reason   string `json:"rejection_reason"`
		} `json:"approvals"`
	}
	if raw, err := json.Marshal(m.Metadata[hitlURI]); err == nil {
		_ = json.Unmarshal(raw, &payload)
	}
	t.echo = s.taskOf(t, true, nil, true) // what the runtime answers with
	if t.askType+"_response" != payload.Type || (t.askID != "" && payload.ID != t.askID) {
		t.end(a2a.TaskStateFailed, "answer does not match the question") // the harness fails the whole task
		return t, nil
	}
	r := reply{}
	for _, a := range payload.Answers {
		r.answers = append(r.answers, a.Answer)
	}
	for _, a := range payload.Approvals {
		r.decisions = append(r.decisions, Decision{ID: a.ID, Approved: a.Approved, Reason: a.Reason})
	}
	t.addHistory(&a2a.Message{ID: m.ID, Role: a2a.MessageRoleUser, Parts: m.Parts})
	t.setState(a2a.TaskStateWorking)
	t.replies <- r
	return t, nil
}

func (s *Server) newSession(agent kagent.AgentRef, name, requestID string) *session {
	now := s.clk.Now()
	ss := &session{
		SessionInfo: SessionInfo{ID: uuid.NewString(), Agent: agent, Name: name, RequestID: requestID, Creator: s.Creator},
		createdAt:   now, updatedAt: now, actorUID: uuid.NewString(),
	}
	s.sessions[ss.ID] = ss
	s.order = append(s.order, ss.ID)
	return ss
}

// taskOf is the A2A task. Without the hitl extension in the request the payload of a question is
// left out, as the kagent harness does. historyLength nil means the whole history.
func (s *Server) taskOf(t *turn, hitl bool, historyLength *int, artifacts bool) *a2a.Task {
	now := s.clk.Now().UTC().Truncate(time.Millisecond)
	status := a2a.TaskStatus{State: t.state, Timestamp: &now}
	switch {
	case t.state == a2a.TaskStateInputRequired:
		msg := &a2a.Message{ID: uuid.NewString(), Role: a2a.MessageRoleAgent, Parts: a2a.ContentParts{a2a.NewTextPart("waiting for an answer")}}
		if hitl {
			msg.Metadata = map[string]any{hitlURI: t.ask}
			msg.Extensions = []string{hitlURI}
		}
		status.Message = msg
	case t.state == a2a.TaskStateFailed && t.failure != "":
		status.Message = &a2a.Message{ID: uuid.NewString(), Role: a2a.MessageRoleAgent, Parts: a2a.ContentParts{a2a.NewTextPart(t.failure)}}
	}
	task := &a2a.Task{ID: a2a.TaskID(t.id), ContextID: t.sess.ID, Status: status}
	task.History = append([]*a2a.Message(nil), t.history...)
	if historyLength != nil {
		switch {
		case *historyLength == 0:
			task.History = nil
		case *historyLength > 0 && *historyLength < len(task.History):
			task.History = task.History[len(task.History)-*historyLength:]
		}
	}
	if artifacts && t.out.Len() > 0 {
		task.Artifacts = []*a2a.Artifact{{ID: "reply", Parts: a2a.ContentParts{a2a.NewTextPart(t.out.String())}}}
	}
	return task
}

// Streams returns how many SubscribeToTask streams are open and have sent their first event. A
// test that is about to change the state of a task waits for it, so that the stream sees the
// change as an event and not as its first answer.
func (s *Server) Streams() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.streams
}

// DroppedStreams returns how many SubscribeToTask streams the client left while the task had not
// ended.
func (s *Server) DroppedStreams() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}

// subscribe streams the task: its current state, then every event, until it ends or waits for an
// answer. A task that already ended or waits is answered with that task alone.
func (s *Server) subscribe(w http.ResponseWriter, r *http.Request, id, params json.RawMessage, hitl bool) {
	var p struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(params, &p)
	s.mu.Lock()
	t := s.tasks[p.ID]
	var fault *rpcFault
	if t == nil || t.sess.Deleted {
		fault = errGone
	}
	swallow := false
	if fault == nil && s.swallow > 0 {
		s.swallow--
		swallow = true
	}
	s.mu.Unlock()
	if fault != nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(rpcError(id, fault))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	send := func(ev a2a.Event) {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": a2a.StreamResponse{Event: ev}})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	s.mu.Lock()
	snapshot, state, changed, next := s.taskOf(t, hitl, nil, true), t.state, t.changed, len(t.events)
	down := s.down
	s.streams++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.streams--
		s.mu.Unlock()
	}()
	send(snapshot)
	for !quiet(state) || swallow {
		select {
		case <-changed:
		case <-r.Context().Done():
			s.mu.Lock()
			s.dropped++
			s.mu.Unlock()
			return
		case <-s.shutdown:
			return
		case <-down:
			panic(http.ErrAbortHandler)
		}
		s.mu.Lock()
		events := append([]a2a.Event(nil), t.events[next:]...)
		next = len(t.events)
		state, changed = t.state, t.changed
		last := s.taskOf(t, hitl, nil, true)
		s.mu.Unlock()
		for _, ev := range events {
			send(ev)
		}
		if quiet(state) && !swallow {
			send(last)
			return
		}
	}
}

// ---- turns ----

type reply struct {
	answers   [][]string
	decisions []Decision
}

type turn struct {
	s         *Server
	sess      *session
	id        string
	messageID string
	text      string
	state     a2a.TaskState
	out       strings.Builder
	history   []*a2a.Message
	events    []a2a.Event
	failure   string
	ask       map[string]any
	askID     string
	askType   string
	echo      *a2a.Task // the task as it was when an answer was taken, for the answer
	replies   chan reply
	changed   chan struct{}
	stopped   chan struct{} // closed when the turn ends
	changedAt time.Time
}

// newTurn adds a turn in state working. The caller holds s.mu.
func (s *Server) newTurn(ss *session, messageID, text string) *turn {
	t := &turn{
		s: s, sess: ss, id: uuid.NewString(), messageID: messageID, text: text, state: a2a.TaskStateWorking,
		replies: make(chan reply, 1), changed: make(chan struct{}), stopped: make(chan struct{}),
	}
	t.addHistory(&a2a.Message{ID: messageID, Role: a2a.MessageRoleUser, Parts: a2a.ContentParts{a2a.NewTextPart(text)}})
	ss.turns = append(ss.turns, t)
	ss.updatedAt = s.clk.Now()
	t.changedAt = ss.updatedAt
	s.tasks[t.id] = t
	return t
}

// addHistory stamps and stores a message of the task. The caller holds s.mu.
func (t *turn) addHistory(m *a2a.Message) {
	m.ContextID, m.TaskID = t.sess.ID, a2a.TaskID(t.id)
	if m.Metadata == nil {
		m.Metadata = map[string]any{}
	}
	m.Metadata[timelineKey] = t.s.clk.Now().UTC().Format(time.RFC3339Nano)
	t.history = append(t.history, m)
}

// start runs the script of the turn. The caller holds s.mu.
func (s *Server) start(t *turn) {
	script := s.onTurn
	pub := t.public()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if script != nil {
			script(pub)
		}
		pub.Finish()
	}()
}

// emit records an event and wakes the streams. The caller holds s.mu.
func (t *turn) emit(ev a2a.Event) {
	t.events = append(t.events, ev)
	close(t.changed)
	t.changed = make(chan struct{})
}

func (t *turn) statusEvent(msg *a2a.Message) *a2a.TaskStatusUpdateEvent {
	now := t.s.clk.Now().UTC().Truncate(time.Millisecond)
	return &a2a.TaskStatusUpdateEvent{ContextID: t.sess.ID, TaskID: a2a.TaskID(t.id),
		Status: a2a.TaskStatus{State: t.state, Message: msg, Timestamp: &now}}
}

// setState and end are called with s.mu held.
func (t *turn) setState(state a2a.TaskState) {
	t.state = state
	t.sess.updatedAt = t.s.clk.Now()
	t.changedAt = t.sess.updatedAt
	t.emit(t.statusEvent(nil))
}

func (t *turn) end(state a2a.TaskState, failure string) {
	if final(t.state) {
		return
	}
	t.failure = failure
	t.setState(state)
	close(t.stopped)
}

// Decision is the answer to one approval.
type Decision struct {
	ID       string
	Approved bool
	Reason   string
}

// Turn is one turn of a session as the fake sees it. A script gets it from OnTurn and drives it.
type Turn struct {
	ID        string // the A2A task id
	Session   string
	Agent     kagent.AgentRef
	MessageID string // the id the sender gave the message
	Text      string // the text of the message, empty for a foreign turn
	t         *turn
}

func (t *turn) public() Turn {
	return Turn{ID: t.id, Session: t.sess.ID, Agent: t.sess.Agent, MessageID: t.messageID, Text: t.text, t: t}
}

func (tn Turn) lock() func() {
	tn.t.s.mu.Lock()
	return tn.t.s.mu.Unlock
}

// State returns the A2A state of the turn now.
func (tn Turn) State() a2a.TaskState {
	defer tn.lock()()
	return tn.t.state
}

// Output returns the text the turn said so far.
func (tn Turn) Output() string {
	defer tn.lock()()
	return tn.t.out.String()
}

// Say adds text to the reply of the turn and streams it as an appended artifact chunk.
func (tn Turn) Say(text string) {
	defer tn.lock()()
	if final(tn.t.state) {
		return
	}
	tn.t.out.WriteString(text)
	ev := a2a.NewArtifactUpdateEvent(a2a.TaskInfo{TaskID: a2a.TaskID(tn.t.id), ContextID: tn.t.sess.ID}, "reply", a2a.NewTextPart(text))
	ev.Append = tn.t.out.Len() > len(text)
	ev.Artifact.SetMeta(timelineKey, tn.t.s.clk.Now().UTC().Format(time.RFC3339Nano))
	tn.t.emit(ev)
}

// message adds a message of the agent to the history and streams it as a status update.
func (tn Turn) message(parts ...*a2a.Part) {
	defer tn.lock()()
	if final(tn.t.state) {
		return
	}
	m := &a2a.Message{ID: uuid.NewString(), Role: a2a.MessageRoleAgent, Parts: parts}
	tn.t.addHistory(m)
	tn.t.emit(tn.t.statusEvent(m))
}

// Think adds a thought (reasoning text) to the history.
func (tn Turn) Think(text string) {
	p := a2a.NewTextPart(text)
	p.SetMeta(thoughtKey, true)
	tn.message(p)
}

// ToolCall adds a tool call of the agent to the history, as the Go ADK adapter writes it.
func (tn Turn) ToolCall(id, name string, args any) {
	p := a2a.NewDataPart(map[string]any{"id": id, "name": name, "args": args})
	p.SetMeta(partTypeKey, "function_call")
	tn.message(p)
}

// ToolResult adds the result of a tool call to the history.
func (tn Turn) ToolResult(id, name string, response any) {
	p := a2a.NewDataPart(map[string]any{"id": id, "name": name, "response": response})
	p.SetMeta(partTypeKey, "function_response")
	tn.message(p)
}

// Finish ends the turn as completed.
func (tn Turn) Finish() {
	defer tn.lock()()
	tn.t.end(a2a.TaskStateCompleted, "")
}

// Fail ends the turn as failed, with the message kagent puts in the status.
func (tn Turn) Fail(message string) {
	defer tn.lock()()
	tn.t.end(a2a.TaskStateFailed, message)
}

// Stopped is closed when the turn ended (also by cancel or by deletion) or the server closes.
func (tn Turn) Stopped() <-chan struct{} { return tn.t.stopped }

// Hang blocks until the turn is canceled or the server closes: the turn goes silent, its streams
// get no event and the task stays working.
func (tn Turn) Hang() {
	select {
	case <-tn.t.stopped:
	case <-tn.t.s.shutdown:
	}
}

// Sleep waits d on the fake's clock; it returns false when the turn ended meanwhile.
func (tn Turn) Sleep(d time.Duration) bool {
	tm := tn.t.s.clock().NewTimer(d)
	defer tm.Stop()
	select {
	case <-tm.C():
		return true
	case <-tn.t.stopped:
	case <-tn.t.s.shutdown:
	}
	return false
}

// ErrStopped says that the turn ended while a script waited.
var ErrStopped = fmt.Errorf("fakekagent: the turn ended")

func (tn Turn) ask(kind string, payload map[string]any) (reply, error) {
	unlock := tn.lock()
	tn.t.s.seq++
	id := "ask-" + strconv.Itoa(tn.t.s.seq)
	payload["type"], payload["id"] = kind+"_request", id
	tn.t.ask, tn.t.askID, tn.t.askType = payload, id, kind
	if kind == "tool_approval" {
		tn.t.askID = "" // the request has no id
		delete(payload, "id")
	}
	tn.t.setState(a2a.TaskStateInputRequired)
	unlock()
	select {
	case r := <-tn.t.replies:
		return r, nil
	case <-tn.t.stopped:
		return reply{}, ErrStopped
	case <-tn.t.s.shutdown:
		return reply{}, ErrStopped
	}
}

// Question is one question of Turn.Ask.
type Question struct {
	Text     string
	Choices  []string
	Multiple bool
}

// Ask puts the turn in input_required with the questions and returns the answers, one list per question.
func (tn Turn) Ask(questions ...Question) ([][]string, error) {
	qs := make([]any, len(questions))
	for i, q := range questions {
		qs[i] = map[string]any{"question": q.Text, "choices": q.Choices, "multiple": q.Multiple}
	}
	r, err := tn.ask("ask_user", map[string]any{"questions": qs})
	return r.answers, err
}

// AskApproval puts the turn in input_required with one tool approval per name.
func (tn Turn) AskApproval(names ...string) ([]Decision, error) {
	tools := make([]any, len(names))
	for i, n := range names {
		tools[i] = map[string]any{"id": "approval-" + strconv.Itoa(i+1), "call_id": "call-" + strconv.Itoa(i+1), "name": n, "args": map[string]any{}}
	}
	r, err := tn.ask("tool_approval", map[string]any{"hint": "approve?", "tools": tools})
	return r.decisions, err
}

// ---- gRPC plumbing ----

func bearerOf(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	if v := md.Get("authorization"); len(v) > 0 {
		return v[0]
	}
	return ""
}

func (s *Server) grpcIntercept(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
	method := info.FullMethod[strings.LastIndex(info.FullMethod, "/")+1:]
	md, _ := metadata.FromIncomingContext(ctx)
	hdr := http.Header{}
	for k, v := range md {
		hdr[http.CanonicalHeaderKey(k)] = v
	}
	auth := bearerOf(ctx)
	s.record(method, "", hdr, auth)
	if !strings.HasPrefix(auth, "Bearer ") {
		return nil, status.Error(codes.Unauthenticated, "no bearer token")
	}
	if Refuse.Load() == 1 || Refuse.Load() == 3 {
		return nil, status.Error(codes.Unauthenticated, "login refused")
	}
	s.mu.Lock()
	var fault codes.Code
	about, _ := req.(interface{ GetSessionId() string })
	if s.isDownLocked() || (about != nil && s.failing[about.GetSessionId()]) {
		s.mu.Unlock()
		return nil, status.Error(codes.Unavailable, "connection refused")
	}
	if q := s.grpcFaults[method]; len(q) > 0 {
		fault, s.grpcFaults[method] = q[0], q[1:]
	}
	s.mu.Unlock()
	if fault != codes.OK {
		return nil, status.Error(fault, "injected fault")
	}
	res, err := h(ctx, req)
	if s.takeDrop(method) {
		return nil, status.Error(codes.Unavailable, "connection lost")
	}
	return res, err
}
