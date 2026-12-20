// Package system serves contract.System: the service info, the caller, the dashboard, what waits
// for a person, the audit trail and event_list.
package system

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/runs"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
)

// EventLister serves event_list.
type EventLister interface {
	List(ctx context.Context, in contract.EventListIn) (ops.List[contract.Event], error)
}

// Options configure New.
type Options struct {
	Pool   *pgxpool.Pool
	Queue  *queue.Service
	Runs   *runs.Service
	Kagent *kagent.Client
	// Capacity gives the pools for the dashboard.
	Capacity *kagent.CapacitySource
	Events   EventLister
	Mask     func(string) string
	// Operations lists the registered operations; it is read when a call comes, because the
	// registry is built after the services.
	Operations func() []*ops.Operation
	// Leader says whether some replica holds the lock of the leader.
	Leader func(context.Context) (bool, error)
	// BeatMaxAge is how old the last round of a loop may be before it counts as stuck (30 s).
	BeatMaxAge     time.Duration
	Clock          *store.Clock
	Alerts         bool
	Configured     config.Upstreams
	Upstreams      func(context.Context) []contract.Health
	Prices         map[string]config.Price
	ProjectOf      func(agent string) string
	SessionProject func(ctx context.Context, id string) (string, error)
}

// Service implements contract.System.
type Service struct{ o Options }

var _ contract.System = (*Service)(nil)

// New returns the service. Everything but BeatMaxAge is required.
func New(o Options) *Service {
	if o.Pool == nil || o.Queue == nil || o.Runs == nil || o.Kagent == nil || o.Capacity == nil || o.Events == nil || o.Mask == nil ||
		o.Operations == nil || o.Leader == nil || o.Clock == nil {
		panic("system: Pool, Queue, Runs, Kagent, Capacity, Events, Mask, Operations, Leader and Clock are required")
	}
	if o.BeatMaxAge <= 0 {
		o.BeatMaxAge = 30 * time.Second
	}
	return &Service{o: o}
}

// SystemGet implements contract.System.
func (s *Service) SystemGet(ctx context.Context, _ contract.None) (contract.SystemInfo, error) {
	info := contract.SystemInfo{Name: brand.Name, Version: brand.Version,
		Features: map[string]bool{"runs": true, "queue": true, "sessions": true, "events": true, "matrix": s.o.Alerts, "alerts": s.o.Alerts},
		Modules:  modules(s.o.Configured)}
	if v, err := s.o.Kagent.Version(ctx); err == nil {
		down, err := reach.DownSince(ctx, s.o.Pool)
		if err != nil {
			return info, err
		}
		info.Kagent = contract.KagentInfo{Version: v.Version, Reachable: down == nil}
	}
	return info, nil
}

func modules(u config.Upstreams) []contract.Module {
	return []contract.Module{
		{ID: contract.ModuleRAG, Title: "RAG", Status: nativeWhen(u.RAG)},
		{ID: contract.ModuleSkills, Title: "Skills", Status: nativeWhen(u.Skills)},
		{ID: contract.ModulePlugins, Title: "Plugins", Status: contract.ModuleNative},
		{ID: contract.ModuleSpecs, Title: "Specs", Status: nativeWhen(u.SDD)},
		{ID: contract.ModuleMessages, Title: "Messages", Status: nativeWhen(u.Messages)},
	}
}

func nativeWhen(upstream string) contract.ModuleStatus {
	if upstream == "" {
		return contract.ModulePlaceholder
	}
	return contract.ModuleNative
}

func actorOf(ctx context.Context) (ops.Actor, error) {
	a, ok := ops.ActorFrom(ctx)
	if !ok {
		return ops.Actor{}, ops.Unauthenticated("no identity")
	}
	return a, nil
}

// MeGet implements contract.System: the caller, with the operations its roles allow.
func (s *Service) MeGet(ctx context.Context, _ contract.None) (contract.Me, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return contract.Me{}, err
	}
	me := contract.Me{Actor: contract.Actor{Subject: a.Subject, Name: a.Name, Kind: a.Kind, Via: a.Via}, Roles: a.Roles, Operations: []string{}}
	if me.Roles == nil {
		me.Roles = []ops.Role{}
	}
	for _, op := range s.o.Operations() {
		if a.Allows(op.Op) {
			me.Operations = append(me.Operations, op.Name)
		}
	}
	if id, ok := signin.SessionOf(a); ok && s.o.SessionProject != nil {
		project, err := s.o.SessionProject(ctx, id)
		if err != nil {
			return me, err
		}
		me.ProjectID = project
	}
	if at, err := s.lastVisit(ctx, a.Subject); err != nil {
		return me, err
	} else if !at.IsZero() {
		me.LastVisitAt = &at
	}
	return me, nil
}

