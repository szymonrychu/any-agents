// Package runs serves contract.Runs and contract.Queue over internal/queue: runs, the queue with its
// wait reasons, and the quotas. New returns a *Service that implements both interfaces.
//
// It has no loop of its own: the dispatcher is internal/queue's and runs under the leader (see
// internal/app). Purge is called by the retention loop.
package runs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/lineage"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/rooms"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/ttl"
)

// Options configure New.
type Options struct {
	Queue *queue.Service
	Pool  *pgxpool.Pool
	Clock *store.Clock
	// Mask hides secrets in text that came from outside before it is shown.
	Mask func(string) string
	// Slots reports the slot use per worker pool for the queue state; nil, or an error, shows none.
	Slots func(ctx context.Context) ([]contract.PoolSlots, error)
	// Agents are the agents a run may be for; Starts says which agent may start which ("*" for all).
	Agents      map[string]bool
	Starts      map[string][]string
	StartsDepth int
	// Reads says which agents an agent may also read the runs of, as Starts does for starting.
	Reads     map[string][]string
	ProjectOf func(agent string) string
	CanWrite  func(agent, project string) bool
	// CanBindGlobal says whether a global agent may have a run bound to the project global.
	CanBindGlobal func(agent string) bool
	// CrossRead says which global agents read every project once their session is bound to global.
	CrossRead func(agent string) bool
	// Fanout lists the agents that may call run_fanout.
	Fanout []string
	// Rooms makes a run that an agent starts join the any-messages room of its parent.
	Rooms bool
}

// Service implements contract.Runs and contract.Queue.
type Service struct {
	o          Options
	queueEvent ttl.Cache[contract.QueueState]
}

var (
	_ contract.Runs  = (*Service)(nil)
	_ contract.Queue = (*Service)(nil)
)

// New returns the service. Queue, Pool and Mask are required.
func New(o Options) *Service {
	if o.Queue == nil || o.Pool == nil || o.Mask == nil {
		panic("runs: Queue, Pool and Mask are required")
	}
	s := &Service{o: o}
	s.queueEvent.TTL = time.Second
	return s
}

// DB is the database the service reads.
func (s *Service) DB() *pgxpool.Pool { return s.o.Pool }

// Purge removes what is past its retention: events, audit rows, idempotency keys (24 h), visits, quotas.
func (s *Service) Purge(ctx context.Context, r store.Retention) (store.Purged, error) {
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return store.Purged{}, err
	}
	return store.Purge(ctx, s.o.Pool, now, r)
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, queue.ErrNotFound):
		return ops.NotFound("run not found")
	case errors.Is(err, queue.ErrConflict):
		return ops.Conflict(err.Error(), nil)
	case errors.Is(err, queue.ErrInvalid):
		return ops.Invalid("%s", err.Error())
	}
	return err
}

func runID(id string) (int64, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		return 0, ops.NotFound("run not found")
	}
	return n, nil
}

func agentRef(s string) contract.AgentRef {
	ns, name, _ := strings.Cut(s, "/")
	return contract.AgentRef{Namespace: ns, Name: name}
}

func agentString(a contract.AgentRef) string { return a.Namespace + "/" + a.Name }

// ActorOfSubject tells the kind of an actor from the subject a run keeps.
func ActorOfSubject(subject string) contract.Actor {
	kind := ops.ActorPerson
	switch prefix, _, _ := strings.Cut(subject, ":"); {
	case subject == store.System.Subject || prefix == "webhook" || prefix == "schedule":
		kind = ops.ActorSystem
	case prefix == "session":
		kind = ops.ActorAgent
	}
	return contract.Actor{Subject: subject, Name: subject, Kind: kind}
}

