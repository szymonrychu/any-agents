package fakekagent

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/szymonrychu/any-agents/internal/kagent"
)

// AddWorker makes ListSubstrateWorkers report the worker. Workers are in worker-name order.
func (s *Server) AddWorker(w *ateapi.Worker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workers = append(s.workers, proto.CloneOf(w))
}

// AddActorTemplate makes GetSubstrateSummary report the actor template.
func (s *Server) AddActorTemplate(t *ateapi.ActorTemplate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.templates = append(s.templates, proto.CloneOf(t))
}

// SetATEError makes the substrate lists answer with the warning kagent sets when one of its
// ate-api reads failed.
func (s *Server) SetATEError(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ateErr = message
}

// AssignActor places the actor of the session on the worker (by worker name); "" removes it.
func (s *Server) AssignActor(session, worker string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ss := s.sessions[session]; ss != nil {
		ss.worker = worker
	}
}

// CrashActor puts the actor of the session in CRASHED with the message and the time of the
// fake's clock. The turns keep their state until RevertSession admits the crash.
func (s *Server) CrashActor(session, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ss := s.sessions[session]; ss != nil {
		ss.crashed = &crash{message: message, at: s.clk.Now()}
	}
}

// Actor returns the actor of the session as the substrate reports it.
func (s *Server) Actor(session string) *ateapi.Actor {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ss := s.sessions[session]; ss != nil && !ss.Deleted {
		return s.actorLocked(ss)
	}
	return nil
}

func (s *Server) actorLocked(ss *session) *ateapi.Actor {
	state := ateapi.ActorState_ACTOR_STATE_SUSPENDED
	for _, t := range ss.turns {
		if t.state == a2a.TaskStateWorking || t.state == a2a.TaskStateSubmitted {
			state = ateapi.ActorState_ACTOR_STATE_RUNNING
		}
	}
	st := &ateapi.ActorStatus{State: state}
	if ss.crashed != nil {
		st.State = ateapi.ActorState_ACTOR_STATE_CRASHED
		st.Crash = &ateapi.ActorCrash{Message: ss.crashed.message, CrashTime: timestamppb.New(ss.crashed.at)}
	}
	if ss.worker != "" && st.State != ateapi.ActorState_ACTOR_STATE_CRASHED && st.State != ateapi.ActorState_ACTOR_STATE_SUSPENDED {
		for _, w := range s.workers {
			if w.GetMetadata().GetName() == ss.worker {
				st.WorkerAssignment = &ateapi.WorkerAssignment{
					Worker:          &ateapi.ObjectRef{Name: w.GetMetadata().GetName()},
					WorkerNamespace: w.GetWorkerNamespace(), WorkerPool: w.GetWorkerPool(), WorkerPod: w.GetWorkerPod(),
					WorkerPodUid: w.GetWorkerPodUid(), NodeName: w.GetNodeName(),
				}
			}
		}
	}
	return &ateapi.Actor{
		Metadata: &ateapi.ResourceMetadata{Atespace: s.Atespace, Name: "session-" + strings.ToLower(ss.ID), Uid: ss.actorUID},
		Status:   st,
	}
}

func (s *Server) pageSize(limit int32) int {
	switch {
	case s.PageSize > 0:
		return s.PageSize
	case limit > 0:
		return int(limit)
	}
	return 50
}

// ---- sessions ----

type sessionSvc struct {
	apiv1.UnimplementedSessionServiceServer
	s *Server
}

func (g *sessionSvc) proto(ss *session) *apiv1.Session {
	state := apiv1.RuntimeState_RUNTIME_STATE_READY
	if ss.Deleted {
		state = apiv1.RuntimeState_RUNTIME_STATE_DELETED
	}
	var failure *apiv1.Failure
	if ss.crashed != nil && !ss.Deleted {
		state, failure = apiv1.RuntimeState_RUNTIME_STATE_FAILED, &apiv1.Failure{Reason: "RuntimeCrashed", Message: ss.crashed.message}
	}
	return &apiv1.Session{
		Failure: failure,
		Id:      ss.ID, ContextId: ss.ID, Name: ss.Name, Creator: ss.Creator, State: state,
		Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE,
		Agent:     &apiv1.AgentProvenance{Ref: &apiv1.ResourceReference{Namespace: ss.Agent.Namespace, Name: ss.Agent.Name}},
		CreatedAt: timestamppb.New(ss.createdAt), UpdatedAt: timestamppb.New(ss.updatedAt),
	}
}

func (g *sessionSvc) live(id string) (*session, error) {
	ss := g.s.sessions[id]
	if _, err := uuid.Parse(id); err != nil {
		return nil, status.Error(codes.InvalidArgument, "session_id must be a uuid")
	}
	if ss == nil || ss.Deleted {
		return nil, status.Error(codes.NotFound, "session not found")
	}
	return ss, nil
}