func (s *Service) lastVisit(ctx context.Context, subject string) (time.Time, error) {
	var at *time.Time
	if err := s.o.Pool.QueryRow(ctx, "SELECT max(at) FROM visits WHERE subject = $1 AND kind = 'visit'", subject).Scan(&at); err != nil {
		return time.Time{}, err
	}
	if at == nil {
		return time.Time{}, nil
	}
	return *at, nil
}

// VisitMark implements contract.System: the last visit never moves back and never into the future.
func (s *Service) VisitMark(ctx context.Context, in contract.VisitMarkIn) (contract.Visit, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return contract.Visit{}, err
	}
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return contract.Visit{}, err
	}
	at := in.At
	if at.IsZero() || at.After(now) {
		at = now
	}
	if _, err := s.o.Pool.Exec(ctx, "INSERT INTO visits (at, subject, kind) VALUES ($1, $2, 'visit')", at, a.Subject); err != nil {
		return contract.Visit{}, err
	}
	last, err := s.lastVisit(ctx, a.Subject)
	return contract.Visit{LastVisitAt: last}, err
}

// attentionWindow is how long a failed run keeps asking for a person.
const attentionWindow = 72 * time.Hour

type attentionRow struct {
	Kind      string     `db:"kind"`
	ID        int64      `db:"id"`
	Title     string     `db:"title"`
	Agent     string     `db:"agent"`
	SessionID string     `db:"session_id"`
	RunID     *int64     `db:"run_id"`
	Since     time.Time  `db:"since"`
	ChangeID  *int64     `db:"change_id"`
	Expires   *time.Time `db:"expires_at"`
	Reason    string     `db:"reason"`
}

// AttentionList implements contract.System: pending approvals, the failed runs of the last 72 hours
// that nobody retried, the cancelled runs whose stop is not confirmed, and an outage of kagent, the
// longest waiting first.
func (s *Service) AttentionList(ctx context.Context, in contract.AttentionListIn) (ops.List[contract.Attention], error) {
	from, err := offset(in.Cursor)
	if err != nil {
		return ops.List[contract.Attention]{}, err
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	rows, err := store.Many[attentionRow](ctx, s.o.Pool, `SELECT kind, id, title, agent, session_id, run_id, since, change_id, expires_at, reason FROM (
		SELECT a.kind, a.id, a.title, coalesce(r.agent, '') AS agent, a.session_id, a.run_id, a.created_at AS since, a.change_id, NULL::timestamptz AS expires_at, ''::text AS reason,
		  coalesce(r.project_id, (SELECT s.project_id FROM sessions s WHERE s.id = a.session_id)) AS project_id
		  FROM approvals a LEFT JOIN runs r ON r.id = a.run_id WHERE a.state = 'pending'
		UNION ALL
		SELECT 'failed_run', r.id, r.title, r.agent, r.session_id, r.id, r.finished_at, NULL, NULL, coalesce(r.outcome->>'message', ''), r.project_id
		  FROM runs r WHERE r.state = 'failed' AND r.finished_at > now() - make_interval(secs => $1)
		   AND NOT EXISTS (SELECT 1 FROM runs n WHERE n.parent_run_id = r.id)
		UNION ALL
		SELECT 'stop_not_confirmed', r.id, r.title, r.agent, r.session_id, r.id, r.stop_failing_since, NULL, NULL, '', r.project_id
		  FROM runs r WHERE r.wait_reason->>'code' = 'stop_not_confirmed'
		UNION ALL
		SELECT 'kagent_unavailable', 0, 'kagent does not answer; the runs keep their state until it does', '', '', NULL, k.down_since, NULL, NULL, '', NULL
		  FROM kagent_reach k WHERE k.down_since IS NOT NULL
		UNION ALL
		(SELECT 'alerts_blocked', 0, 'alerts are not sent: ' || CASE reason WHEN 'owner_room_unset' THEN 'the Matrix connector knows no room of the owner'
		   ELSE 'the Matrix connector cannot use the room of the owner' END, '', '', NULL, created_at, NULL, NULL, '', NULL
		  FROM alert_outbox WHERE state = 'refused' AND $4 ORDER BY alert_outbox.id LIMIT 1)) t
		WHERE $5 = '' OR project_id = $5 OR (project_id IS NULL AND kind IN ('kagent_unavailable', 'alerts_blocked'))
		ORDER BY since, id LIMIT $2 OFFSET $3`, attentionWindow.Seconds(), limit+1, from, s.o.Alerts, in.ProjectID)
	if err != nil {
		return ops.List[contract.Attention]{}, err
	}
	out := ops.List[contract.Attention]{}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = nextOffset(from + limit)
			break
		}
		out.Items = append(out.Items, s.attention(r))
	}
	return out, nil
}