// ToRun converts a stored run to the contract; text that can hold a secret goes through mask.
func ToRun(r queue.Run, mask func(string) string) contract.Run {
	out := contract.Run{
		ID: strconv.FormatInt(r.ID, 10), Title: mask(r.Title), Agent: agentRef(r.Agent), Source: contract.RunSource(r.Source), SourceRef: r.SourceRef,
		State: contract.RunState(r.State), Priority: r.Priority, GroupKey: r.GroupKey, Project: r.Project, ProjectID: r.ProjectID, Prompt: mask(r.Prompt),
		SessionID: r.SessionID, ParentSessionID: r.ParentSessionID, ContinueSessionID: r.ContinueSessionID, Attempt: r.Attempt, MaxAttempts: r.MaxAttempts,
		CreatedBy: ActorOfSubject(r.CreatedBy), CreatedAt: r.CreatedAt, QueuedAt: r.QueuedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		CancelRequestedAt: r.CancelRequestedAt, EventCount: r.EventCount,
	}
	if out.Project == "" {
		out.Project = r.Source
	}
	if r.ParentRunID != nil {
		out.ParentRunID = strconv.FormatInt(*r.ParentRunID, 10)
	}
	if w := r.WaitReason; w != nil {
		out.WaitReason = waitReason(*w, mask)
	}
	if o := r.Outcome; o != nil {
		out.Outcome = &contract.Outcome{Code: o.Code, Message: mask(o.Message), Cause: contract.Cause(o.Cause)}
	}
	return out
}

func waitReason(w queue.WaitReason, mask func(string) string) *contract.WaitReason {
	out := &contract.WaitReason{Code: contract.WaitCode(w.Code), Message: mask(w.Message), Since: w.Since, Until: w.Until}
	if len(w.Details) > 0 {
		_ = json.Unmarshal(w.Details, &out.Details)
		if text, ok := out.Details["last_refusal"].(string); ok {
			out.Details["last_refusal"] = mask(text)
		}
	}
	return out
}

func (s *Service) toRun(r queue.Run) contract.Run { return ToRun(r, s.o.Mask) }

// RunList implements contract.Runs.
func (s *Service) RunList(ctx context.Context, in contract.RunListIn) (ops.List[contract.Run], error) {
	pin, err := lineage.ReadProject(ctx, s.o.Pool, s.o.ProjectOf, s.o.CrossRead, in.ProjectID)
	if err != nil {
		return ops.List[contract.Run]{}, err
	}
	f := queue.ListFilter{Agent: in.Agent, GroupKey: in.GroupKey, Source: string(in.Source), SourceRef: in.SourceRef, SessionID: in.SessionID, ContinueSessionID: in.ContinueSessionID,
		Since: in.Since, Limit: in.Limit.Or(0), Cursor: in.Cursor, ProjectID: pin}
	if in.State != "" {
		f.States = []queue.State{queue.State(in.State)}
	}
	scope, err := lineage.Of(ctx, s.o.Pool, s.o.Reads, s.o.ProjectOf, s.o.CrossRead)
	if err != nil {
		return ops.List[contract.Run]{}, err
	}
	if !scope.All {
		f.Within = append([]string{}, scope.IDs...)
	}
	page, err := s.o.Queue.List(ctx, f)
	if err != nil {
		return ops.List[contract.Run]{}, mapErr(err)
	}
	out := ops.List[contract.Run]{NextCursor: page.Next}
	for _, r := range page.Runs {
		out.Items = append(out.Items, s.toRun(r))
	}
	return out, s.link(ctx, out.Items)
}