// CreateSession follows kagent: a repeated request id returns the session when the agent is the
// same, AlreadyExists when it is another, FailedPrecondition when the session was deleted.
func (g *sessionSvc) CreateSession(_ context.Context, r *apiv1.CreateSessionRequest) (*apiv1.CreateSessionResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	id := r.GetRequestId()
	if id == "" || strings.TrimSpace(id) != id || len(id) > 128 || len(r.GetName()) > 200 {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	agent := kagent.AgentRef{Namespace: r.GetAgent().GetNamespace(), Name: r.GetAgent().GetName()}
	if sid, ok := g.s.requests[id]; ok {
		ss := g.s.sessions[sid]
		switch {
		case ss.Agent != agent:
			return nil, status.Error(codes.AlreadyExists, "request_id was already used for a different Session")
		case ss.Deleted:
			return nil, status.Error(codes.FailedPrecondition, "request_id belongs to a deleted Session")
		}
		return &apiv1.CreateSessionResponse{Session: g.proto(ss)}, nil
	}
	ss := g.s.newSession(agent, r.GetName(), id)
	g.s.requests[id] = ss.ID
	return &apiv1.CreateSessionResponse{Session: g.proto(ss)}, nil
}

func (g *sessionSvc) GetSession(_ context.Context, r *apiv1.GetSessionRequest) (*apiv1.GetSessionResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	ss, err := g.live(r.GetSessionId())
	if err != nil {
		return nil, err
	}
	return &apiv1.GetSessionResponse{Session: g.proto(ss)}, nil
}

func (g *sessionSvc) ListSessions(_ context.Context, r *apiv1.ListSessionsRequest) (*apiv1.ListSessionsResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	from, err := strconv.Atoi(r.GetPage().GetPageToken())
	if r.GetPage().GetPageToken() != "" && err != nil {
		return nil, status.Error(codes.InvalidArgument, "bad page token")
	}
	size := g.s.pageSize(r.GetPage().GetLimit())
	res := &apiv1.ListSessionsResponse{Page: &apiv1.PageResponse{}}
	seen := 0
	for _, id := range g.s.order {
		ss := g.s.sessions[id]
		if ss.Deleted || (!r.GetAllCreators() && ss.Creator != "owner") {
			continue
		}
		if a := r.GetAgent(); a != nil && (ss.Agent.Namespace != a.GetNamespace() || ss.Agent.Name != a.GetName()) {
			continue
		}
		if seen >= from {
			if len(res.Sessions) == size {
				res.Page.NextPageToken = strconv.Itoa(seen)
				break
			}
			res.Sessions = append(res.Sessions, g.proto(ss))
		}
		seen++
	}
	return res, nil
}

func (g *sessionSvc) UpdateSessionName(_ context.Context, r *apiv1.UpdateSessionNameRequest) (*apiv1.UpdateSessionNameResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	ss, err := g.live(r.GetSessionId())
	if err != nil {
		return nil, err
	}
	if len(r.GetName()) > 200 {
		return nil, status.Error(codes.InvalidArgument, "name too long")
	}
	ss.Name = r.GetName()
	ss.updatedAt = g.s.clk.Now()
	return &apiv1.UpdateSessionNameResponse{Session: g.proto(ss)}, nil
}

// RevertSession restores a crashed actor: its unfinished turns fail, the crash is cleared and the
// session changes (updated_at moves). A session that is not crashed is returned unchanged.
func (g *sessionSvc) RevertSession(_ context.Context, r *apiv1.RevertSessionRequest) (*apiv1.RevertSessionResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	ss, err := g.live(r.GetSessionId())
	if err != nil {
		return nil, err
	}
	g.s.reverted = append(g.s.reverted, ss.ID)
	if ss.crashed != nil {
		for _, t := range ss.turns {
			t.end(a2a.TaskStateFailed, "the runtime crashed")
		}
		ss.crashed = nil
		ss.worker = ""
		ss.updatedAt = g.s.clk.Now()
	}
	return &apiv1.RevertSessionResponse{Session: g.proto(ss)}, nil
}

func (g *sessionSvc) DeleteSession(_ context.Context, r *apiv1.DeleteSessionRequest) (*apiv1.DeleteSessionResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	ss, err := g.live(r.GetSessionId())
	if err != nil {
		return nil, err
	}
	if !r.GetForce() {
		for _, t := range ss.turns {
			if t.state == a2a.TaskStateWorking || t.state == a2a.TaskStateSubmitted {
				return nil, status.Error(codes.FailedPrecondition, "session has active turns")
			}
		}
	}
	g.s.deleteLocked(ss)
	return &apiv1.DeleteSessionResponse{Session: g.proto(ss)}, nil
}

// ---- agents ----

type agentSvc struct {
	apiv1.UnimplementedAgentServiceServer
	s *Server
}

func (g *agentSvc) ListAgents(_ context.Context, r *apiv1.ListAgentsRequest) (*apiv1.ListAgentsResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	size := g.s.pageSize(r.GetPage().GetLimit())
	from, _ := strconv.Atoi(r.GetPage().GetPageToken())
	res := &apiv1.ListAgentsResponse{Page: &apiv1.PageResponse{}}
	for i := from; i < len(g.s.agents) && i < from+size; i++ {
		a := g.s.agents[i]
		ready := "False"
		if a.Ready {
			ready = "True"
		}
		inline := map[string]any{"description": a.Description}
		if a.Model != "" {
			inline["modelConfig"] = map[string]any{"name": a.Model}
		}
		spec := map[string]any{"template": map[string]any{"inline": inline}}
		if a.Harness != "" {
			spec["harnessRef"] = map[string]any{"name": a.Harness}
		}
		st := map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": ready, "message": a.Message}}}
		if a.Revision != "" {
			st["latestSuccessfulRevision"] = a.Revision
		}
		if len(a.Warnings) > 0 {
			ws := make([]any, len(a.Warnings))
			for i, w := range a.Warnings {
				ws[i] = w
			}
			st["warnings"] = ws
		}
		val, err := structpb.NewStruct(map[string]any{"spec": spec, "status": st})
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		res.Agents = append(res.Agents, &apiv1.Agent{
			Ref:      &apiv1.ResourceReference{Namespace: a.Ref.Namespace, Name: a.Ref.Name},
			Resource: &apiv1.StructuredObject{ApiVersion: "kagent.dev/v1alpha3", Kind: "Agent", Value: val},
		})
	}
	if from+size < len(g.s.agents) {
		res.Page.NextPageToken = strconv.Itoa(from + size)
	}
	return res, nil
}

// ---- system ----

type systemSvc struct {
	apiv1.UnimplementedSystemServiceServer
	s *Server
}

func (g *systemSvc) GetVersion(context.Context, *apiv1.GetVersionRequest) (*apiv1.GetVersionResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return proto.CloneOf(g.s.version), nil
}

func (g *systemSvc) GetSubstrateSummary(_ context.Context, r *apiv1.GetSubstrateSummaryRequest) (*apiv1.GetSubstrateSummaryResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	res := &apiv1.GetSubstrateSummaryResponse{
		AteApiError: g.s.ateErr, WorkerCount: int64(len(g.s.workers)), ComputedAt: timestamppb.New(g.s.clk.Now()),
	}
	for _, t := range g.s.templates {
		if r.GetAtespace() == "" || t.GetMetadata().GetAtespace() == r.GetAtespace() {
			res.ActorTemplates = append(res.ActorTemplates, proto.CloneOf(t))
		}
	}
	for _, id := range g.s.order {
		if !g.s.sessions[id].Deleted {
			res.ActorCount++
		}
	}
	return res, nil
}

func (g *systemSvc) ListSubstrateWorkers(_ context.Context, r *apiv1.ListSubstrateWorkersRequest) (*apiv1.ListSubstrateWorkersResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	var all []*ateapi.Worker
	for _, w := range g.s.workers {
		if r.GetNamespace() == "" || w.GetWorkerNamespace() == r.GetNamespace() {
			all = append(all, w)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].GetMetadata().GetName() < all[j].GetMetadata().GetName() })
	size := g.s.pageSize(r.GetPage().GetLimit())
	from, _ := strconv.Atoi(r.GetPage().GetPageToken())
	res := &apiv1.ListSubstrateWorkersResponse{AteApiError: g.s.ateErr, Page: &apiv1.PageResponse{}, ComputedAt: timestamppb.New(g.s.clk.Now())}
	for i := from; i < len(all) && i < from+size; i++ {
		res.Workers = append(res.Workers, proto.CloneOf(all[i]))
	}
	if from+size < len(all) {
		res.Page.NextPageToken = strconv.Itoa(from + size)
	}
	return res, nil
}

func (g *systemSvc) ListSubstrateActors(_ context.Context, r *apiv1.ListSubstrateActorsRequest) (*apiv1.ListSubstrateActorsResponse, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	var all []*ateapi.Actor
	for _, id := range g.s.order {
		ss := g.s.sessions[id]
		if ss.Deleted || (r.GetAtespace() != "" && r.GetAtespace() != g.s.Atespace) {
			continue
		}
		all = append(all, g.s.actorLocked(ss))
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].GetMetadata().GetName() < all[j].GetMetadata().GetName() })
	size := g.s.pageSize(r.GetPage().GetLimit())
	from, _ := strconv.Atoi(r.GetPage().GetPageToken())
	res := &apiv1.ListSubstrateActorsResponse{AteApiError: g.s.ateErr, Page: &apiv1.PageResponse{}, ComputedAt: timestamppb.New(g.s.clk.Now())}
	for i := from; i < len(all) && i < from+size; i++ {
		res.Actors = append(res.Actors, all[i])
	}
	if from+size < len(all) {
		res.Page.NextPageToken = strconv.Itoa(from + size)
	}
	return res, nil
}