func (s *Service) attention(r attentionRow) contract.Attention {
	a := contract.Attention{Title: s.o.Mask(r.Title), Reason: s.o.Mask(r.Reason), SessionID: r.SessionID, Since: r.Since, ExpiresAt: r.Expires}
	switch r.Kind {
	case "push":
		a.Kind, a.ApprovalID = contract.AttentionApprovePush, strconv.FormatInt(r.ID, 10)
	case "tool":
		a.Kind, a.ApprovalID = contract.AttentionApproveTool, strconv.FormatInt(r.ID, 10)
	case "forge":
		a.Kind, a.ApprovalID = contract.AttentionApproveForge, strconv.FormatInt(r.ID, 10)
	case "question":
		a.Kind, a.ApprovalID = contract.AttentionAnswerQuestion, strconv.FormatInt(r.ID, 10)
	case "stop_not_confirmed", "kagent_unavailable", "alerts_blocked":
		a.Kind = contract.AttentionKind(r.Kind)
	default:
		a.Kind = contract.AttentionFailedRun
	}
	a.ID = fmt.Sprintf("%s:%d", a.Kind, r.ID)
	if r.RunID != nil {
		a.RunID = strconv.FormatInt(*r.RunID, 10)
	}
	if r.ChangeID != nil {
		a.ChangeID = strconv.FormatInt(*r.ChangeID, 10)
	}
	if ns, name, ok := strings.Cut(r.Agent, "/"); ok {
		a.Agent = &contract.AgentRef{Namespace: ns, Name: name}
	}
	return a
}

func offset(c string) (int, error) {
	if c == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(c)
	n, aerr := strconv.Atoi(string(raw))
	if err != nil || aerr != nil || n < 0 {
		return 0, ops.Invalid("cursor is not one this service gave out")
	}
	return n, nil
}

func nextOffset(n int) string { return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(n))) }

// EventList implements contract.System.
func (s *Service) EventList(ctx context.Context, in contract.EventListIn) (ops.List[contract.Event], error) {
	return s.o.Events.List(ctx, in)
}