// link names the open approval of each run that waits for a person.
func (s *Service) link(ctx context.Context, list []contract.Run) error {
	waiting := map[string]int{}
	ids := []int64{}
	for i, r := range list {
		if r.State == contract.RunWaitingApproval || r.State == contract.RunWaitingInput {
			id, _ := strconv.ParseInt(r.ID, 10, 64)
			waiting[r.ID], ids = i, append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := store.Many[struct {
		RunID string `db:"run_id"`
		ID    string `db:"id"`
	}](ctx, s.o.Pool, `SELECT run_id::text AS run_id, max(id)::text AS id FROM approvals
		WHERE state = 'pending' AND kind IN ('tool', 'question') AND run_id = ANY($1) GROUP BY run_id`, ids)
	for _, r := range rows {
		list[waiting[r.RunID]].ApprovalID = r.ID
	}
	return err
}

// RunGet implements contract.Runs.
func (s *Service) RunGet(ctx context.Context, in contract.RunIDIn) (contract.RunDetail, error) {
	id, err := runID(in.ID)
	if err != nil {
		return contract.RunDetail{}, err
	}
	r, err := s.o.Queue.Get(ctx, id)
	if err != nil {
		return contract.RunDetail{}, mapErr(err)
	}
	scope, err := lineage.Of(ctx, s.o.Pool, s.o.Reads, s.o.ProjectOf, s.o.CrossRead)
	if err != nil {
		return contract.RunDetail{}, err
	}
	if !scope.Has(r.SessionID) && !scope.Has(r.ParentSessionID) {
		return contract.RunDetail{}, ops.NotFound("run not found")
	}
	pin, err := lineage.ReadProject(ctx, s.o.Pool, s.o.ProjectOf, s.o.CrossRead, "")
	if err != nil {
		return contract.RunDetail{}, err
	}
	statusOnly := pin == config.GlobalProject
	if statusOnly {
		actor, _ := ops.ActorFrom(ctx)
		if own, _ := signin.SessionOf(actor); r.ParentSessionID != own {
			return contract.RunDetail{}, ops.NotFound("run not found")
		}
	} else if pin != "" && r.ProjectID != pin {
		return contract.RunDetail{}, ops.NotFound("run not found")
	}
	one := []contract.Run{s.toRun(r)}
	if err := s.link(ctx, one); err != nil {
		return contract.RunDetail{}, err
	}
	if statusOnly {
		one[0].Prompt, one[0].Title = "", ""
	}
	d := contract.RunDetail{Run: one[0]}
	attempts, err := s.o.Queue.Attempts(ctx, id)
	if err != nil {
		return d, err
	}
	for _, a := range attempts {
		if statusOnly {
			a.Detail = ""
		}
		d.Attempts = append(d.Attempts, contract.Attempt{Number: a.Number, Kind: contract.AttemptKind(a.Kind), SessionID: a.SessionID, TurnID: a.TurnID,
			StartedAt: startedOr(a), EndedAt: a.EndedAt, EndReason: a.EndReason, Cause: contract.Cause(a.Cause), Detail: s.o.Mask(a.Detail)})
	}
	if statusOnly {
		return d, nil
	}
	if d.Deliveries, err = s.deliveries(ctx, r); err != nil {
		return d, err
	}
	quotas, err := s.quotas(ctx, "")
	if err != nil {
		return d, err
	}
	for _, q := range quotas {
		if q.Agent != nil && agentString(*q.Agent) == r.Agent && q.group == r.GroupKey && q.Limit > 0 {
			d.Quota = append(d.Quota, q.Quota)
		}
	}
	return d, nil
}

func startedOr(a queue.Attempt) time.Time {
	if a.StartedAt != nil {
		return *a.StartedAt
	}
	return time.Time{}
}

type deliveryRow struct {
	ID         int64     `db:"id"`
	Webhook    string    `db:"webhook"`
	Event      string    `db:"event"`
	Outcome    string    `db:"outcome"`
	Reason     string    `db:"reason"`
	ReceivedAt time.Time `db:"received_at"`
}

func (s *Service) deliveries(ctx context.Context, r queue.Run) ([]contract.Delivery, error) {
	rows, err := store.Many[deliveryRow](ctx, s.o.Pool, `SELECT d.id, d.webhook, d.event, d.outcome, d.reason, d.received_at FROM deliveries d
		WHERE d.id IN (SELECT delivery_id FROM run_events WHERE run_id = $1 AND delivery_id IS NOT NULL) ORDER BY d.id`, r.ID)
	if err != nil {
		return nil, err
	}
	var out []contract.Delivery
	for _, d := range rows {
		out = append(out, contract.Delivery{ID: strconv.FormatInt(d.ID, 10), Webhook: d.Webhook, ReceivedAt: d.ReceivedAt, Event: s.o.Mask(d.Event),
			Outcome: contract.DeliveryOutcome(d.Outcome), Reason: s.o.Mask(d.Reason), GroupKey: r.GroupKey, RunID: strconv.FormatInt(r.ID, 10)})
	}
	return out, nil
}

func idemKey(actor ops.Actor, key string) string {
	if key == "" {
		return ""
	}
	return "run:" + actor.Subject + ":" + key
}

func firstLine(s string, n int) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// RunCreate implements contract.Runs.
func (s *Service) RunCreate(ctx context.Context, in contract.RunCreateIn) (contract.Run, error) {
	actor, _ := ops.ActorFrom(ctx)
	if _, err := kagent.ParseAgentRef(agentString(in.Agent)); err != nil {
		return contract.Run{}, ops.Invalid("agent must be a namespace and a name, as Kubernetes names them")
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return contract.Run{}, ops.Invalid("prompt must not be empty")
	}
	if !s.o.Agents[agentString(in.Agent)] {
		return contract.Run{}, ops.Invalid("%s is not one of the agents of the service", agentString(in.Agent))
	}
	projectID, err := s.bind(in)
	if err != nil {
		return contract.Run{}, err
	}
	if err := s.checkStart(ctx, actor, in.Agent, projectID, &in.ParentSessionID); err != nil {
		return contract.Run{}, err
	}
	source := contract.SourceManual
	if in.ParentSessionID != "" {
		source = contract.SourceSession
	}
	in2 := queue.EnqueueInput{
		IdempotencyKey: idemKey(actor, in.IdempotencyKey), Title: in.Title, Agent: agentString(in.Agent), Source: string(source), SourceRef: actor.Subject,
		Prompt: in.Prompt, Project: in.Project, ProjectID: projectID, Priority: in.Priority, ParentSessionID: in.ParentSessionID,
	}
	if in2.Title == "" {
		in2.Title = firstLine(in.Prompt, 80)
	}
	if !in.NotBefore.IsZero() {
		in2.NotBefore = &in.NotBefore
	}
	return s.enqueue(ctx, actor, in2)
}

// RunFanout implements contract.Runs: the caller's own agent, bound to one project, as a child of the calling session.
func (s *Service) RunFanout(ctx context.Context, in contract.RunFanoutIn) (contract.Run, error) {
	actor, _ := ops.ActorFrom(ctx)
	caller := signin.AgentOf(actor)
	if actor.Kind != ops.ActorAgent || !slices.Contains(s.o.Fanout, caller) {
		return contract.Run{}, ops.Forbidden("this agent may not fan out: list it in %sAGENT_FANOUT", brand.EnvPrefix)
	}
	bound, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, "")
	if err != nil {
		return contract.Run{}, err
	}
	if bound != config.GlobalProject {
		return contract.Run{}, ops.Forbidden("this session is bound to the project %s: only a session bound to global fans out", bound)
	}
	if in.ProjectID == config.GlobalProject || s.o.CanWrite == nil || !s.o.CanWrite(caller, in.ProjectID) {
		return contract.Run{}, ops.Forbidden("%s holds no write grant on the project %s", caller, in.ProjectID)
	}
	if in.Since.IsZero() {
		return contract.Run{}, ops.Invalid("since is required")
	}
	session, _ := signin.SessionOf(actor)
	prompt := fmt.Sprintf("Dream run for project %s, sessions since %s. Follow your ROLE prompt.", in.ProjectID, in.Since.UTC().Format(time.RFC3339))
	return s.enqueue(ctx, actor, queue.EnqueueInput{
		IdempotencyKey: "fanout:" + session + ":" + in.ProjectID, Title: firstLine(prompt, 80), Agent: caller, Source: string(contract.SourceSession), SourceRef: actor.Subject,
		Prompt: prompt, ProjectID: in.ProjectID, ParentSessionID: session,
	})
}

func (s *Service) enqueue(ctx context.Context, actor ops.Actor, in queue.EnqueueInput) (contract.Run, error) {
	var res queue.EnqueueResult
	var room string
	err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		var err error
		if res, err = s.o.Queue.EnqueueTx(ctx, tx, store.ActorOf(actor), in); err != nil {
			return err
		}
		if s.o.Rooms && actor.Kind == ops.ActorAgent && in.ParentSessionID != "" {
			room, err = s.roomOf(ctx, tx, res, in.ParentSessionID)
		}
		return err
	})
	if err != nil {
		return contract.Run{}, mapErr(err)
	}
	s.o.Queue.Notify(ctx)
	if res.Duplicate && (res.Run.Agent != in.Agent || !strings.HasPrefix(in.Prompt, res.Run.Prompt) || res.Run.Project != in.Project || (in.ProjectID != "" && res.Run.ProjectID != in.ProjectID)) {
		return contract.Run{}, ops.Conflict("this idempotency_key was used before with other input", nil)
	}
	out := s.toRun(res.Run)
	out.Room = room
	return out, nil
}