// AuditList implements contract.System: the newest calls first.
func (s *Service) AuditList(ctx context.Context, in contract.AuditListIn) (ops.List[contract.AuditRecord], error) {
	var before int64
	if in.Cursor != "" {
		n, err := strconv.ParseInt(in.Cursor, 10, 64)
		if err != nil || n <= 0 {
			return ops.List[contract.AuditRecord]{}, ops.Invalid("cursor is not one this service gave out")
		}
		before = n
	}
	var since *time.Time
	if !in.Since.IsZero() {
		since = &in.Since
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	type row struct {
		ID     int64           `db:"id"`
		At     time.Time       `db:"at"`
		Actor  json.RawMessage `db:"actor"`
		Action string          `db:"action"`
		Target string          `db:"target"`
		Result string          `db:"result"`
		Detail json.RawMessage `db:"detail"`
	}
	rows, err := store.Many[row](ctx, s.o.Pool, `SELECT id, at, actor, action, target, result, detail FROM audit
		WHERE ($1 = '' OR actor->>'subject' = $1) AND ($2 = '' OR action = $2) AND ($3 = '' OR target = $3)
		AND ($4::timestamptz IS NULL OR at >= $4) AND ($5 = 0 OR id < $5)
		AND ($7 = '' OR EXISTS (SELECT 1 FROM sessions s WHERE s.project_id = $7 AND (audit.actor->>'subject' = 'session:' || s.id
			OR audit.target = '/sessions/' || s.id OR starts_with(audit.target, '/sessions/' || s.id || '/')))
		OR EXISTS (SELECT 1 FROM runs r WHERE r.project_id = $7 AND (audit.target = '/runs/' || r.id OR starts_with(audit.target, '/runs/' || r.id || '/'))))
		ORDER BY id DESC LIMIT $6`,
		in.Actor, in.Operation, in.Target, since, before, limit+1, in.ProjectID)
	if err != nil {
		return ops.List[contract.AuditRecord]{}, err
	}
	out := ops.List[contract.AuditRecord]{}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = strconv.FormatInt(rows[limit-1].ID, 10)
			break
		}
		rec := contract.AuditRecord{ID: strconv.FormatInt(r.ID, 10), At: r.At, Operation: r.Action, Target: r.Target, Outcome: ops.Outcome(r.Result)}
		var actor ops.Actor
		if err := json.Unmarshal(r.Actor, &actor); err == nil {
			rec.Actor = contract.Actor{Subject: actor.Subject, Name: actor.Name, Kind: actor.Kind, Via: actor.Via}
		}
		var d struct {
			Kind  ops.Kind       `json:"kind"`
			Code  ops.Code       `json:"code"`
			Input map[string]any `json:"input"`
		}
		if err := json.Unmarshal(r.Detail, &d); err == nil {
			rec.Kind, rec.Code, rec.Input = d.Kind, d.Code, d.Input
		}
		out.Items = append(out.Items, rec)
	}
	return out, nil
}