// roomOf puts a new run into the room of its parent, under a savepoint: a failure is logged and never fails the run.
func (s *Service) roomOf(ctx context.Context, tx pgx.Tx, res queue.EnqueueResult, parent string) (string, error) {
	if res.Duplicate {
		return rooms.RoomOfRun(ctx, tx, res.Run.ID)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return "", err
	}
	room, err := rooms.Allocate(ctx, sp, parent, res.Run.ID, "")
	if err != nil {
		slog.WarnContext(ctx, "run_create: the room of the run is left to the reconciler", "run", res.Run.ID, "err", err)
		return "", sp.Rollback(ctx)
	}
	return room.Name, sp.Commit(ctx)
}

func (s *Service) bind(in contract.RunCreateIn) (string, error) {
	agent := agentString(in.Agent)
	if s.o.ProjectOf == nil {
		return "", nil
	}
	own := s.o.ProjectOf(agent)
	if own != config.GlobalProject {
		if in.ProjectID != "" && in.ProjectID != own {
			return "", ops.Invalid("%s belongs to the project %s: its runs cannot be bound to another", agent, own)
		}
		return "", nil
	}
	if in.ProjectID == "" {
		return "", ops.Invalid("%s is a global agent: project_id says which project the run is bound to", agent)
	}
	if in.ProjectID == config.GlobalProject {
		if s.o.CanBindGlobal == nil || !s.o.CanBindGlobal(agent) {
			return "", ops.Forbidden("%s holds no grant on every project: it cannot be bound to global", agent)
		}
		return in.ProjectID, nil
	}
	if s.o.CanWrite == nil || !s.o.CanWrite(agent, in.ProjectID) {
		return "", ops.Forbidden("%s holds no write grant on the project %s", agent, in.ProjectID)
	}
	return in.ProjectID, nil
}

func (s *Service) checkStart(ctx context.Context, actor ops.Actor, target contract.AgentRef, targetProject string, parent *string) error {
	if actor.Kind != ops.ActorAgent {
		return nil
	}
	if cross, err := lineage.CrossReads(ctx, s.o.Pool, s.o.CrossRead); err != nil {
		return err
	} else if cross {
		return ops.Forbidden("a session that reads every project starts and sends nothing")
	}
	if !slices.ContainsFunc(s.o.Starts[signin.AgentOf(actor)], func(a string) bool { return a == "*" || a == agentString(target) }) {
		return ops.Forbidden("this agent may not start %s: list it in %sAGENT_STARTS", agentString(target), brand.EnvPrefix)
	}
	if s.o.ProjectOf != nil {
		if targetProject == "" {
			targetProject = s.o.ProjectOf(agentString(target))
		}
		bound, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, "")
		if err != nil {
			return err
		}
		if bound != targetProject && bound != config.GlobalProject {
			return ops.Forbidden("this session is bound to the project %s: it may not start %s in %s", bound, agentString(target), targetProject)
		}
		if caller := signin.AgentOf(actor); s.o.ProjectOf(caller) == config.GlobalProject && (s.o.CanWrite == nil || !s.o.CanWrite(caller, targetProject)) {
			return ops.Forbidden("%s holds no write grant on the project %s", caller, targetProject)
		}
	}
	own, _ := signin.SessionOf(actor)
	depth, err := lineage.Depth(ctx, s.o.Pool, own)
	if err != nil {
		return err
	}
	if depth >= s.o.StartsDepth {
		return ops.Forbidden("this agent is %d agents deep: %sAGENT_STARTS_DEPTH ends the chain", depth, brand.EnvPrefix)
	}
	*parent = own
	return nil
}

// RunCancel implements contract.Runs.
func (s *Service) RunCancel(ctx context.Context, in contract.RunCancelIn) (contract.Run, error) {
	id, err := runID(in.ID)
	if err != nil {
		return contract.Run{}, err
	}
	r, err := s.o.Queue.Cancel(ctx, store.ActorFrom(ctx), id)
	return s.toRun(r), mapErr(err)
}

// RunRetry implements contract.Runs.
func (s *Service) RunRetry(ctx context.Context, in contract.RunCancelIn) (contract.Run, error) {
	id, err := runID(in.ID)
	if err != nil {
		return contract.Run{}, err
	}
	r, err := s.o.Queue.Retry(ctx, store.ActorFrom(ctx), id)
	return s.toRun(r), mapErr(err)
}

// RunRelease implements contract.Runs.
func (s *Service) RunRelease(ctx context.Context, in contract.RunCancelIn) (contract.Run, error) {
	id, err := runID(in.ID)
	if err != nil {
		return contract.Run{}, err
	}
	r, err := s.o.Queue.Release(ctx, store.ActorFrom(ctx), id)
	return s.toRun(r), mapErr(err)
}

// RunMove implements contract.Runs.
func (s *Service) RunMove(ctx context.Context, in contract.RunMoveIn) (contract.Run, error) {
	id, err := runID(in.ID)
	if err != nil {
		return contract.Run{}, err
	}
	r, err := s.o.Queue.SetPriority(ctx, store.ActorFrom(ctx), id, in.Priority)
	return s.toRun(r), mapErr(err)
}