// DashboardGet implements contract.System.
func (s *Service) DashboardGet(ctx context.Context, in contract.DashboardGetIn) (contract.Dashboard, error) {
	d := contract.Dashboard{Sessions: map[string]int{}, Pools: []contract.PoolUse{}, Health: []contract.Health{}, QuotasExhausted: []contract.Quota{}}
	snap, err := s.o.Queue.Snapshot(ctx, in.ProjectID)
	if err != nil {
		return d, err
	}
	pauses, err := s.o.Queue.Pauses(ctx)
	if err != nil {
		return d, err
	}
	d.Queue = contract.QueueSummary{Waiting: snap.Counts[queue.StateQueued], Held: snap.Counts[queue.StateHeld],
		Running: snap.Counts[queue.StateRunning] + snap.Counts[queue.StateStarting], OldestWaitSeconds: int(snap.OldestWaitSeconds)}
	for _, p := range pauses {
		d.Queue.Paused = d.Queue.Paused || p.Agent == ""
	}
	states, err := store.Many[struct {
		State string `db:"state"`
		N     int    `db:"n"`
	}](ctx, s.o.Pool, "SELECT state, count(*)::int AS n FROM sessions WHERE NOT archived AND state <> 'deleted' AND ($1 = '' OR project_id = $1) GROUP BY state", in.ProjectID)
	if err != nil {
		return d, err
	}
	for _, st := range states {
		d.Sessions[st.State] = st.N
	}
	if err := s.o.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM approvals a WHERE a.state = 'pending' AND ($1 = '' OR coalesce((SELECT r.project_id FROM runs r WHERE r.id = a.run_id),
			(SELECT s.project_id FROM sessions s WHERE s.id = a.session_id)) = $1))::int,
		(SELECT count(*) FROM runs WHERE state = 'succeeded' AND finished_at > now() - interval '24 hours' AND ($1 = '' OR project_id = $1))::int,
		(SELECT count(*) FROM runs WHERE state = 'failed' AND finished_at > now() - interval '24 hours' AND ($1 = '' OR project_id = $1))::int,
		(SELECT count(*) FROM run_attempts t JOIN runs r ON r.id = t.run_id WHERE t.kind = 'recover' AND t.started_at > now() - interval '24 hours' AND ($1 = '' OR r.project_id = $1))::int,
		(SELECT count(*) FROM deliveries d WHERE d.outcome = 'accepted' AND d.replayed_by IS NULL AND d.received_at > now() - interval '24 hours' AND ($1 = '' OR EXISTS (
			SELECT 1 FROM run_events e JOIN runs r ON r.id = e.run_id WHERE e.delivery_id = d.id AND r.project_id = $1)))::int,
		(SELECT count(*) FROM deliveries d WHERE d.outcome = 'ignored' AND d.replayed_by IS NULL AND d.received_at > now() - interval '24 hours' AND $1 IN ('', 'global'))::int,
		(SELECT count(*) FROM runs WHERE last_refusal = 'quota' AND updated_at > now() - interval '24 hours' AND ($1 = '' OR project_id = $1))::int`, in.ProjectID).
		Scan(&d.ApprovalsPending, &d.Last24h.RunsSucceeded, &d.Last24h.RunsFailed, &d.Last24h.Recovered,
			&d.Last24h.DeliveriesAccepted, &d.Last24h.DeliveriesIgnored, &d.Last24h.QuotaHits); err != nil {
		return d, err
	}
	if d.QuotasExhausted, err = s.o.Runs.Exhausted(ctx, in.ProjectID); err != nil {
		return d, err
	}
	pools, perr := s.o.Capacity.Pools(ctx)
	held, err := s.o.Queue.HeldSlots(ctx)
	if err != nil {
		return d, err
	}
	for _, p := range pools {
		use := contract.PoolUse{Namespace: p.Namespace, Name: p.Name, Workers: p.Workers, Fits: true}
		for _, a := range p.Agents {
			if int(a.Total) > use.SlotsTotal {
				use.SlotsTotal, use.SlotsUsed = int(a.Total), int(a.Used)
			}
			use.SessionMemoryBytes = max(use.SessionMemoryBytes, a.SessionMemoryBytes)
			if a.Total == 0 && p.ActiveWorkers > 0 {
				use.Fits, use.Note = false, "the workers cannot hold one session of "+a.Agent.String()
			}
		}
		var places string
		use.SlotsUsed, places = queue.PoolPlaces(use.SlotsTotal, use.SlotsUsed, held[p.Namespace+"/"+p.Name])
		if places != "" {
			use.Note = strings.TrimPrefix(use.Note+"; "+places, "; ")
		}
		d.Pools = append(d.Pools, use)
	}
	d.Health, err = s.health(ctx, perr)
	return d, err
}

func (s *Service) health(ctx context.Context, kagentErr error) ([]contract.Health, error) {
	now := time.Now()
	h := func(component string, status contract.HealthStatus, msg string) contract.Health {
		return contract.Health{Component: component, Status: status, Message: msg, CheckedAt: now}
	}
	out := []contract.Health{h("database", contract.HealthOK, "")}
	down, err := reach.DownSince(ctx, s.o.Pool)
	if err != nil {
		return nil, err
	}
	if down != nil {
		out = append(out, h("kagent", contract.HealthDown, "kagent has not answered since "+down.UTC().Format("2006-01-02 15:04:05")+" UTC; the runs keep their state until it does"))
	} else if _, err := s.o.Kagent.Version(ctx); err != nil || kagentErr != nil {
		out = append(out, h("kagent", contract.HealthDown, "kagent does not answer"))
	} else {
		out = append(out, h("kagent", contract.HealthOK, ""))
	}
	if held, err := s.o.Leader(ctx); err != nil {
		out = append(out, h("leader", contract.HealthUnknown, "the lock cannot be read"))
	} else if held {
		out = append(out, h("leader", contract.HealthOK, ""))
	} else {
		out = append(out, h("leader", contract.HealthDown, "no replica holds the leader lock, so nothing is dispatched"))
	}
	beats, err := store.Beats(ctx, s.o.Pool)
	if err != nil {
		return nil, err
	}
	seen := map[string]store.BeatRow{}
	for _, b := range beats {
		seen[b.Name] = b
	}
	for _, name := range []string{"dispatcher", "watcher"} {
		b, ok := seen[name]
		switch {
		case !ok:
			out = append(out, h(name, contract.HealthUnknown, "it has not run yet"))
		case b.Age > s.o.BeatMaxAge:
			out = append(out, h(name, contract.HealthDown, fmt.Sprintf("the last round was %s ago", b.Age.Round(time.Second))))
		default:
			out = append(out, h(name, contract.HealthOK, ""))
		}
	}
	if s.o.Upstreams != nil {
		out = append(out, s.o.Upstreams(ctx)...)
	}
	return out, nil
}