// QueueGet implements contract.Queue.
func (s *Service) QueueGet(ctx context.Context, in contract.QueueGetIn) (contract.QueueState, error) {
	project, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, in.ProjectID)
	if err != nil {
		return contract.QueueState{}, err
	}
	return s.queueState(ctx, project)
}

func (s *Service) queueState(ctx context.Context, project string) (contract.QueueState, error) {
	snap, err := s.o.Queue.Snapshot(ctx, project)
	if err != nil {
		return contract.QueueState{}, err
	}
	pauses, err := s.o.Queue.Pauses(ctx)
	if err != nil {
		return contract.QueueState{}, err
	}
	st := contract.QueueState{Counts: map[string]int{}}
	for state, n := range snap.Counts {
		st.Counts[string(state)] = n
	}
	for _, p := range pauses {
		if p.Agent == "" {
			st.Paused, st.PauseReason = true, s.o.Mask(p.Reason)
			continue
		}
		if s.inProject(p.Agent, project) {
			st.PausedAgents = append(st.PausedAgents, agentRef(p.Agent))
		}
	}
	for _, w := range snap.Waiting {
		item := contract.QueueItem{Position: w.Position, RunID: strconv.FormatInt(w.RunID, 10), Title: s.o.Mask(w.Title), Agent: agentRef(w.Agent),
			Priority: w.Priority, QueuedAt: w.QueuedAt, ContinueSessionID: w.ContinueSessionID}
		if w.Reason != nil {
			item.WaitReason = waitReason(*w.Reason, s.o.Mask)
		}
		st.Waiting = append(st.Waiting, item)
	}
	if s.o.Slots != nil {
		if slots, err := s.o.Slots(ctx); err == nil {
			st.Slots = slots
		}
	}
	return st, nil
}

func pauseAgent(a *contract.AgentRef) (string, error) {
	if a == nil {
		return "", nil
	}
	if _, err := kagent.ParseAgentRef(agentString(*a)); err != nil {
		return "", ops.Invalid("agent must be a namespace and a name, as Kubernetes names them")
	}
	return agentString(*a), nil
}

// QueuePause implements contract.Queue.
func (s *Service) QueuePause(ctx context.Context, in contract.QueuePauseIn) (contract.QueueState, error) {
	agent, err := pauseAgent(in.Agent)
	if err != nil {
		return contract.QueueState{}, err
	}
	if err := s.o.Queue.Pause(ctx, store.ActorFrom(ctx), agent, in.Reason); err != nil {
		return contract.QueueState{}, mapErr(err)
	}
	return s.queueState(ctx, "")
}

// QueueResume implements contract.Queue.
func (s *Service) QueueResume(ctx context.Context, in contract.QueueResumeIn) (contract.QueueState, error) {
	agent, err := pauseAgent(in.Agent)
	if err != nil {
		return contract.QueueState{}, err
	}
	if err := s.o.Queue.Resume(ctx, store.ActorFrom(ctx), agent); err != nil {
		return contract.QueueState{}, mapErr(err)
	}
	return s.queueState(ctx, "")
}

// QueueClear implements contract.Queue.
func (s *Service) QueueClear(ctx context.Context, in contract.QueueClearIn) (contract.QueueClearOut, error) {
	states := make([]queue.State, len(in.States))
	for i, st := range in.States {
		states[i] = queue.State(st)
	}
	res, err := s.o.Queue.Clear(ctx, store.ActorFrom(ctx), queue.ClearFilter{States: states, SessionID: in.SessionID})
	return contract.QueueClearOut{Cancelled: res.Cancelled, CancelRequested: res.CancelRequested}, mapErr(err)
}

// QuotaKey is the key of the quota of one group of one agent: opaque and safe in a path.
func QuotaKey(agent, group string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(agent + "\n" + group))
}

func splitQuotaKey(key string) (agent, group string, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(key)
	agent, group, ok := strings.Cut(string(raw), "\n")
	if err != nil || !ok || agent == "" {
		return "", "", ops.Invalid("quota key is not one this service gave out")
	}
	return agent, group, nil
}

type quotaRow struct {
	contract.Quota
	group string
}

// windowText writes a window as 24h, not 24h0m0s.
func windowText(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

func (s *Service) toQuota(u queue.QuotaUsage) quotaRow {
	q := contract.Quota{Key: QuotaKey(u.Agent, u.GroupKey), Group: u.GroupKey, Window: windowText(u.Window), Limit: u.Limit, Unlimited: u.Limit == 0, Used: u.Used, Exhausted: u.Exhausted}
	a := agentRef(u.Agent)
	q.Agent = &a
	if u.ResetsAt != nil {
		q.ResetsAt = *u.ResetsAt
	}
	return quotaRow{Quota: q, group: u.GroupKey}
}

func (s *Service) inProject(agent, project string) bool {
	return project == "" || s.o.ProjectOf == nil || s.o.ProjectOf(agent) == project
}

func (s *Service) quotas(ctx context.Context, project string) ([]quotaRow, error) {
	usage, err := s.o.Queue.Quotas(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]quotaRow, 0, len(usage))
	for _, u := range usage {
		if s.inProject(u.Agent, project) {
			out = append(out, s.toQuota(u))
		}
	}
	return out, nil
}

// Exhausted lists the quotas that are used up, for the dashboard.
func (s *Service) Exhausted(ctx context.Context, project string) ([]contract.Quota, error) {
	rows, err := s.quotas(ctx, project)
	if err != nil {
		return nil, err
	}
	out := []contract.Quota{}
	for _, r := range rows {
		if r.Exhausted {
			out = append(out, r.Quota)
		}
	}
	return out, nil
}

// QuotaList implements contract.Queue.
func (s *Service) QuotaList(ctx context.Context, in contract.QuotaListIn) (ops.List[contract.Quota], error) {
	project, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, in.ProjectID)
	if err != nil {
		return ops.List[contract.Quota]{}, err
	}
	rows, err := s.quotas(ctx, project)
	if err != nil {
		return ops.List[contract.Quota]{}, err
	}
	from := 0
	if in.Cursor != "" {
		raw, derr := base64.RawURLEncoding.DecodeString(in.Cursor)
		n, aerr := strconv.Atoi(string(raw))
		if derr != nil || aerr != nil || n < 0 {
			return ops.List[contract.Quota]{}, ops.Invalid("cursor is not one this service gave out")
		}
		from = n
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	out := ops.List[contract.Quota]{}
	for i := from; i < len(rows) && i < from+limit; i++ {
		out.Items = append(out.Items, rows[i].Quota)
	}
	if from+limit < len(rows) {
		out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(from + limit)))
	}
	return out, nil
}

// QuotaReset implements contract.Queue.
func (s *Service) QuotaReset(ctx context.Context, in contract.QuotaResetIn) (contract.Quota, error) {
	agent, group, err := splitQuotaKey(in.Key)
	if err != nil {
		return contract.Quota{}, err
	}
	n, err := s.o.Queue.ResetQuota(ctx, store.ActorFrom(ctx), agent, group)
	if err != nil {
		return contract.Quota{}, mapErr(err)
	}
	pol := s.o.Queue.Policy()
	limit, window := pol.Quotas[agent].Max, pol.Quotas[agent].Window
	if n == 0 && limit == 0 {
		return contract.Quota{}, ops.NotFound("no quota usage under this key")
	}
	if window == 0 {
		window = 24 * time.Hour
	}
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return contract.Quota{}, err
	}
	a := agentRef(agent)
	return contract.Quota{Key: in.Key, Agent: &a, Group: group, Window: windowText(window), Limit: limit, Unlimited: limit == 0, ResetsAt: now.Add(window)}, nil
}

// Rewrite turns the payload of a stored run or queue event into the contract's: the queue writes its
// own types, the streams and event_list show the contract's.
func (s *Service) Rewrite(ctx context.Context, e store.Event) (json.RawMessage, error) {
	switch {
	case strings.HasPrefix(e.Type, "run."):
		var r queue.Run
		if err := json.Unmarshal(e.Data, &r); err != nil {
			return nil, fmt.Errorf("event %d: %w", e.ID, err)
		}
		return json.Marshal(s.toRun(r))
	case e.Type == "queue.updated":
		// Every client of the stream asks for it: one value per second serves them all.
		st, err := s.queueEvent.Get(ctx, func(ctx context.Context) (contract.QueueState, error) { return s.queueState(ctx, "") })
		if err != nil {
			return nil, events.Transient(err) // the state of the queue could not be read: the event is fine
		}
		return json.Marshal(st)
	}
	return e.Data, nil
}
